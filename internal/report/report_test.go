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
