package eval

import (
	"os"
	"testing"
	"testing/fstest"

	"github.com/tarou5511/obslogdiff/internal/diagnose"
)

func TestQ3_Outcomes(t *testing.T) {
	const (
		stop  = "20:00:00.000: Output 'simple_stream': stopping\n20:00:00.000: Output 'simple_stream': Total drawn frames: 216000\n"
		lag   = "20:00:00.000: Output 'simple_stream': Number of lagged frames due to rendering lag/stalls: 5 (5.0%)\n"
		scene = "20:00:00.000: Loaded scenes:\n20:00:00.000: - scene 'S':\n"
		end   = "20:00:00.000: ==== Streaming Stop ====\n"
		line  = "20:00:00.000: ----------------\n"
		video = "20:00:00.000: video settings reset:\n20:00:00.000: \tbase resolution:   1x1\n20:00:00.000: \toutput resolution: 1x1\n20:00:00.000: \tfps:               "
	)
	item := func(n, id string) string { return "20:00:00.000:     - source: '" + n + "' (" + id + ")\n" }
	good := video + "30/1\n" + scene + line + stop + end
	bad := video + "60/1\n" + scene + item("a", "browser_source") + item("b", "browser_source") + item("c", "text_x") + line + stop + lag + end
	file := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
	for _, tt := range []struct {
		name, answer string
		detected     bool
		rank         int
		top3         bool
	}{
		{"名前まで照合", `{"symptom":"render_lag","cause":{"kinds":["source.added"],"subject":"b"}}`, true, 3, true},
		{"種類だけで照合", `{"symptom":"render_lag","cause":{"kinds":["video.fps"],"subject":"何でも"}}`, true, 1, true},
		{"4位", `{"symptom":"render_lag","cause":{"kinds":["source.added"],"subject":"c"}}`, true, 4, false},
		{"見つからない", `{"symptom":"render_lag","cause":{"kinds":["source.added"],"subject":"z"}}`, true, 0, false},
		{"症状が違えば正解にしない", `{"symptom":"encode_lag","cause":{"kinds":["video.fps"],"subject":""}}`, false, 1, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			os, err := Run(fstest.MapFS{"x/good.txt": file(good), "x/bad.txt": file(bad), "x/case.json": file(tt.answer)})
			if err != nil || len(os) != 1 {
				t.Fatal(os, err)
			}
			if o := os[0]; o.Detected != tt.detected || o.Rank != tt.rank || o.Top(3) != tt.top3 || o.Chance(3) != 0.75 {
				t.Errorf("%+v", o)
			}
		})
	}
	if !matches(diagnose.Finding{Kind: "filter.added", Subject: "ぼかし(カメラ)"}, caseOf("filter.added", "ぼかし")) ||
		matches(diagnose.Finding{Kind: "filter.added", Subject: "ぼかし2(カメラ)"}, caseOf("filter.added", "ぼかし")) {
		t.Error("名前の照合が違う")
	}
}

func caseOf(kind, subject string) (c Case) {
	c.Cause.Kinds, c.Cause.Subject = []string{kind}, subject
	return c
}

func TestQ3_TuningCases(t *testing.T) {
	outcomes, err := Run(os.DirFS("../../testdata/tuning"))
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range outcomes {
		if !o.Top(3) {
			t.Errorf("調整用の見本 %s: 症状の検出 %v、順位 %d/%d", o.Name, o.Detected, o.Rank, o.Total)
		}
	}
}
