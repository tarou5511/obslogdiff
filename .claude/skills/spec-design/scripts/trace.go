// trace は、要件・設計・作業・テストの番号を照合し、漏れを表示する。
//
//	go run .claude/skills/spec-design/scripts/trace.go [-root .] [仕様のフォルダ...]
//
// 問題があれば終了コード1、読み込みに失敗したら2を返す。
package main

import (
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	reqDef   = regexp.MustCompile(`^(?:- (R\d+\.\d+)|\| (Q\d+) \|)(.*)`)
	idRef    = regexp.MustCompile(`\b(R\d+(?:\.\d+)?|Q\d+)\b`)
	taskRow  = regexp.MustCompile(`^\| \[([ xX])\] \|`)
	testFunc = regexp.MustCompile(`(?m)^func ((?:Test|Benchmark|Fuzz)((?:R\d+_\d+_?|Q\d+_?)+)\w*)\(`)
	testID   = regexp.MustCompile(`(R\d+)_(\d+)|(Q\d+)`)
	status   = regexp.MustCompile(`(?m)^- 状態: (.+)$`)
)

type report struct{ problems, notes []string }

func (r *report) problem(format string, a ...any) {
	r.problems = append(r.problems, fmt.Sprintf(format, a...))
}

func (r *report) note(format string, a ...any) {
	r.notes = append(r.notes, fmt.Sprintf(format, a...))
}

func main() {
	root := flag.String("root", ".", "リポジトリの場所")
	flag.Parse()

	specs := flag.Args()
	if len(specs) == 0 {
		found, err := filepath.Glob(filepath.Join(*root, "specs", "*", "requirements.md"))
		if err != nil {
			fail(err)
		}
		for _, f := range found {
			specs = append(specs, filepath.Dir(f))
		}
	}
	if len(specs) == 0 {
		fail(fmt.Errorf("%s に specs/*/requirements.md がありません", *root))
	}
	if len(specs) > 1 {
		// テスト名には仕様の区別がないので、まとめて照合すると誤った合格になる。
		fail(fmt.Errorf("仕様が複数あります。1つだけ指定してください: %s", strings.Join(specs, ", ")))
	}

	tests, err := findTests(*root)
	if err != nil {
		fail(err)
	}
	r, err := check(specs[0], tests)
	if err != nil {
		fail(err)
	}
	for _, n := range r.notes {
		fmt.Println("  " + n)
	}
	if len(r.problems) > 0 {
		fmt.Printf("\n問題: %d件\n", len(r.problems))
		for _, p := range r.problems {
			fmt.Println("- " + p)
		}
		os.Exit(1)
	}
	fmt.Println("\n番号の対応に問題はありません(内容の正しさは確認していません)")
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "trace:", err)
	os.Exit(2)
}

func check(dir string, tests map[string][]string) (*report, error) {
	var text [3]string
	for i, name := range []string{"requirements.md", "design.md", "tasks.md"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		text[i] = strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	reqs, design, tasks := text[0], text[1], text[2]
	r := &report{}

	fmt.Println(dir)
	for i, name := range []string{"要件", "設計", "作業"} {
		if m := status.FindStringSubmatch(text[i]); m != nil {
			r.note("%sの状態: %s", name, m[1])
		}
	}

	var ids []string
	known := map[string]bool{} // R3.3 と、その親の R3
	retired := map[string]bool{}
	for line := range strings.Lines(reqs) {
		m := reqDef.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		id := m[1] + m[2]
		if known[id] {
			r.problem("%s が要件に2回あります", id)
			continue
		}
		known[id] = true
		if parent, _, ok := strings.Cut(id, "."); ok {
			known[parent] = true
		}
		if strings.Contains(m[3], "(廃止)") {
			retired[id] = true
			continue
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("%s から要件の番号を読み取れません", dir)
	}

	inDesign := refs(design)
	inTasks := map[string]bool{}
	done := map[string]string{} // 要件 → 完了した作業
	open := map[string]bool{}   // 終わっていない作業が残る要件
	rows, doneRows := 0, 0
	for line := range strings.Lines(tasks) {
		m := taskRow.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		cols := strings.Split(line, "|")
		if len(cols) < 6 {
			r.problem("作業表の行の列が足りません: %s", strings.TrimSpace(line))
			continue
		}
		rows++
		isDone := m[1] != " "
		if isDone {
			doneRows++
		}
		for id := range refs(cols[4]) {
			inTasks[id] = true
			if isDone {
				done[id] = strings.TrimSpace(cols[2])
			} else {
				open[id] = true
			}
		}
	}
	if rows == 0 {
		return nil, fmt.Errorf("%s から作業表を読み取れません", dir)
	}

	for _, set := range []struct {
		name string
		ids  map[string]bool
	}{{"設計", inDesign}, {"作業", inTasks}} {
		for _, id := range sorted(set.ids) {
			if !known[id] {
				r.problem("%s: %s は要件にありません", set.name, id)
			} else if set.name == "作業" && retired[id] {
				r.problem("作業: %s は廃止した要件です", id)
			}
		}
	}

	tested := 0
	for _, id := range ids {
		parent, _, _ := strings.Cut(id, ".")
		if !inDesign[id] && !inDesign[parent] {
			r.problem("%s が設計にありません", id)
		}
		if !inTasks[id] {
			r.problem("%s が作業表にありません", id)
		}
		if len(tests[id]) > 0 {
			tested++
		} else if t := done[id]; t != "" && !open[id] {
			if strings.HasPrefix(id, "Q") {
				// 品質要件には、実機や手動で確かめるものがある。
				r.note("確認: %s は %s で完了ですが、テストがありません。別の方法で確かめましたか", id, t)
			} else {
				r.problem("%s は %s で完了ですが、テストがありません", id, t)
			}
		}
	}
	for _, id := range sorted(tests) {
		if !known[id] || retired[id] {
			r.problem("%s のテストがありますが、有効な要件にありません: %s", id, strings.Join(tests[id], ", "))
		}
	}

	r.note("要件: %d件 / テストあり: %d件 / 完了した作業: %d/%d", len(ids), tested, doneRows, rows)
	return r, nil
}

func refs(s string) map[string]bool {
	found := map[string]bool{}
	for _, id := range idRef.FindAllString(s, -1) {
		found[id] = true
	}
	return found
}

// findTests は、要件の番号ごとにテスト関数の名前を集める。
func findTests(root string) (map[string][]string, error) {
	tests := map[string][]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			hidden := strings.HasPrefix(d.Name(), ".") && path != root
			if hidden || d.Name() == "testdata" {
				return filepath.SkipDir // .claude/worktrees の複製も除く
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range testFunc.FindAllStringSubmatch(string(b), -1) {
			for _, n := range testID.FindAllStringSubmatch(m[2], -1) {
				id := n[3]
				if id == "" {
					id = n[1] + "." + n[2]
				}
				tests[id] = append(tests[id], m[1])
			}
		}
		return nil
	})
	return tests, err
}

func sorted[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
