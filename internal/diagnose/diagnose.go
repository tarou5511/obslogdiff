// Package diagnose は、読み取りから順位付けまでをつなぎ、伏せ字を済ませた表示用の結果を作る。
//
// 画面、文字、JSONの出力は、このパッケージの Report だけを受け取る。
// 元のログの文字列をほかの経路で渡さないことで、伏せ忘れを防ぐ(R7.3)。
package diagnose

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/tarou5511/obslogdiff/internal/compare"
	"github.com/tarou5511/obslogdiff/internal/obslog"
	"github.com/tarou5511/obslogdiff/internal/redact"
	"github.com/tarou5511/obslogdiff/internal/rules"
)

// Input は、1つのログ。
type Input struct {
	Name string // 表示する名前。フォルダは付いていてもよい
	Data []byte
}

// Report は、表示用の結果。文字列はすべて伏せ字を済ませてある。
type Report struct {
	Sample     bool      `json:"sample"` // 見本の結果か(R8.4)
	Good       File      `json:"good"`
	Bad        File      `json:"bad"`
	Conclusion string    `json:"conclusion"` // worsened | not_worsened | undetermined
	Headline   string    `json:"headline"`
	Symptoms   []Symptom `json:"symptoms"`
	Ranked     bool      `json:"ranked"` // Findings に順位があるか(R3.4)
	Findings   []Finding `json:"findings"`
	Unknowns   []Unknown `json:"unknowns"`
	Notes      []string  `json:"notes"`
}

// File は、比べたログ。
type File struct {
	Name  string `json:"name"`
	Lines int    `json:"lines"`
}

// Evidence は、根拠の行(R6.1)。
type Evidence struct {
	Line int    `json:"line"`
	Text string `json:"text"`
}

// Symptom は、症状を並べたもの(R3.1)。
type Symptom struct {
	ID           string  `json:"id"`
	Label        string  `json:"label"`
	Verdict      string  `json:"verdict"` // worsened | not_worsened | incomparable
	VerdictLabel string  `json:"verdict_label"`
	Good         Measure `json:"good"`
	Bad          Measure `json:"bad"`
}

// Measure は、1つのログの症状の値。
type Measure struct {
	State    string     `json:"state"`   // measured | no_record | unknown
	Percent  *float64   `json:"percent"` // 値がなければ null
	Label    string     `json:"label"`
	Partial  bool       `json:"partial"` // 途中までの値か(R3.11)
	Where    string     `json:"where"`
	Evidence []Evidence `json:"evidence"`
}

// Finding は、違いと、関係している可能性。
type Finding struct {
	Rank            int        `json:"rank"` // 1から。順位を付けないときは0
	Kind            string     `json:"kind"`
	Title           string     `json:"title"`
	Subject         string     `json:"subject"`
	Before          string     `json:"before"`
	After           string     `json:"after"`
	Detail          string     `json:"detail"`
	Likelihood      string     `json:"likelihood"` // high | medium | low | unknown | 空
	LikelihoodLabel string     `json:"likelihood_label"`
	Score           int        `json:"score"`
	Symptom         string     `json:"symptom"`
	Reason          string     `json:"reason"`
	NextSteps       []string   `json:"next_steps"`
	Good            []Evidence `json:"good_evidence"`
	Bad             []Evidence `json:"bad_evidence"`
}

// Unknown は、読み取れず比べられなかった項目(R2.3)。
type Unknown struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
	Where string `json:"where"` // どちらのログで不明か
}

// Side は、良いログと悪いログのどちらか。
type Side string

const (
	Good Side = "良いログ"
	Bad  Side = "悪いログ"
)

// InputError は、どちらのログを読めなかったかを示す(R1.4)。
type InputError struct {
	Side Side
	Err  error
}

func (e *InputError) Error() string { return fmt.Sprintf("%s: %v", e.side(), e.Err) }
func (e *InputError) Unwrap() error { return e.Err }

func (e *InputError) side() string {
	if e.Side == Good {
		return "good log"
	}
	return "bad log"
}

// Message は、利用者に見せる文にする。ログの中身やパスは入れない(R7.3)。
func Message(err error) string {
	who := "ログ"
	if e, ok := errors.AsType[*InputError](err); ok {
		who = string(e.Side)
	}
	switch {
	case errors.Is(err, obslog.ErrTooLarge):
		return fmt.Sprintf("%sが大きすぎて読み込めません。上限は%dMBです。", who, obslog.MaxSize>>20)
	case errors.Is(err, obslog.ErrTooComplex):
		return who + "は、素材や操作の記録が多すぎて処理できません。別の日のログを選んでください。"
	case errors.Is(err, obslog.ErrNotOBSLog):
		return who + "は、OBSのログとして読めませんでした。OBSの「ヘルプ」→「ログファイル」にあるファイルを選んでください。"
	}
	return who + "を開けませんでした。ファイルの場所と、読む権限を確かめてください。"
}

const maxEvidence = 300 // 根拠の行を見せる長さの上限(文字)

// Messages は、読めなかったログごとの文を返す。両方読めなければ2つになる。
func Messages(err error) []string {
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		var out []string
		for _, e := range joined.Unwrap() {
			out = append(out, Message(e))
		}
		return out
	}
	return []string{Message(err)}
}

// Run は、2つのログを比べる。
func Run(good, bad Input) (*Report, error) {
	var logs [2]*obslog.Log
	var errs [2]error
	var wg sync.WaitGroup
	for i, in := range []Input{good, bad} {
		wg.Go(func() {
			l, err := obslog.Parse(in.Data)
			if err != nil {
				errs[i] = &InputError{[]Side{Good, Bad}[i], err}
			}
			logs[i] = l
		})
	}
	wg.Wait()
	if err := errors.Join(errs[:]...); err != nil {
		return nil, err
	}
	result := compare.Compare(logs[0], logs[1])
	v := view{redact.New(good.Data, bad.Data, []byte(good.Name), []byte(bad.Name))}
	r := v.report(result, rules.Rank(result))
	if v.r.TooManyNames {
		r.Notes = append(r.Notes, "ユーザー名らしい文字が多すぎるため、伏せきれていないものがあるかもしれません。人に見せる前に確かめてください。")
	}
	r.Good = File{v.r.String(baseName(good.Name)), logs[0].Lines}
	r.Bad = File{v.r.String(baseName(bad.Name)), logs[1].Lines}
	return r, nil
}

// baseName は、どのOSで動いていても、WindowsのパスからもUnixのパスからもファイル名を取り出す。
func baseName(p string) string { return p[strings.LastIndexAny(p, `/\`)+1:] }
