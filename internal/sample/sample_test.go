package sample

import "testing"

func TestR8_4_Sample(t *testing.T) {
	r, err := Report()
	if err != nil {
		t.Fatal(err)
	}
	if !r.Sample || r.Conclusion != "worsened" || len(r.Findings) < 4 || r.Findings[0].Likelihood != "high" {
		t.Errorf("見本として分かりやすい結果になっていない: %+v", r)
	}
}
