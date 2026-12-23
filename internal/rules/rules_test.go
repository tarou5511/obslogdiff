package rules

import (
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/tarou5511/obslogdiff/internal/compare"
)

func result(worsened []compare.Symptom, ds ...compare.Difference) compare.Result {
	r := compare.Result{Conclusion: compare.NoneWorsened, Differences: ds}
	for _, s := range []compare.Symptom{compare.RenderLag, compare.EncodeLag, compare.NetworkDrop} {
		v := compare.NotWorsened
		if slices.Contains(worsened, s) {
			v, r.Conclusion = compare.WorsenedVerdict, compare.SomeWorsened
		}
		r.Symptoms = append(r.Symptoms, compare.SymptomResult{Symptom: s, Verdict: v})
	}
	return r
}

func diff(kind, class, subject string) compare.Difference {
	return compare.Difference{Kind: kind, Class: class, Subject: subject}
}

func subjects(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Difference.Subject+":"+string(f.Likelihood))
	}
	return out
}

func TestR5_1_OrderBySymptom(t *testing.T) {
	ds := []compare.Difference{
		diff("encoder.bitrate", "up", "ビットレート"), diff("source.added", "browser", "ブラウザ"), diff("encoder.preset", "up", "プリセット"),
		diff("video.fps", "down", "fps下降"), diff("source.removed", "capture", "取り込みの削除"), diff("source.renamed", "browser", "改名"),
		diff("video.fps", "slight", "fpsわずか"), diff("source.added", "hidden", "非表示で追加"),
	}
	for _, tt := range []struct {
		symptom compare.Symptom
		first   string
	}{
		{compare.RenderLag, "ブラウザ:medium"}, {compare.EncodeLag, "プリセット:high"}, {compare.NetworkDrop, "ビットレート:high"},
	} {
		got := subjects(Rank(result([]compare.Symptom{tt.symptom}, ds...)))
		if len(got) != len(ds) || got[0] != tt.first {
			t.Errorf("%s: %v, 先頭は %s のはず", tt.symptom, got, tt.first)
		}
		for _, low := range []string{"fps下降:low", "取り込みの削除:low", "改名:low", "fpsわずか:low", "非表示で追加:low"} {
			if !slices.Contains(got, low) {
				t.Errorf("%s: 負荷が下がる変化やわずかな変化は「低」のはず: %s がない %v", tt.symptom, low, got)
			}
		}
	}
}

func TestR5_1_MemoryDirection(t *testing.T) {
	down := Rank(result([]compare.Symptom{compare.RenderLag}, diff("memory", "down", "")))[0]
	if down.Likelihood != Medium || !strings.Contains(down.Reason, "メモリが減ると") || len(down.NextSteps) == 0 {
		t.Errorf("メモリの減少は、負荷が下がる変化ではない: %+v", down)
	}
	if up := Rank(result([]compare.Symptom{compare.RenderLag}, diff("memory", "up", "")))[0]; up.Likelihood != Low {
		t.Errorf("メモリの増加: %+v", up)
	}
}

// 表のすべての行が、実際の順位付けで使われること。
func TestR5_1_EveryRuleReachable(t *testing.T) {
	for _, r := range table.Rules {
		for _, k := range r.Keys {
			kind, class, _ := strings.Cut(k, ":")
			for s, want := range map[compare.Symptom]int{compare.RenderLag: r.Render, compare.EncodeLag: r.Encode, compare.NetworkDrop: r.Network} {
				if f := Rank(result([]compare.Symptom{s}, diff(kind, class, "")))[0]; f.Score != want {
					t.Errorf("%s(%s): %d点, want %d点", k, s, f.Score, want)
				}
			}
		}
	}
}

func TestR5_1_LikelihoodBoundaries(t *testing.T) {
	for score, want := range map[int]Likelihood{100: High, 70: High, 69: Medium, 40: Medium, 39: Low, 0: Low} {
		if got := likelihood(score); got != want {
			t.Errorf("likelihood(%d) = %s, want %s", score, got, want)
		}
	}
}

func TestR5_1_HighestSymptomWins(t *testing.T) {
	f := Rank(result([]compare.Symptom{compare.RenderLag, compare.EncodeLag}, diff("encoder.type", "", "x")))[0]
	if f.Symptom != compare.EncodeLag || f.Likelihood != High {
		t.Errorf("最も高い点の症状を使っていない: %+v", f)
	}
}

func TestR5_2_SameInputSameOutput(t *testing.T) {
	var ds []compare.Difference
	for _, s := range strings.Split("abcdefghij", "") {
		ds = append(ds, diff("plugin.added", "", s))
	}
	in := result([]compare.Symptom{compare.RenderLag}, ds...)
	want := Rank(in)
	for range 100 {
		if got := Rank(in); !reflect.DeepEqual(got, want) {
			t.Fatal("同じ入力で結果が違う")
		}
	}
	rand.Shuffle(len(ds), func(i, j int) { ds[i], ds[j] = ds[j], ds[i] })
	if got := Rank(result([]compare.Symptom{compare.RenderLag}, ds...)); !reflect.DeepEqual(got, want) {
		t.Errorf("同点の順番が入力の並びに左右される: %v", subjects(got))
	}
}

func TestR5_3_R5_5_Reasons(t *testing.T) {
	var ds []compare.Difference
	for _, r := range table.Rules {
		for _, k := range r.Keys {
			kind, class, _ := strings.Cut(k, ":")
			ds = append(ds, diff(kind, class, k))
		}
	}
	ds = append(ds, diff("video.fps", "down", "a"), diff("video.format", "", "b"), diff("source.renamed", "other", "c"), diff("memory", "slight", "d"))
	for _, s := range []compare.Symptom{compare.RenderLag, compare.EncodeLag, compare.NetworkDrop} {
		for _, f := range Rank(result([]compare.Symptom{s}, ds...)) {
			if f.Reason == "" || strings.Count(f.Reason, "。") != 1 || !strings.HasSuffix(f.Reason, "。") {
				t.Errorf("%s: 理由が1文ではない: %q", f.Difference.Subject, f.Reason)
			}
			for _, text := range append([]string{f.Reason}, f.NextSteps...) {
				if strings.Contains(text, "原因") {
					t.Errorf("%s: 原因と断定している: %q", f.Difference.Subject, text)
				}
			}
		}
	}
}

func TestR5_4_UnknownRelationKept(t *testing.T) {
	got := subjects(Rank(result([]compare.Symptom{compare.NetworkDrop}, diff("video.format", "", "形式"), diff("source.added", "audio", "音"), diff("source.added", "browser", "絵"))))
	want := []string{"絵:low", "形式:unknown", "音:unknown"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v(関係不明は最後に残す)", got, want)
	}
}

func TestR3_4_NoRankingWithoutWorsening(t *testing.T) {
	in := result(nil, diff("video.fps", "up", "b"), diff("obs.version", "", "a"))
	for _, c := range []compare.Conclusion{compare.NoneWorsened, compare.Undetermined} {
		in.Conclusion = c
		if got := subjects(Rank(in)); !reflect.DeepEqual(got, []string{"b:", "a:"}) {
			t.Errorf("%s: 順位を付けずに元の順で出すはず: %v", c, got)
		}
	}
}

func TestR6_2_NextSteps(t *testing.T) {
	for _, r := range table.Rules {
		if len(r.Next) == 0 || r.Next[0] == "" {
			t.Errorf("%v: 次に試すことがない", r.Keys)
		}
	}
	fs := Rank(result([]compare.Symptom{compare.EncodeLag}, diff("encoder.type", "", "x"), diff("video.fps", "down", "y")))
	if len(fs[0].NextSteps) == 0 {
		t.Error("「高」に次に試すことがない")
	}
}
