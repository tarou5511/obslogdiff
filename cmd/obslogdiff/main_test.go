package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	head  = "20:00:00.000: OBS 33.0.3 (64-bit, windows)\n20:00:00.000: Output 'simple_stream': stopping\n20:00:00.000: Output 'simple_stream': Total drawn frames: 216000\n"
	stop  = "20:00:00.000: ==== Streaming Stop ====\n"
	okLog = head + stop
)

func files(t *testing.T, texts ...string) []string {
	var out []string
	for i, s := range texts {
		p := filepath.Join(t.TempDir(), "log"+string(rune('0'+i))+".txt")
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func cli(args ...string) (code int, stdout, stderr string) {
	var o, e bytes.Buffer
	code = run(context.Background(), args, &o, &e, func(string) error { panic("画面を開いた") })
	return code, o.String(), e.String()
}

func TestR8_2_R8_3_TwoFiles(t *testing.T) {
	f := files(t, okLog, head+"20:00:00.000: Output 'simple_stream': Number of lagged frames due to rendering lag/stalls: 5 (5.0%)\n"+stop)
	code, out, _ := cli(f...)
	if code != 0 || !strings.Contains(out, "「描画の遅れ」が悪化しています。") {
		t.Errorf("%d\n%s", code, out)
	}
	for _, args := range [][]string{{"-json", f[0], f[1]}, {f[0], f[1], "-json"}, {f[0], "--json", f[1]}} {
		code, out, _ = cli(args...)
		var v struct{ Conclusion string }
		if err := json.Unmarshal([]byte(out), &v); code != 0 || err != nil || v.Conclusion != "worsened" {
			t.Errorf("%v: %d %v", args[0], code, err)
		}
	}
}

func TestR8_4_SampleOption(t *testing.T) {
	if code, out, _ := cli("-sample"); code != 0 || !strings.Contains(out, "見本のログの結果です") {
		t.Errorf("%d\n%s", code, out)
	}
	if code, out, _ := cli("-sample", "-json"); code != 0 || !strings.Contains(out, `"sample": true`) {
		t.Errorf("%d\n%s", code, out)
	}
}

func TestR1_4_ExitCodes(t *testing.T) {
	f := files(t, okLog, "OBSと関係のない秘密の文")
	for _, tt := range []struct {
		name string
		args []string
		code int
		want string
	}{
		{"悪いログが読めない", []string{f[0], f[1]}, 1, "悪いログは、OBSのログとして"},
		{"両方読めない", []string{f[1], f[1]}, 1, "良いログは、OBSのログとして"},
		{"両方読めない(悪いほうも)", []string{f[1], f[1]}, 1, "悪いログは、OBSのログとして"},
		{"JSONだけ", []string{"-json"}, 2, "2つ"},
		{"ファイルがない", []string{filepath.Join(t.TempDir(), "none.txt"), f[0]}, 1, "良いログを開けませんでした"},
		{"1つだけ", []string{f[0]}, 2, "2つ"},
		{"3つ", []string{f[0], f[0], f[0]}, 2, "2つ"},
		{"知らない指定", []string{"-xyz"}, 2, "使い方"},
		{"見本とファイル", []string{"-sample", f[0], f[0]}, 2, "-sample"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := cli(tt.args...)
			if code != tt.code || !strings.Contains(errOut, tt.want) || out != "" || strings.Contains(errOut, "秘密") {
				t.Errorf("%d, stdout %q, stderr %q", code, out, errOut)
			}
		})
	}
	if code, out, _ := cli("-version"); code != 0 || out == "" {
		t.Errorf("-version: %d %q", code, out)
	}
	if code, out, _ := cli("-h"); code != 0 || !strings.Contains(out, "使い方") {
		t.Errorf("-h: %d %q", code, out)
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("書けない") }

func TestR8_2_OutputFailure(t *testing.T) {
	if code := run(context.Background(), []string{"-sample"}, brokenWriter{}, io.Discard, nil); code != 1 {
		t.Errorf("出力に失敗したのに、終了コード %d", code)
	}
}

func TestR1_2_DefaultLogDir(t *testing.T) {
	var want string
	switch runtime.GOOS {
	case "windows":
		t.Setenv("APPDATA", `C:\c`)
		want = `C:\c\obs-studio\logs`
	case "darwin":
		t.Setenv("HOME", "/h")
		want = "/h/Library/Application Support/obs-studio/logs"
	default:
		t.Setenv("XDG_CONFIG_HOME", "/c")
		want = "/c/obs-studio/logs"
	}
	if got := defaultLogDir(); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}

// 画面を出し、開こうとしたかと、表示した文と、最初の画面を返す。
func screen(t *testing.T, args ...string) (opened bool, printed, body string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r, w := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, args, w, io.Discard, func(string) error { opened = true; return errors.New("開けない") })
		w.Close()
	}()
	first := make([]byte, 4096)
	n, _ := r.Read(first)
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 5 * time.Second}
	res, err := c.Get(regexp.MustCompile(`http://\S+`).FindString(string(first[:n])))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	cancel()
	rest, _ := io.ReadAll(r)
	<-done
	return opened, string(first[:n]) + string(rest), string(b)
}

func TestR1_2_R8_1_ScreenOptions(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "2026-12-20 20-00-00.txt"), []byte(okLog), 0o600); err != nil {
		t.Fatal(err)
	}
	opened, printed, body := screen(t, "-logs", dir)
	if !opened || !strings.Contains(printed, "ブラウザを開けませんでした") || !strings.Contains(body, "2026-12-20 20-00-00.txt") {
		t.Errorf("opened=%v\n%s\n%s", opened, printed, body)
	}
	if opened, _, _ := screen(t, "-no-browser", "-logs", dir); opened {
		t.Error("-no-browser なのに、ブラウザを開いた")
	}
}

func TestR7_4_R8_1_OpensLocalScreen(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	opened, done := make(chan string, 1), make(chan int, 1)
	go func() {
		done <- run(ctx, []string{"-logs", t.TempDir()}, io.Discard, io.Discard, func(u string) error { opened <- u; return nil })
	}()
	var addr string
	select {
	case addr = <-opened:
	case <-time.After(5 * time.Second):
		t.Fatal("画面を開かなかった")
	}
	u, err := url.Parse(addr)
	if err != nil || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsLoopback() || len(u.Query().Get("t")) < 26 {
		t.Fatalf("同じPCだけのアドレスと、長い合言葉ではない: %s", addr)
	}
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 5 * time.Second}
	res, err := c.Get(addr)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || res.Request.URL.RawQuery != "" {
		t.Errorf("%d %s", res.StatusCode, res.Request.URL)
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("終了コード %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("終わらない")
	}
}

// 製品のコードに、外へつなぐ処理や、ファイルに書く処理がないこと。
func TestR7_1_R7_2_NoClientOrWrites(t *testing.T) {
	banned := regexp.MustCompile(`http\.(Get|Post|Head|Client|DefaultClient|NewRequest)|net\.Dial|os\.(Create|WriteFile|OpenFile|CreateTemp|MkdirTemp|Mkdir)|ParseMultipartForm|FormFile\(|PostFormValue|FormValue`)
	comment := regexp.MustCompile(`(?m)//.*$`)
	err := filepath.WalkDir("../..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".go" || strings.HasSuffix(p, "_test.go") || strings.Contains(p, ".claude") {
			return err
		}
		b, err := os.ReadFile(p)
		if m := banned.Find(comment.ReplaceAll(b, nil)); m != nil {
			t.Errorf("%s: %s", p, m)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
