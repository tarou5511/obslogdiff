package report

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/tarou5511/obslogdiff/internal/diagnose"
	"github.com/tarou5511/obslogdiff/internal/sample"
)

func sampleReport(t *testing.T) *diagnose.Report {
	t.Helper()
	r, err := sample.Report()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestR8_2_Text(t *testing.T) {
	r := sampleReport(t)
	var b bytes.Buffer
	if err := Text(&b, r); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	last := -1
	for _, want := range []string{"見本", r.Headline, "描画の遅れ", "[高]", r.Findings[0].Title, r.Findings[0].Reason, r.Findings[0].NextSteps[0]} {
		i := strings.Index(out, want)
		if i < last {
			t.Errorf("%q がないか、順番が違う\n%s", want, out)
		}
		last = i
	}
	for _, f := range r.Findings {
		for _, e := range append(append([]diagnose.Evidence{}, f.Good...), f.Bad...) {
			if !strings.Contains(out, e.Text) {
				t.Errorf("根拠の行がない: %d行目 %s", e.Line, e.Text)
			}
		}
	}
	for _, u := range r.Unknowns {
		if !strings.Contains(out, u.Label) {
			t.Errorf("不明の項目がない: %s", u.Label)
		}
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

func TestR3_1_R3_4_R6_1_R6_2_TextLayout(t *testing.T) {
	const head = "良いログ: 名良\n悪いログ: 名悪\n\n結論: 見出し\n\n■ 症状(良い日 → 悪い日)\n  描画の遅れ: 0.5% → 5.0%  悪化\n    良いログ 11行目: 症状良\n    悪いログ 22行目: 症状悪\n\n"
	const tail = "     良いログ 33行目: 違良\n     悪いログ 44行目: 違悪\n\n■ 読み取れず、比べられなかった項目\n  GPU(悪いログ)\n\n注意: 注意書き\n"
	for ranked, middle := range map[bool]string{
		true:  "■ 関係していそうな違い(可能性の高い順)\n  1. [高] 題: 対象\n     変化: なし → 新\n     詳しく\n     理由: 理由文\n     次に試すこと: 次の一手\n",
		false: "■ 違いの一覧(順位なし)\n  ・題: 対象\n     変化: なし → 新\n     詳しく\n",
	} {
		var b bytes.Buffer
		if err := Text(&b, fixture(ranked)); err != nil || b.String() != head+middle+tail {
			t.Errorf("ranked=%v err=%v\n%s", ranked, err, b.String())
		}
	}
	var b bytes.Buffer
	if Text(&b, &diagnose.Report{}); !strings.Contains(b.String(), "違いは見つかりませんでした") {
		t.Errorf("違いがないことを示していない\n%s", b.String())
	}
}

func TestR8_3_JSONRoundTrip(t *testing.T) {
	r := sampleReport(t)
	var b bytes.Buffer
	if err := JSON(&b, r); err != nil {
		t.Fatal(err)
	}
	var back diagnose.Report
	if err := json.Unmarshal(b.Bytes(), &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r, &back) {
		t.Error("文字の出力と同じ結果になっていない")
	}
	if strings.Contains(b.String(), ": null") && !strings.Contains(b.String(), `"percent": null`) {
		t.Error("空の一覧は null ではなく [] にする")
	}
	empty := &diagnose.Report{Symptoms: []diagnose.Symptom{}, Findings: []diagnose.Finding{}, Unknowns: []diagnose.Unknown{}, Notes: []string{"<a> & b"}}
	b.Reset()
	if err := JSON(&b, empty); err != nil || strings.Contains(b.String(), "null") || !strings.Contains(b.String(), "<a> & b") {
		t.Errorf("err = %v\n%s", err, b.String())
	}
}
