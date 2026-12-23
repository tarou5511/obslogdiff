package diagnose

import (
	"fmt"
	"strings"

	"github.com/tarou5511/obslogdiff/internal/compare"
	"github.com/tarou5511/obslogdiff/internal/obslog"
	"github.com/tarou5511/obslogdiff/internal/redact"
	"github.com/tarou5511/obslogdiff/internal/rules"
)

// view は、比較の結果を表示用に変える。ログから来た文字列は、必ず r を通す。
type view struct{ r *redact.Redactor }

var symptomLabels = map[compare.Symptom]string{
	compare.RenderLag:   "描画の遅れ",
	compare.EncodeLag:   "エンコードの遅れ",
	compare.NetworkDrop: "回線による欠落",
}

var verdictLabels = map[compare.Verdict]string{
	compare.WorsenedVerdict: "悪化",
	compare.NotWorsened:     "悪化なし",
	compare.Incomparable:    "比べられない",
}

var likelihoodLabels = map[rules.Likelihood]string{
	rules.High: "高", rules.Medium: "中", rules.Low: "低", rules.Unclear: "関係不明",
}

var itemLabels = map[string]string{
	"obs.version": "OBSの版", "os.version": "OSの版", "cpu": "CPU", "gpu": "GPU", "gpu.driver": "GPUのドライバー", "memory": "メモリ",
	"video.base_resolution": "基本解像度", "video.output_resolution": "出力解像度", "video.fps": "fps",
	"video.format": "映像の形式", "video.downscale_filter": "縮小の方法", "video.color": "色の設定",
	"audio.sample_rate": "音声のサンプルレート", "audio.speakers": "音声のチャンネル",
	"plugin": "プラグイン", "source": "素材", "filter": "フィルター", "encoder": "エンコーダー",
	"encoder.type": "エンコーダーの種類", "encoder.rate_control": "ビットレートの方式", "encoder.quality": "エンコーダーの画質",
	"encoder.preset": "エンコーダーのプリセット", "encoder.bitrate": "ビットレート", "encoder.resolution": "エンコーダーの解像度",
	"encoder.option":    "エンコーダーの設定",
	"source.visibility": "素材の表示・非表示", "source.partial": "素材とフィルターの一部(ログが省略されている)",
	"plugin.partial": "プラグインの一部(ログが省略されている)",
}

var changeLabels = map[string]string{
	"added": "の追加", "removed": "の削除", "enabled": "の表示", "disabled": "の非表示", "renamed": "の名前の変更か入れ替え",
}

func title(kind string) string {
	if l, ok := itemLabels[kind]; ok {
		return l + "の変更"
	}
	item, change, _ := strings.Cut(kind, ".")
	return itemLabels[item] + changeLabels[change]
}

func (v view) report(c compare.Result, fs []rules.Finding) *Report {
	r := &Report{
		Conclusion: string(c.Conclusion),
		Ranked:     c.Conclusion == compare.SomeWorsened,
		Symptoms:   []Symptom{}, Findings: []Finding{}, Unknowns: []Unknown{},
		Notes: []string{"ここに示すのは「可能性」です。ログの比較だけでは、理由を断定できません。"},
	}
	var worse, unclear []string
	for _, s := range c.Symptoms {
		label := symptomLabels[s.Symptom]
		r.Symptoms = append(r.Symptoms, Symptom{
			ID: string(s.Symptom), Label: label, Verdict: string(s.Verdict), VerdictLabel: verdictLabels[s.Verdict],
			Good: v.measure(s.Good), Bad: v.measure(s.Bad),
		})
		switch s.Verdict {
		case compare.WorsenedVerdict:
			worse = append(worse, "「"+label+"」")
		case compare.Incomparable:
			unclear = append(unclear, "「"+label+"」")
		}
	}
	switch c.Conclusion {
	case compare.SomeWorsened:
		r.Headline = strings.Join(worse, "と") + "が悪化しています。"
	case compare.NoneWorsened:
		r.Headline = "ログ上は悪化が見つからない状態です。違いの一覧だけを示します。"
	default:
		what := strings.Join(unclear, "と")
		if len(unclear) == len(c.Symptoms) {
			what = "症状"
		}
		r.Headline = what + "を比べられないため、悪化したかを判断できない状態です。違いの一覧だけを示します。"
	}
	for i, f := range fs {
		r.Findings = append(r.Findings, v.finding(f, i+1, r.Ranked))
	}
	for _, u := range c.Unknowns {
		where := "両方のログ"
		if !u.InBad {
			where = string(Good)
		} else if !u.InGood {
			where = string(Bad)
		}
		r.Unknowns = append(r.Unknowns, Unknown{u.Kind, itemLabels[u.Kind], where})
	}
	return r
}

func (v view) measure(m obslog.Measure) Measure {
	out := Measure{Evidence: v.evidence(m.Evidence)}
	switch m.State {
	case obslog.Measured:
		p := float64(m.Rate) / 10
		out.State, out.Percent, out.Partial = "measured", &p, m.Partial
		out.Label, out.Where = fmt.Sprintf("%.1f%%", p), v.r.String(m.Where)
		if m.Partial {
			out.Label += "(途中まで)"
		}
	case obslog.Unknown:
		out.State, out.Label = "unknown", "不明"
	default:
		out.State, out.Label = "no_record", "記録なし"
	}
	return out
}

func (v view) finding(f rules.Finding, rank int, ranked bool) Finding {
	d := f.Difference
	key := "" // 値の項目名。鍵や版を見分けるために使う
	switch d.Kind {
	case "gpu.driver":
		key = "Driver Version"
	case "encoder.option":
		_, key, _ = strings.Cut(d.Subject, " ")
	}
	out := Finding{
		Kind: d.Kind, Title: title(d.Kind),
		Subject: v.r.String(d.Subject), Before: v.r.Value(key, d.Before), After: v.r.Value(key, d.After), Detail: v.r.String(d.Detail),
		Likelihood: string(f.Likelihood), LikelihoodLabel: likelihoodLabels[f.Likelihood], Score: f.Score,
		Reason: f.Reason, NextSteps: append([]string{}, f.NextSteps...),
		Good: v.evidence(d.Good), Bad: v.evidence(d.Bad),
	}
	if ranked {
		out.Rank, out.Symptom = rank, string(f.Symptom)
	}
	return out
}

func (v view) evidence(evs []obslog.Evidence) []Evidence {
	out := make([]Evidence, 0, len(evs))
	for _, e := range evs {
		// 先に切ると、途中で切れた配信キーなどを見分けられない。伏せてから切る。
		text := []rune(v.r.String(e.Text))
		if len(text) > maxEvidence {
			text = append(text[:maxEvidence:maxEvidence], '…')
		}
		out = append(out, Evidence{e.Line, string(text)})
	}
	return out
}
