// Package web は、ブラウザで使う画面を出す。JavaScriptは使わない。
package web

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/tarou5511/obslogdiff/internal/diagnose"
	"github.com/tarou5511/obslogdiff/internal/obslog"
	"github.com/tarou5511/obslogdiff/internal/redact"
	"github.com/tarou5511/obslogdiff/internal/report"
	"github.com/tarou5511/obslogdiff/internal/sample"
)

const (
	maxBody  = 512 << 20 // 大きすぎるログでも、最後まで受け取ってから理由を伝えるための余裕
	maxLogs  = 200       // 一覧に出す数
	maxField = 4 << 10   // ファイル以外の欄の長さ
)

//go:embed page.html style.css
var assets embed.FS

var page = template.Must(template.New("page.html").Funcs(template.FuncMap{"change": report.Change}).ParseFS(assets, "page.html"))

// Options は、画面の設定。
type Options struct {
	Host   string // 受け付ける Host(127.0.0.1:ポート)
	Token  string // 起動ごとの合言葉
	LogDir string // OBSのログの保存先。空なら一覧を出さない
}

type server struct {
	Options
	cookie string
}

// New は、画面のハンドラーを作る。
func New(o Options) http.Handler {
	// Cookieはポートで分かれないので、同時に2つ起動しても混ざらない名前にする。
	s := &server{o, "obslogdiff_" + o.Host[strings.LastIndex(o.Host, ":")+1:]}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("POST /compare", s.compare)
	mux.HandleFunc("GET /sample", s.sample)
	mux.HandleFunc("GET /style.css", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, assets, "style.css")
	})
	return s.guard(http.NewCrossOriginProtection().Handler(mux))
}

// guard は、同じPCの、この起動の画面からの要求だけを通す(R7.4)。
func (s *server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Content-Type-Options", "nosniff")
		if r.Host != s.Host { // 別の名前を127.0.0.1に向ける攻撃を防ぐ
			http.Error(w, "このアドレスでは開けません。", http.StatusForbidden)
			return
		}
		if t := r.URL.Query().Get("t"); r.Method == http.MethodGet && r.URL.Path == "/" && s.valid(t) {
			http.SetCookie(w, &http.Cookie{Name: s.cookie, Value: t, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther) // 合言葉をアドレス欄に残さない
			return
		}
		if c, err := r.Cookie(s.cookie); err != nil || !s.valid(c.Value) {
			http.Error(w, "obslogdiffを起動したときに表示されたアドレスから開いてください。", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) valid(token string) bool {
	return s.Token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(s.Token)) == 1
}

type logFile struct {
	Name  string
	Label string // 伏せ字を済ませた名前
	ID    string // 画面とやり取りする目印。伏せる文字がなければ名前と同じ
}

type view struct {
	Errors []string
	Logs   []logFile
	Report *diagnose.Report
}

func (s *server) render(w http.ResponseWriter, status int, v view) {
	if v.Report == nil {
		v.Logs = s.logs()
	}
	var b bytes.Buffer
	if err := page.Execute(&b, v); err != nil {
		http.Error(w, "画面を作れませんでした。", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(b.Bytes())
}

func (s *server) home(w http.ResponseWriter, _ *http.Request) { s.render(w, http.StatusOK, view{}) }

func (s *server) sample(w http.ResponseWriter, _ *http.Request) {
	r, err := sample.Report()
	if err != nil {
		s.render(w, http.StatusInternalServerError, view{Errors: []string{"見本を読めませんでした。"}})
		return
	}
	s.render(w, http.StatusOK, view{Report: r})
}

func (s *server) compare(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	form, err := r.MultipartReader()
	if err != nil {
		s.render(w, http.StatusBadRequest, view{Errors: []string{"送られた内容を読めませんでした。もう一度選んでください。"}})
		return
	}
	good, bad := side{side: diagnose.Good}, side{side: diagnose.Bad}
	for {
		// 標準の ParseMultipartForm は大きいファイルをディスクに書くので、使わない(R7.2)。
		p, err := form.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err == nil {
			switch p.FormName() {
			case "good", "good_file":
				err = good.read(p)
			case "bad", "bad_file":
				err = bad.read(p)
			}
		}
		if err != nil {
			s.render(w, http.StatusBadRequest, view{Errors: []string{"送られた内容を最後まで読めませんでした。もう一度選んでください。"}})
			return
		}
	}
	var messages []string
	for _, x := range []*side{&good, &bad} {
		if m := s.load(x); m != "" {
			messages = append(messages, m)
		}
	}
	if len(messages) == 0 {
		result, err := diagnose.Run(good.input, bad.input)
		if err == nil {
			s.render(w, http.StatusOK, view{Report: result})
			return
		}
		messages = diagnose.Messages(err)
	}
	s.render(w, http.StatusBadRequest, view{Errors: messages})
}

// side は、画面で選んだ1つのログ。
type side struct {
	side     diagnose.Side
	listed   string // 一覧から選んだログの目印
	uploaded bool   // ファイルを選んだか。一覧より優先する
	input    diagnose.Input
	err      error
}

// read は、欄を1つ読む。戻り値は、受信そのものの失敗だけ。
func (x *side) read(p *multipart.Part) error {
	if !strings.HasSuffix(p.FormName(), "_file") {
		b, err := io.ReadAll(io.LimitReader(p, maxField))
		x.listed = string(b)
		return err
	}
	if p.FileName() == "" {
		return nil // ファイルを選ばなかった
	}
	x.uploaded, x.input.Name = true, p.FileName()
	x.input.Data, x.err = obslog.Read(p)
	if errors.Is(x.err, obslog.ErrTooLarge) {
		return nil
	}
	return x.err
}

// load は、一覧から選んだログを読む。だめなら、利用者に見せる文を返す。
func (s *server) load(x *side) string {
	if !x.uploaded {
		if x.listed == "" {
			return string(x.side) + "を選んでください。"
		}
		x.input.Data, x.input.Name, x.err = s.open(x.listed)
	}
	if x.err != nil {
		return diagnose.Message(&diagnose.InputError{Side: x.side, Err: x.err})
	}
	return ""
}

// open は、一覧に出したログだけを読む(R1.2)。
func (s *server) open(id string) ([]byte, string, error) {
	logs := s.logs()
	i := slices.IndexFunc(logs, func(l logFile) bool { return l.ID == id })
	if i < 0 {
		return nil, "", fs.ErrNotExist
	}
	name := logs[i].Name
	root, err := os.OpenRoot(s.LogDir)
	if err != nil {
		return nil, "", err
	}
	defer root.Close()
	f, err := root.Open(name)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	data, err := obslog.Read(f)
	return data, name, err
}

// logs は、保存先の直下にあるログを新しい順に返す。OBSのログは日時が名前になっている。
func (s *server) logs() []logFile {
	if s.LogDir == "" {
		return nil
	}
	entries, err := os.ReadDir(s.LogDir)
	if err != nil {
		return nil
	}
	hide := redact.New()
	var out []logFile
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(strings.ToLower(e.Name()), ".txt") {
			f := logFile{e.Name(), hide.String(e.Name()), e.Name()}
			if f.Label != f.Name { // 元の名前をHTMLに残さない(R7.3)
				f.ID = fmt.Sprintf("%x", sha256.Sum256([]byte(s.Token+f.Name)))
			}
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b logFile) int { return cmp.Compare(b.Name, a.Name) })
	return out[:min(len(out), maxLogs)]
}
