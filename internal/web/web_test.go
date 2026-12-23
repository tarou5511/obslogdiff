package web

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/tarou5511/obslogdiff/internal/diagnose"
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

func TestR1_2_ListLimit(t *testing.T) {
	dir := t.TempDir()
	for i := range maxLogs + 5 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("2026-01-01 %03d.TXT", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	body := do(t, dir, request("GET", "/")).Body.String()
	if n := strings.Count(body, "2026-01-01 "); n != maxLogs*4 { // 良い・悪いの2つの一覧に、値と表示で2回ずつ
		t.Errorf("%d回出た", n)
	}
	if !strings.Contains(body, fmt.Sprintf("%03d.TXT", maxLogs+4)) || strings.Contains(body, " 000.TXT") {
		t.Error("新しいほうを残していない")
	}
}

func TestR1_2_UploadWins(t *testing.T) {
	body := do(t, logDir(t), request("POST", "/compare", field{"good_file", "選んだ.txt", good}, field{name: "good", value: "2026-12-10 20-00-00.txt"}, field{name: "bad", value: "2026-12-20 20-00-00.txt"})).Body.String()
	if !strings.Contains(body, "選んだ.txt") || strings.Contains(body, "2026-12-10") {
		t.Error("両方選んだとき、ファイルのほうを使っていない")
	}
}

func TestR1_4_BrokenUpload(t *testing.T) {
	r := request("POST", "/compare", field{"good_file", "a", good}, field{"bad_file", "b", bad})
	b, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(b[:len(b)-80]))
	if rec := do(t, "", r); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "最後まで読めませんでした") {
		t.Errorf("途中で切れた送信を受け付けた: %d", rec.Code)
	}
}

func TestR7_4_EmptyToken(t *testing.T) {
	r := httptest.NewRequest("GET", "http://"+host+"/", nil)
	r.AddCookie(&http.Cookie{Name: "obslogdiff_4321", Value: ""})
	rec := httptest.NewRecorder()
	if New(Options{Host: host}).ServeHTTP(rec, r); rec.Code != http.StatusForbidden {
		t.Errorf("合言葉が空のとき、だれでも開ける: %d", rec.Code)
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
		{"両方とも大きすぎる", []field{{"good_file", "a", big}, {"bad_file", "b", big}}, []string{"良いログが大きすぎて", "悪いログが大きすぎて"}},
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

// fixture は、値の取り違えが分かるように、項目ごとに違う文字を入れた結果。
func fixture(ranked bool) *diagnose.Report {
	one := func(line int, text string) []diagnose.Evidence { return []diagnose.Evidence{{Line: line, Text: text}} }
	r := &diagnose.Report{
		Good: diagnose.File{Name: "名良"}, Bad: diagnose.File{Name: "名悪"}, Conclusion: "worsened", Headline: "見出し", Ranked: ranked,
		Symptoms: []diagnose.Symptom{{Label: "描画の遅れ", Verdict: "worsened", VerdictLabel: "悪化",
			Good: diagnose.Measure{Label: "0.5%", Evidence: one(11, "症状良")}, Bad: diagnose.Measure{Label: "5.0%", Evidence: one(22, "症状悪")}}},
		Findings: []diagnose.Finding{{Title: "題", Subject: "対象", After: "新", Detail: "詳しく", Good: one(33, "違良"), Bad: one(44, "違悪")}},
		Unknowns: []diagnose.Unknown{{Label: "GPU", Where: "悪いログ"}}, Notes: []string{"注意書き"},
	}
	if f := &r.Findings[0]; ranked {
		f.Rank, f.Likelihood, f.LikelihoodLabel, f.Reason, f.NextSteps = 1, "high", "高", "理由文", []string{"次の一手"}
	}
	return r
}

// visible は、画面に見える文字だけを、読む順に並べる。
func visible(t *testing.T, v view) string {
	t.Helper()
	var b bytes.Buffer
	if err := page.Execute(&b, v); err != nil {
		t.Fatal(err)
	}
	_, main, _ := strings.Cut(b.String(), "<main>")
	main, _, _ = strings.Cut(main, "</main>")
	return strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(main, " ")), " ")
}

func TestR3_1_R3_4_R6_1_R6_2_PageLayout(t *testing.T) {
	const head = "見出し 良いログ: 名良 / 悪いログ: 名悪 症状 症状 良い日 悪い日 判定 描画の遅れ 0.5% 5.0% 悪化 症状の根拠の行 描画の遅れ 良いログ 11行目 症状良 悪いログ 22行目 症状悪 "
	const tail = "根拠の行 良いログ 33行目 違良 悪いログ 44行目 違悪 読み取れず、比べられなかった項目 GPU(悪いログ) 注意書き 別のログを比べる"
	for ranked, middle := range map[bool]string{
		true:  "関係していそうな違い(可能性の高い順) 可能性: 高 題: 対象 なし → 新 詳しく 理由文 次に試すこと 次の一手 ",
		false: "違いの一覧(順位なし) 題: 対象 なし → 新 詳しく ",
	} {
		if got := visible(t, view{Report: fixture(ranked)}); got != head+middle+tail {
			t.Errorf("ranked=%v\ngot  %s\nwant %s", ranked, got, head+middle+tail)
		}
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
