package web

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/tarou5511/obslogdiff/internal/obslog"
)

const (
	host  = "127.0.0.1:4321"
	token = "test-token"
	head  = "20:00:00.000: OBS 33.0.3 (64-bit, windows)\n20:00:00.000: Output 'simple_stream': stopping\n20:00:00.000: Output 'simple_stream': Total drawn frames: 216000\n"
	stop  = "20:00:00.000: ==== Streaming Stop ====\n"
	good  = head + stop
	bad   = head + "20:00:00.000: Output 'simple_stream': Number of lagged frames due to rendering lag/stalls: 5 (5.0%)\n" + stop
)

type field struct{ name, file, value string }

func request(method, path string, fields ...field) *http.Request {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for _, f := range fields {
		var p io.Writer
		if f.file != "" {
			p, _ = w.CreateFormFile(f.name, f.file)
		} else {
			p, _ = w.CreateFormField(f.name)
		}
		io.WriteString(p, f.value)
	}
	w.Close()
	r := httptest.NewRequest(method, "http://"+host+path, &body)
	r.Header.Set("Content-Type", w.FormDataContentType())
	r.AddCookie(&http.Cookie{Name: "obslogdiff_4321", Value: token})
	return r
}

func do(t *testing.T, dir string, r *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	New(Options{Host: host, Token: token, LogDir: dir}).ServeHTTP(rec, r)
	return rec
}

func logDir(t *testing.T) string {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"2026-12-01 20-00-00.txt": good, "2026-12-20 20-00-00.txt": bad, "2026-12-10 20-00-00.txt": good, "memo.md": "x",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "dir.txt"), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestR1_1_CompareUploads(t *testing.T) {
	rec := do(t, "", request("POST", "/compare", field{"good_file", "a.txt", good}, field{"bad_file", "b.txt", bad}))
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "「描画の遅れ」が悪化しています。") || strings.Index(body, "a.txt") > strings.Index(body, "b.txt") {
		t.Errorf("%d\n%s", rec.Code, body)
	}
}

func TestR1_2_ListNewestFirst(t *testing.T) {
	dir := logDir(t)
	body := do(t, dir, request("GET", "/")).Body.String()
	a, b, c := strings.Index(body, "2026-12-20"), strings.Index(body, "2026-12-10"), strings.Index(body, "2026-12-01")
	if a < 0 || a > b || b > c || strings.Contains(body, "memo.md") || strings.Contains(body, "dir.txt") || strings.Contains(body, dir) {
		t.Errorf("新しい順の一覧になっていない\n%s", body)
	}
	rec := do(t, dir, request("POST", "/compare", field{name: "good", value: "2026-12-10 20-00-00.txt"}, field{name: "bad", value: "2026-12-20 20-00-00.txt"}))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "悪化しています") {
		t.Errorf("一覧から選べない: %d", rec.Code)
	}
}

func TestR1_2_OnlyListedFiles(t *testing.T) {
	dir := logDir(t)
	outside := filepath.Join(filepath.Dir(dir), "outside.txt")
	if err := os.WriteFile(outside, []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.txt")); err != nil {
		t.Skip("シンボリックリンクを作れない環境")
	}
	for _, name := range []string{"../outside.txt", outside, "link.txt", "memo.md", "dir.txt", "ない.txt"} {
		rec := do(t, dir, request("POST", "/compare", field{name: "good", value: name}, field{name: "bad", value: "2026-12-20 20-00-00.txt"}))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "良いログを開けませんでした") {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
}

func TestR7_3_ListHidesFileNames(t *testing.T) {
	dir := logDir(t)
	if err := os.WriteFile(filepath.Join(dir, "a@mail.example.com.txt"), []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	body := do(t, dir, request("GET", "/")).Body.String()
	m := regexp.MustCompile(`<option value="([0-9a-f]+)">\[メール\]`).FindStringSubmatch(body)
	if strings.Contains(body, "a@mail") || m == nil {
		t.Fatalf("元のファイル名がHTMLに残った\n%s", body)
	}
	rec := do(t, dir, request("POST", "/compare", field{name: "good", value: m[1]}, field{name: "bad", value: "2026-12-20 20-00-00.txt"}))
	if rec.Code != 200 {
		t.Errorf("目印で選べない: %d", rec.Code)
	}
}

func TestR1_3_R1_4_Errors(t *testing.T) {
	big := strings.Repeat("x", obslog.MaxSize+1)
	for _, tt := range []struct {
		name   string
		fields []field
		want   []string
	}{
		{"大きすぎる", []field{{"good_file", "a", big}, {"bad_file", "b", good}}, []string{"良いログが大きすぎて", "20MB"}},
		{"両方だめ", []field{{"good_file", "a", "x"}, {"bad_file", "b", ""}}, []string{"良いログは、OBSのログとして", "悪いログは、OBSのログとして"}},
		{"未選択", []field{{"good_file", "a", good}, {"bad", "", ""}}, []string{"悪いログを選んでください"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, "", request("POST", "/compare", tt.fields...))
			for _, w := range tt.want {
				if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), w) {
					t.Errorf("%d: %q がない", rec.Code, w)
				}
			}
			if !strings.Contains(rec.Body.String(), `action="/compare"`) {
				t.Error("その場で選び直せない")
			}
		})
	}
}

func TestR7_1_R7_2_Headers(t *testing.T) {
	external := regexp.MustCompile(`(?i)(src|href|action)="(https?:)?//|<script|url\(|@import|style="`)
	for _, path := range []string{"/", "/sample", "/style.css"} {
		rec := do(t, "", request("GET", path))
		h := rec.Header()
		if rec.Code != 200 || h.Get("Cache-Control") != "no-store" || h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %d %v", path, rec.Code, h)
		}
		for _, p := range []string{"default-src 'none'", "style-src 'self'", "form-action 'self'", "frame-ancestors 'none'", "base-uri 'none'"} {
			if !strings.Contains(h.Get("Content-Security-Policy"), p) {
				t.Errorf("%s: CSPに %s がない", path, p)
			}
		}
		if m := external.FindString(rec.Body.String()); m != "" {
			t.Errorf("%s: 外部の読み込みかスクリプトがある: %s", path, m)
		}
	}
}

func TestR7_2_NoTempFiles(t *testing.T) {
	tmp := t.TempDir()
	for _, k := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(k, tmp)
	}
	pad := good + strings.Repeat(strings.Repeat("x", 99)+"\n", 150_000) // 約15MB
	if rec := do(t, "", request("POST", "/compare", field{"good_file", "a", pad}, field{"bad_file", "b", pad})); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	if left, _ := os.ReadDir(tmp); len(left) > 0 {
		t.Errorf("一時ファイルが残った: %v", left)
	}
}

func TestR7_3_EscapedAndRedacted(t *testing.T) {
	const scenes = "20:00:00.000: Loaded scenes:\n20:00:00.000: - scene 'S':\n"
	hostile := scenes + "20:00:00.000:     - source: '<script>alert(1)</script> a@mail.example.com' (browser_source)\n20:00:00.000: --------\n" + bad
	body := do(t, "", request("POST", "/compare", field{"good_file", `<b>x`, scenes + "20:00:00.000: --------\n" + good}, field{"bad_file", "b", hostile})).Body.String()
	if strings.Contains(body, "<script>") || strings.Contains(body, "<b>x") || strings.Contains(body, "a@mail") || !strings.Contains(body, "&lt;script&gt;") {
		t.Errorf("無害化か伏せ字が効いていない\n%s", body)
	}
}

func TestR7_4_Rejected(t *testing.T) {
	upload := []field{{"good_file", "a", good}, {"bad_file", "b", good}}
	for _, tt := range []struct {
		name string
		edit func(*http.Request)
	}{
		{"別のHost", func(r *http.Request) { r.Host = "evil.example.com" }},
		{"別のHost(同じポート)", func(r *http.Request) { r.Host = "evil.example.com:4321" }},
		{"合言葉なし", func(r *http.Request) { r.Header.Del("Cookie") }},
		{"合言葉の誤り", func(r *http.Request) { r.Header.Set("Cookie", "obslogdiff_4321=wrong") }},
		{"別のOrigin", func(r *http.Request) { r.Header.Set("Origin", "https://evil.example.com") }},
		{"別サイトからの送信", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := request("POST", "/compare", upload...)
			tt.edit(r)
			if rec := do(t, "", r); rec.Code != http.StatusForbidden {
				t.Errorf("%d, 403のはず", rec.Code)
			}
		})
	}
	r := request("GET", "/")
	r.Header.Del("Cookie")
	if rec := do(t, "", r); rec.Code != http.StatusForbidden {
		t.Errorf("合言葉なしで画面が開いた: %d", rec.Code)
	}
}

func TestR7_4_TokenBecomesCookie(t *testing.T) {
	r := httptest.NewRequest("GET", "http://"+host+"/?t="+token, nil)
	rec := do(t, "", r)
	c := rec.Result().Cookies()
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" || len(c) != 1 || !c[0].HttpOnly || c[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	r = httptest.NewRequest("GET", "http://"+host+"/", nil)
	r.AddCookie(c[0])
	if rec := do(t, "", r); rec.Code != 200 {
		t.Errorf("Cookieで開けない: %d", rec.Code)
	}
	if rec := do(t, "", httptest.NewRequest("GET", "http://"+host+"/?t=wrong", nil)); rec.Code != http.StatusForbidden {
		t.Errorf("誤った合言葉で開いた: %d", rec.Code)
	}
}

func TestR8_4_SampleLabeled(t *testing.T) {
	body := do(t, "", request("GET", "/sample")).Body.String()
	if !strings.Contains(body, "見本のログの結果です") || !strings.Contains(body, "<html lang=\"ja\"") {
		t.Error("見本であることを表示していない")
	}
}

func TestQ5_Labels(t *testing.T) {
	body := do(t, logDir(t), request("GET", "/")).Body.String()
	labels := map[string]bool{}
	for _, m := range regexp.MustCompile(`<label for="([^"]+)"`).FindAllStringSubmatch(body, -1) {
		labels[m[1]] = true
	}
	inputs := regexp.MustCompile(`<(?:input|select)[^>]* id="([^"]+)"`).FindAllStringSubmatch(body, -1)
	if len(inputs) != 4 {
		t.Fatalf("入力欄が%d個", len(inputs))
	}
	for _, m := range inputs {
		if !labels[m[1]] {
			t.Errorf("%s に名前がない", m[1])
		}
	}
	if strings.Contains(body, "tabindex") {
		t.Error("tabindexで順番を変えない")
	}
}
