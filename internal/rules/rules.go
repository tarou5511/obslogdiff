// Package rules は、症状との関係の強さで違いに順位を付ける。
//
// 点数と説明は rules.json で持つ。点数を変えるときは、理由を docs/evaluation.md に書く。
package rules

import (
	"cmp"
	_ "embed" // rules.json を実行ファイルに入れる
	"encoding/json"
	"slices"
	"strings"

	"github.com/tarou5511/obslogdiff/internal/compare"
)

// Likelihood は、悪化に関係している可能性。
type Likelihood string

const (
	Unranked Likelihood = ""        // 悪化した症状がないので、順位を付けていない(R3.4)
	High     Likelihood = "high"    // 70点以上
	Medium   Likelihood = "medium"  // 40〜69点
	Low      Likelihood = "low"     // 39点以下
	Unclear  Likelihood = "unknown" // 表にない。関係不明(R5.4)
)

// Finding は、順位を付けた違い。
type Finding struct {
	Difference compare.Difference
	Likelihood Likelihood
	Score      int
	Symptom    compare.Symptom // 点数の元になった症状
	Reason     string
	NextSteps  []string
}

//go:embed rules.json
var rulesJSON []byte

type rule struct {
	Keys                    []string // 種類、または「種類:分類」
	Render, Encode, Network int
	Why                     string
	Next                    []string
}

func (r rule) score(s compare.Symptom) int {
	switch s {
	case compare.RenderLag:
		return r.Render
	case compare.EncodeLag:
		return r.Encode
	}
	return r.Network
}

var table = func() (t struct {
	Relief int // 負荷が下がる変化と、わずかな変化の点数
	Swap   int // 名前の変更か入れ替えの点数
	Rules  []rule
}) {
	// 表は実行ファイルの一部なので、読めなければ作り間違い。
	if err := json.Unmarshal(rulesJSON, &t); err != nil {
		panic("rules.json: " + err.Error())
	}
	return t
}()

func find(d compare.Difference) (rule, bool) {
	for _, r := range table.Rules {
		if slices.Contains(r.Keys, d.Kind) || slices.Contains(r.Keys, d.Kind+":"+d.Class) {
			return r, true
		}
	}
	return rule{}, false
}

func likelihood(score int) Likelihood {
	switch {
	case score >= 70:
		return High
	case score >= 40:
		return Medium
	}
	return Low
}

var symptomNames = map[compare.Symptom]string{
	compare.RenderLag: "描画の遅れ", compare.EncodeLag: "エンコードの遅れ", compare.NetworkDrop: "回線による欠落",
}

// Rank は、可能性の高い順に並べる。悪化した症状がなければ、順位を付けずに元の順で返す(R3.4、R3.10)。
func Rank(r compare.Result) []Finding {
	var worsened []compare.Symptom
	for _, s := range r.Symptoms {
		if s.Verdict == compare.WorsenedVerdict {
			worsened = append(worsened, s.Symptom)
		}
	}
	out := make([]Finding, 0, len(r.Differences))
	for _, d := range r.Differences {
		if len(worsened) == 0 {
			out = append(out, Finding{Difference: d})
			continue
		}
		out = append(out, evaluate(d, worsened))
	}
	if len(worsened) == 0 {
		return out
	}
	slices.SortStableFunc(out, func(a, b Finding) int {
		if (a.Likelihood == Unclear) != (b.Likelihood == Unclear) {
			if a.Likelihood == Unclear {
				return 1
			}
			return -1
		}
		return cmp.Or(
			cmp.Compare(b.Score, a.Score),
			cmp.Compare(compare.KindOrder(a.Difference.Kind), compare.KindOrder(b.Difference.Kind)),
			strings.Compare(a.Difference.Subject, b.Difference.Subject),
		)
	})
	return out
}

func evaluate(d compare.Difference, worsened []compare.Symptom) Finding {
	f := Finding{Difference: d, Symptom: worsened[0]}
	fixed := func(score int, reason string) Finding {
		f.Score, f.Likelihood, f.Reason = score, likelihood(score), reason
		return f
	}
	relief := d.Class == compare.Down
	if d.Kind == "memory" { // メモリだけは、増えるほど楽になる
		relief = d.Class == compare.Up
	}
	switch {
	case d.Class == compare.Slight:
		return fixed(table.Relief, "変化がわずかで、負荷はほとんど変わらないため。")
	case d.Class == compare.Hidden:
		return fixed(table.Relief, "追加されたが非表示で、ふつうは負荷にならないため。")
	case relief, strings.HasSuffix(d.Kind, ".removed"), strings.HasSuffix(d.Kind, ".disabled"):
		return fixed(table.Relief, "負荷が下がる向きの変化で、悪化の理由になりにくいため。")
	case strings.HasSuffix(d.Kind, ".renamed"):
		return fixed(table.Swap, "名前だけの変更なら負荷は変わらないが、別の素材に入れ替えた場合は影響することがあるため。")
	}
	rule, ok := find(d)
	if !ok {
		f.Likelihood, f.Reason = Unclear, "この変化と症状の関係は分かっていないため、判断していない。"
		return f
	}
	for _, s := range worsened {
		if n := rule.score(s); n > f.Score {
			f.Score, f.Symptom = n, s
		}
	}
	f.Likelihood, f.Reason = likelihood(f.Score), rule.Why
	if f.Likelihood == Low {
		f.Reason = "今回悪化した症状(" + symptomNames[f.Symptom] + ")との関係は弱いと考えられるため。"
		return f
	}
	f.NextSteps = rule.Next
	return f
}
