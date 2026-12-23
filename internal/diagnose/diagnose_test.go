package diagnose

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tarou5511/obslogdiff/internal/obslog"
)

func log(lines ...string) Input {
	var b strings.Builder
	for l := range strings.SplitSeq(strings.Join(lines, "\n"), "\n") {
		b.WriteString("20:00:00.000: " + l + "\n")
	}
	b.WriteString("20:00:00.000: Freeing OBS context data\n") // 終わりの行で途切れた形にしない
	return Input{`C:\Users\testuser\logs\2026-12-20 20-00-00.txt`, []byte(b.String())}
}

const (
	version = "OBS 33.0.3 (64-bit, windows)"
	stream  = "Output 'simple_stream': stopping\nOutput 'simple_stream': Total drawn frames: 216000"
	lag     = "Output 'simple_stream': Number of lagged frames due to rendering lag/stalls: 5 (5.0%)"
)

func scene(lines ...string) string {
	return "Loaded scenes:\n- scene 'S':\n" + strings.Join(append(lines, "--------"), "\n")
}

func run(t *testing.T, good, bad Input) *Report {
	t.Helper()
	r, err := Run(good, bad)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestR1_1_R1_4_WhichLogFailed(t *testing.T) {
	ok, text := log(version), Input{"memo.txt", []byte("ただの文章")}
	for _, tt := range []struct {
		name      string
		good, bad Input
		want      []string
	}{
		{"良いログ", text, ok, []string{"良いログ"}},
		{"悪いログ", ok, text, []string{"悪いログ"}},
		{"両方", text, text, []string{"良いログ", "悪いログ"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Run(tt.good, tt.bad)
			if !errors.Is(err, obslog.ErrNotOBSLog) {
				t.Fatalf("err = %v", err)
			}
			msg := Messages(err)
			if len(msg) != len(tt.want) {
				t.Fatalf("Messages = %q, want %d件", msg, len(tt.want))
			}
			for i, w := range tt.want {
				if !strings.HasPrefix(msg[i], w) || strings.Contains(msg[i], "ただの文章") {
					t.Errorf("Messages[%d] = %q, want %s…", i, msg[i], w)
				}
			}
		})
	}
}

func TestR3_1_R6_1_Report(t *testing.T) {
	r := run(t, log(version, scene(), stream), log(version, stream, lag, scene("    - source: '画面' (game_capture)")+"\n"+stream))
	s := r.Symptoms[0]
	if s.Label != "描画の遅れ" || s.Verdict != "worsened" || s.Good.Label != "0.0%" || s.Bad.Label != "5.0%" || *s.Bad.Percent != 5 {
		t.Errorf("症状 = %+v", s)
	}
	if e := s.Bad.Evidence; len(e) != 1 || e[0].Line != 4 || !strings.Contains(e[0].Text, "(5.0%)") {
		t.Errorf("症状の根拠 = %+v", e)
	}
	if !r.Ranked || len(r.Findings) != 1 {
		t.Fatalf("Findings = %+v", r.Findings)
	}
	f := r.Findings[0]
	if f.Rank != 1 || f.LikelihoodLabel != "高" || f.Title != "素材の追加" || f.Subject != "画面" || f.Bad[0].Line != 7 {
		t.Errorf("違い = %+v", f)
	}
}

func TestR3_4_R3_10_Headlines(t *testing.T) {
	for _, tt := range []struct {
		name      string
		good, bad Input
		want      string
		ranked    bool
	}{
		{"悪化あり", log(version, stream), log(version, stream, lag), "描画の遅れ", true},
		{"悪化なし", log(version, stream), log(version, stream), "ログ上は悪化が見つからない", false},
		{"判断できない", log(version, stream), log(version), "判断できない", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := run(t, tt.good, tt.bad)
			if !strings.Contains(r.Headline, tt.want) || r.Ranked != tt.ranked {
				t.Errorf("Headline = %q, Ranked = %v", r.Headline, r.Ranked)
			}
		})
	}
}

func TestR2_3_R3_5_R3_8_Labels(t *testing.T) {
	r := run(t, log(version), log(version, "==== Streaming Start ===="))
	if s := r.Symptoms[0]; s.Good.Label != "記録なし" || s.Bad.Label != "不明" || s.Good.Percent != nil || s.VerdictLabel != "比べられない" {
		t.Errorf("= %+v", s)
	}
	i := slices.IndexFunc(r.Unknowns, func(u Unknown) bool { return u.Kind == "gpu" })
	if i < 0 || r.Unknowns[i].Label != "GPU" || r.Unknowns[i].Where != "両方のログ" {
		t.Errorf("Unknowns = %+v", r.Unknowns)
	}
}

func TestR7_3_NamesFromEitherLog(t *testing.T) {
	a, b := log(version, "CPU Name: hanako-PC", `open C:\Users\hanako\x`), log(version, "CPU Name: Z hanako-PC")
	a.Name, b.Name = "a.txt", "b.txt"
	for _, in := range [][2]Input{{a, b}, {b, a}} {
		out, _ := json.Marshal(run(t, in[0], in[1]))
		if bytes.Contains(out, []byte("hanako")) || !bytes.Contains(out, []byte("PC")) {
			t.Errorf("片方のログにだけパスがあると、伏せられない: %s", out)
		}
	}
}

func TestR2_3_R3_10_R3_11_WhatIsUnknown(t *testing.T) {
	const drop = "Output 'simple_stream': Number of dropped frames due to insufficient bandwidth/connection stalls: 4 (4.0%)"
	r := run(t, log(version, "CPU Name: A", stream), log(version, stream, lag, drop, "==== Recording Start ===="))
	s := r.Symptoms[0].Bad
	if r.Headline != "「描画の遅れ」と「回線による欠落」が悪化しています。" || s.Label != "5.0%(途中まで)" || !s.Partial || !strings.Contains(s.Where, "配信の1回目") {
		t.Errorf("Headline = %q, Bad = %+v", r.Headline, s)
	}
	if r.Good.Lines != 5 || r.Bad.Lines != 7 {
		t.Errorf("行数 = %d, %d", r.Good.Lines, r.Bad.Lines)
	}
	where := func(r *Report) string {
		for _, u := range r.Unknowns {
			if u.Kind == "cpu" {
				return u.Where
			}
		}
		return ""
	}
	if a, b := where(r), where(run(t, log(version, stream), log(version, "CPU Name: A", stream))); a != "悪いログ" || b != "良いログ" {
		t.Errorf("どちらのログで不明か: %s, %s", a, b)
	}
	const rec = "Output 'simple_file_output': stopping\nOutput 'simple_file_output': Total drawn frames: 216000"
	if h := run(t, log(version, stream), log(version, rec)).Headline; !strings.HasPrefix(h, "「回線による欠落」を比べられないため") {
		t.Errorf("Headline = %q", h)
	}
	if h := run(t, log(version), log(version)).Headline; !strings.HasPrefix(h, "症状を比べられないため") {
		t.Errorf("Headline = %q", h)
	}
	if len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "可能性") {
		t.Errorf("断定できないことを伝えていない: %q", r.Notes)
	}
}

func TestR5_2_ByteIdentical(t *testing.T) {
	var src []string
	for i := range 40 {
		src = append(src, fmt.Sprintf("    - source: 's%d' (browser_source)", i))
	}
	good, bad := log(version, stream, "  Loaded Modules:\n    a.dll", "-"), log(version, scene(src...), "  Loaded Modules:\n    b.dll\n    c.dll", "-", stream, lag)
	first, _ := json.Marshal(run(t, good, bad))
	for range 100 {
		if again, _ := json.Marshal(run(t, good, bad)); !bytes.Equal(first, again) {
			t.Fatal("同じ入力で結果が違う")
		}
	}
}

func TestR7_3_EveryFieldRedacted(t *testing.T) {
	secret := `testuser a@mail.example.com 192.0.2.9 live_12345_AbCdE`
	good := log(version, "CPU Name: "+secret, stream, "[x264 encoder: 'simple_video_stream'] settings:\n\trate_control: "+secret, scene("    - source: '"+secret+"' (browser_source)", "        - filter: '"+secret+"' (clut_filter)"), stream)
	bad := log(version, "CPU Name: x "+secret, "  Loaded Modules:\n    "+secret+".dll", "-", stream, lag, "[x264 encoder: 'simple_video_stream'] settings:\n\trate_control: y", scene("    - source: 'z "+secret+"' (browser_source)"), "C:\\Users\\testuser\\x", stream)
	b, err := json.Marshal(run(t, good, bad))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"testuser", "a@mail", "192.0.2.9", "live_12345"} {
		if bytes.Contains(b, []byte(s)) {
			t.Errorf("%q が結果に残っている", s)
		}
	}
	if !bytes.Contains(b, []byte("2026-12-20 20-00-00.txt")) || bytes.Contains(b, []byte("logs")) {
		t.Error("ファイル名だけを、フォルダなしで示すはず")
	}
}

func TestR7_3_SettingValuesAndFileNames(t *testing.T) {
	set := func(v, driver string) []string {
		return []string{version, "Available Video Adapters: ", "\tAdapter 0: G", "\t  Driver Version: " + driver, "Loading up D3D11 on adapter G (0)", "[x264 encoder: 'simple_video_stream'] settings:\n\tpassphrase: " + v, stream}
	}
	good, bad := log(set("hunterone", "31.0.101.200")...), log(set("huntertwo", "31.0.101.210")...)
	good.Name, bad.Name = "/home/hanako/hanako-good.txt", "/home/hanako/x.txt"
	r := run(t, good, bad)
	b, _ := json.Marshal(r)
	if bytes.Contains(b, []byte("hunter")) || bytes.Contains(b, []byte("hanako")) || r.Good.Name != "[ユーザー名]-good.txt" {
		t.Errorf("設定の値かファイル名が残った: %s", b)
	}
	if !bytes.Contains(b, []byte(`"31.0.101.200"`)) || !bytes.Contains(b, []byte(`"31.0.101.210"`)) {
		t.Errorf("ドライバーの版が読めない: %s", b)
	}
}

func TestR1_5_Q2_HeavyLogs(t *testing.T) {
	var many, names []string
	for i := range 20_000 {
		many = append(many, fmt.Sprintf("    - source: 's%d' (x)", i))
		names = append(names, fmt.Sprintf("/home/u%d/a", i))
	}
	repeat := func(s string, n int) string { return strings.TrimSuffix(strings.Repeat(s+"\n", n), "\n") }
	ok := log(version, scene(), stream)
	for _, tt := range []struct {
		name string
		log  Input
		err  bool
	}{
		{"素材が多すぎる", log(version, scene(many...), stream), true},
		{"多い素材と、多いシーンの削除", log(version, scene(many[:9000]...), repeat("User added scene 'q'\nUser Removed scene 'q'", 9000), stream), true},
		{"多い素材と、多い終了", log(version, scene(many[:5000]...), repeat("x\n"+stream, 5000)), false},
		{"多い素材と、多い表示の切り替え", log(version, scene(many[:9000]...), repeat("User set sceneitem 's1' (1) on scene 'S' to disabled", 9000), stream), true},
		{"1行に詰めた終了", log(version, stream, strings.Repeat("Output 'simple_stream': stopping", 400_000)+"x"), false},
		{"多いユーザー名", log(version, scene(many[:5000]...), strings.Join(names, "\n"), stream), false},
		{"再接続のたびに設定が出る", log(version, repeat("[x264 encoder: 'simple_video_stream'] settings:\n\ta: 1\n\tb: 1\n\tc: 1\n\td: 1\n"+stream, 5000)), false},
		{"ふつうに大きい構成", log(version, scene(many[:1000]...), repeat("User set sceneitem 's1' (1) on scene 'S' to disabled", 1000), repeat("x\n"+stream, 100)), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			start := time.Now()
			_, err := Run(ok, tt.log)
			if tt.err != errors.Is(err, obslog.ErrTooComplex) {
				t.Errorf("err = %v", err)
			}
			if tt.err && !strings.HasPrefix(Messages(err)[0], "悪いログ") {
				t.Errorf("どちらのログか分からない: %q", Messages(err))
			}
			if d := time.Since(start); d > 10*time.Second {
				t.Errorf("%v かかった", d)
			}
		})
	}
}

func TestR7_3_LongEvidenceCutAfterRedaction(t *testing.T) {
	pad := strings.Repeat("あ", maxEvidence-30)
	bad := log(version, stream, lag, scene("    - source: '"+pad+" live_123456789_AbCdEfGhIjKlMnOp' (browser_source)"), stream)
	r := run(t, log(version, scene(), stream), bad)
	for _, e := range r.Findings[0].Bad {
		if strings.Contains(e.Text, "live_1") || len([]rune(e.Text)) > maxEvidence+1 {
			t.Errorf("切ってから伏せたため、一部が残った: …%s", e.Text[len(e.Text)-60:])
		}
	}
}
