// Package sample は、実際のログがなくても試せる見本を持つ(R8.4)。中身はすべて自作。
package sample

import (
	_ "embed" // 見本を実行ファイルに入れる

	"github.com/tarou5511/obslogdiff/internal/diagnose"
)

//go:embed good.txt
var good []byte

//go:embed bad.txt
var bad []byte

// Report は、見本を比べた結果を返す。
func Report() (*diagnose.Report, error) {
	r, err := diagnose.Run(diagnose.Input{Name: "見本_調子の良い日.txt", Data: good}, diagnose.Input{Name: "見本_調子の悪い日.txt", Data: bad})
	if err != nil {
		return nil, err
	}
	r.Sample = true
	return r, nil
}
