package diagnose

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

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
