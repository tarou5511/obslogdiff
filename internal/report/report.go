// Package report は、結果を文字とJSONで出力する。
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/tarou5511/obslogdiff/internal/diagnose"
)

// Text は、結果を文字で書く(R8.2)。
func Text(w io.Writer, r *diagnose.Report) error {
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	if r.Sample {
		p("※ これは見本のログの結果です。あなたのログではありません。\n")
	}
	p("良いログ: %s", r.Good.Name)
	p("悪いログ: %s", r.Bad.Name)
	p("\n結論: %s", r.Headline)

	p("\n■ 症状(良い日 → 悪い日)")
	for _, s := range r.Symptoms {
		p("  %s: %s → %s  %s", s.Label, s.Good.Label, s.Bad.Label, s.VerdictLabel)
		evidence(p, "    ", s.Good.Evidence, s.Bad.Evidence)
	}

	if r.Ranked {
		p("\n■ 関係していそうな違い(可能性の高い順)")
	} else {
		p("\n■ 違いの一覧(順位なし)")
	}
	if len(r.Findings) == 0 {
		p("  違いは見つかりませんでした。")
	}
	for _, f := range r.Findings {
		head := f.Title
		if f.Subject != "" {
			head += ": " + f.Subject
		}
		if r.Ranked {
			head = fmt.Sprintf("%d. [%s] %s", f.Rank, f.LikelihoodLabel, head)
		} else {
			head = "・" + head
		}
		p("  %s", head)
		p("     変化: %s", Change(f))
		if f.Detail != "" {
			p("     %s", f.Detail)
		}
		if f.Reason != "" {
			p("     理由: %s", f.Reason)
		}
		for _, n := range f.NextSteps {
			p("     次に試すこと: %s", n)
		}
		evidence(p, "     ", f.Good, f.Bad)
	}

	if len(r.Unknowns) > 0 {
		p("\n■ 読み取れず、比べられなかった項目")
		for _, u := range r.Unknowns {
			p("  %s(%s)", u.Label, u.Where)
		}
	}
	p("")
	for _, n := range r.Notes {
		p("注意: %s", n)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// Change は、変化を「前 → 後」の形にする。
func Change(f diagnose.Finding) string {
	before, after := f.Before, f.After
	if before == "" {
		before = "なし"
	}
	if after == "" {
		after = "なし"
	}
	return before + " → " + after
}

func evidence(p func(string, ...any), indent string, good, bad []diagnose.Evidence) {
	for _, e := range good {
		p("%s良いログ %d行目: %s", indent, e.Line, e.Text)
	}
	for _, e := range bad {
		p("%s悪いログ %d行目: %s", indent, e.Line, e.Text)
	}
}

// JSON は、同じ結果をJSONで書く(R8.3)。
func JSON(w io.Writer, r *diagnose.Report) error {
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false) // 画面に埋め込まず、人が読むこともあるため
	e.SetIndent("", "  ")
	return e.Encode(r)
}
