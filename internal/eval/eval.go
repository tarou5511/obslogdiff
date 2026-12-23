// Package eval は、正しい答えが分かっている見本で、順位の正しさを測る(Q3)。
package eval

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/tarou5511/obslogdiff/internal/diagnose"
)

// Case は、見本1組の正解。
type Case struct {
	Symptom string `json:"symptom"` // 悪化した症状
	Cause   struct {
		Kinds   []string `json:"kinds"`   // 正解とみなす違いの種類
		Subject string   `json:"subject"` // 素材、フィルター、プラグインの名前
	} `json:"cause"`
}

// Outcome は、見本1組の結果。
type Outcome struct {
	Name     string
	Symptom  string
	Detected bool // 正解の症状を「悪化」と判定したか
	Rank     int  // 正解の順位。見つからなければ0
	Total    int  // 違いの数
}

// Top は、正解が上位n件に入ったか。症状を見つけられなければ、順位があっても正解にしない。
func (o Outcome) Top(n int) bool { return o.Detected && o.Rank > 0 && o.Rank <= n }

// Chance は、違いをでたらめに並べたときに、正解が上位n件に入る割合。
func (o Outcome) Chance(n int) float64 {
	if o.Total == 0 {
		return 0
	}
	return min(1, float64(n)/float64(o.Total))
}

// Run は、フォルダごとの見本をすべて評価する。
func Run(root fs.FS) ([]Outcome, error) {
	dirs, err := fs.ReadDir(root, ".")
	if err != nil {
		return nil, err
	}
	var out []Outcome
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		o, err := one(root, d.Name())
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.Name(), err)
		}
		out = append(out, o)
	}
	return out, nil
}

func one(root fs.FS, dir string) (Outcome, error) {
	var data [3][]byte
	for i, name := range []string{"case.json", "good.txt", "bad.txt"} {
		b, err := fs.ReadFile(root, path.Join(dir, name))
		if err != nil {
			return Outcome{}, err
		}
		data[i] = b
	}
	var c Case
	if err := json.Unmarshal(data[0], &c); err != nil {
		return Outcome{}, err
	}
	r, err := diagnose.Run(diagnose.Input{Data: data[1]}, diagnose.Input{Data: data[2]})
	if err != nil {
		return Outcome{}, err
	}
	o := Outcome{Name: dir, Symptom: c.Symptom, Total: len(r.Findings)}
	o.Detected = slices.ContainsFunc(r.Symptoms, func(s diagnose.Symptom) bool { return s.ID == c.Symptom && s.Verdict == "worsened" })
	o.Rank = 1 + slices.IndexFunc(r.Findings, func(f diagnose.Finding) bool { return matches(f, c) })
	return o, nil
}

// matches は、違いが正解かを返す。同じ種類が複数ありうるものだけ、名前も照合する。
func matches(f diagnose.Finding, c Case) bool {
	if !slices.Contains(c.Cause.Kinds, f.Kind) {
		return false
	}
	item, _, _ := strings.Cut(f.Kind, ".")
	if c.Cause.Subject == "" || !slices.Contains([]string{"source", "filter", "plugin"}, item) {
		return true
	}
	// フィルターは「名前(素材)」、プラグインは「名前.dll」の形で出る。
	rest, ok := strings.CutPrefix(f.Subject, c.Cause.Subject)
	return ok && (rest == "" || rest[0] == '(' || rest[0] == '.')
}
