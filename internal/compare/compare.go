// Package compare は、2つのログの症状を比べ、設定と構成の違いを検出する。
package compare

import "github.com/tarou5511/obslogdiff/internal/obslog"

// Symptom は症状の種類。
type Symptom string

const (
	RenderLag   Symptom = "render_lag"
	EncodeLag   Symptom = "encode_lag"
	NetworkDrop Symptom = "network_drop"
)

// Verdict は症状を比べた結果。
type Verdict string

const (
	WorsenedVerdict Verdict = "worsened"
	NotWorsened     Verdict = "not_worsened"
	Incomparable    Verdict = "incomparable" // 「悪化していない」とは違う(R3.9)
)

// Conclusion は、3つの症状をまとめた結論(R3.4、R3.10)。
type Conclusion string

const (
	SomeWorsened Conclusion = "worsened"
	NoneWorsened Conclusion = "not_worsened"
	Undetermined Conclusion = "undetermined"
)

// SymptomResult は、1つの症状を並べたもの(R3.1)。
type SymptomResult struct {
	Symptom   Symptom
	Good, Bad obslog.Measure
	Verdict   Verdict
}

// 違いの向きと分類。向きは負荷で決める。
const (
	Up     = "up"
	Down   = "down"
	Slight = "slight" // わずかな変化
	Hidden = "hidden" // 非表示のまま追加された
)

// Difference は、2つのログの間で変わったもの(R4)。Kind と Class の一覧は design.md の4章にある。
type Difference struct {
	Kind, Class, Subject string
	Before, After        string
	Detail               string // まとめた違いの説明(R4.4)
	Good, Bad            []obslog.Evidence
}

// UnknownItem は、読み取れず比べられなかった項目(R2.3)。
type UnknownItem struct {
	Kind          string
	InGood, InBad bool
}

// Result は比較の結果。
type Result struct {
	Conclusion  Conclusion
	Symptoms    []SymptomResult
	Differences []Difference
	Unknowns    []UnknownItem
}

// Compare は2つのログを比べる。
func Compare(good, bad *obslog.Log) Result {
	r := Result{Conclusion: NoneWorsened}
	for _, s := range []struct {
		symptom   Symptom
		good, bad obslog.Measure
	}{
		{RenderLag, good.RenderLag, bad.RenderLag},
		{EncodeLag, good.EncodeLag, bad.EncodeLag},
		{NetworkDrop, good.NetworkDrop, bad.NetworkDrop},
	} {
		v := judge(s.good, s.bad)
		r.Symptoms = append(r.Symptoms, SymptomResult{s.symptom, s.good, s.bad, v})
		if v == WorsenedVerdict {
			r.Conclusion = SomeWorsened
		} else if v == Incomparable && r.Conclusion != SomeWorsened {
			r.Conclusion = Undetermined
		}
	}
	r.Differences, r.Unknowns = differences(&good.Config, &bad.Config)
	return r
}

func judge(good, bad obslog.Measure) Verdict {
	switch {
	case good.State != obslog.Measured || bad.State != obslog.Measured:
		return Incomparable
	case Worsened(good.Rate, bad.Rate):
		return WorsenedVerdict
	case good.Partial || bad.Partial:
		return Incomparable // 残りの回で悪化したかもしれない(R3.11)
	}
	return NotWorsened
}

// Worsened は、症状が「悪化」したかを判定する(R3.3、R3.6)。
func Worsened(good, bad obslog.Permille) bool {
	const point = 10 // 1.0ポイント
	diff := bad - good
	return diff >= 1*point && bad >= 2*good || diff >= 10*point
}
