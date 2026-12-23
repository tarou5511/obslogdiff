// Command evaluate は、見本での正解率を測る(Q3)。
//
//	go run ./cmd/evaluate testdata/tuning
package main

import (
	"fmt"
	"os"

	"github.com/tarou5511/obslogdiff/internal/eval"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "使い方: evaluate 見本のフォルダ")
		os.Exit(2)
	}
	outcomes, err := eval.Run(os.DirFS(os.Args[1]))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(outcomes) == 0 {
		fmt.Fprintln(os.Stderr, "見本がありません。")
		os.Exit(1)
	}

	fmt.Println("| 見本 | 症状 | 症状の検出 | 正解の順位 | 違いの数 |\n|---|---|---|---|---|")
	n := float64(len(outcomes))
	var first, top3, detected int
	var chance float64
	for _, o := range outcomes {
		found, rank := "×", "なし"
		if o.Detected {
			found, detected = "○", detected+1
		}
		if o.Rank > 0 {
			rank = fmt.Sprint(o.Rank)
		}
		if o.Top(1) {
			first++
		}
		if o.Top(3) {
			top3++
		}
		chance += o.Chance(3)
		fmt.Printf("| %s | %s | %s | %s | %d |\n", o.Name, o.Symptom, found, rank, o.Total)
	}
	fmt.Printf("\n- 症状の検出: %d/%d(%.0f%%)\n", detected, len(outcomes), float64(detected)/n*100)
	fmt.Printf("- 正解が1位: %d/%d(%.0f%%)\n", first, len(outcomes), float64(first)/n*100)
	fmt.Printf("- 正解が上位3つ: %d/%d(%.0f%%)\n", top3, len(outcomes), float64(top3)/n*100)
	fmt.Printf("- 参考: 違いをでたらめに並べた場合、上位3つに入る割合の期待値は%.0f%%\n", chance/n*100)
}
