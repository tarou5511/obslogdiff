package compare

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/tarou5511/obslogdiff/internal/obslog"
)

// differ は、違いと、比べられなかった項目を集める。
type differ struct {
	good, bad *obslog.Config
	diffs     []Difference
	unknowns  []UnknownItem
}

func (d *differ) add(x Difference) { d.diffs = append(d.diffs, x) }

// both は、両方の値が分かっているかを返す。分からなければ不明として記録する(R2.3)。
func both[T any](d *differ, kind string, g, b obslog.Value[T]) bool {
	if !g.Known || !b.Known {
		d.unknowns = append(d.unknowns, UnknownItem{kind, !g.Known, !b.Known})
		return false
	}
	return true
}

// value は、1つの値の違いを調べる。class は違うときだけ呼ばれる。
func value[T comparable](d *differ, kind string, g, b obslog.Value[T], show func(T) string, class func(g, b T) string) bool {
	if !both(d, kind, g, b) || g.V == b.V {
		return false
	}
	x := Difference{Kind: kind, Before: show(g.V), After: show(b.V), Good: g.Evidence, Bad: b.Evidence}
	if class != nil {
		x.Class = class(g.V, b.V)
	}
	d.add(x)
	return true
}

func text(s string) string { return s }

// trend は、値の増減を分類する。変化が min% に満たなければ「わずか」とする。
func trend(g, b float64, min float64) string {
	switch {
	case (b-g)*100 >= g*min:
		return Up
	case (g-b)*100 >= g*min:
		return Down
	}
	return Slight
}

func pixels(g, b obslog.Resolution) string {
	return trend(float64(g.W)*float64(g.H), float64(b.W)*float64(b.H), 5)
}

func showResolution(r obslog.Resolution) string { return fmt.Sprintf("%dx%d", r.W, r.H) }

func fps(r obslog.Ratio) float64 { return float64(r.Num) / float64(r.Den) }

func showFPS(r obslog.Ratio) string {
	return strings.TrimSuffix(strings.TrimRight(strconv.FormatFloat(fps(r), 'f', 2, 64), "0"), ".")
}

func differences(good, bad *obslog.Config) ([]Difference, []UnknownItem) {
	d := &differ{good: good, bad: bad}
	upgraded := value(d, "obs.version", good.OBSVersion, bad.OBSVersion, text, nil)
	value(d, "os.version", good.OS, bad.OS, text, nil)
	value(d, "cpu", good.CPU, bad.CPU, text, nil)
	value(d, "memory", good.MemoryMB, bad.MemoryMB, func(n int) string { return strconv.Itoa(n) + "MB" },
		func(g, b int) string { return trend(float64(g), float64(b), 10) })
	if !value(d, "gpu", good.GPU, bad.GPU, text, nil) {
		// GPUが変わればドライバーも必ず変わるので、GPUの違いにまとめる(R4.4)。
		value(d, "gpu.driver", good.GPUDriver, bad.GPUDriver, text, nil)
	}
	gv, bv := good.Video, bad.Video
	value(d, "video.base_resolution", gv.Base, bv.Base, showResolution, pixels)
	value(d, "video.output_resolution", gv.Output, bv.Output, showResolution, pixels)
	if gv.FPS.V.Num*bv.FPS.V.Den == bv.FPS.V.Num*gv.FPS.V.Den {
		bv.FPS.V = gv.FPS.V // 60/1 と 60000/1000 は同じ
	}
	value(d, "video.fps", gv.FPS, bv.FPS, showFPS, func(g, b obslog.Ratio) string { return trend(fps(g), fps(b), 5) })
	value(d, "video.format", gv.Format, bv.Format, text, nil)
	value(d, "video.downscale_filter", gv.Downscale, bv.Downscale, text, nil)
	value(d, "video.color", gv.Color, bv.Color, text, nil)
	value(d, "audio.sample_rate", good.Audio.SampleRate, bad.Audio.SampleRate, text, nil)
	value(d, "audio.speakers", good.Audio.Speakers, bad.Audio.Speakers, text, nil)
	d.plugins(upgraded)
	d.sources()
	d.encoders()

	slices.SortStableFunc(d.diffs, func(a, b Difference) int {
		return cmp.Or(cmp.Compare(KindOrder(a.Kind), KindOrder(b.Kind)), strings.Compare(a.Subject, b.Subject))
	})
	return d.diffs, d.unknowns
}

// kinds は、違いを並べる順(R5.2)。design.md の表と同じ順にする。
var kinds = []string{
	"obs.version", "os.version", "cpu", "gpu", "gpu.driver", "memory",
	"video.base_resolution", "video.output_resolution", "video.fps",
	"video.format", "video.downscale_filter", "video.color", "audio.sample_rate", "audio.speakers",
	"plugin.added", "plugin.removed",
	"source.added", "source.removed", "source.enabled", "source.disabled", "source.renamed",
	"filter.added", "filter.removed", "filter.enabled", "filter.disabled", "filter.renamed",
	"encoder.added", "encoder.removed", "encoder.type", "encoder.rate_control", "encoder.quality",
	"encoder.preset", "encoder.bitrate", "encoder.resolution", "encoder.option",
}

// KindOrder は、違いの種類を並べる順番を返す。
func KindOrder(kind string) int { return slices.Index(kinds, kind) }

// partial は、一覧の一部が省略されていることを記録する(R2.6)。
func (d *differ) partial(kind string, good, bad bool) {
	if good || bad {
		d.unknowns = append(d.unknowns, UnknownItem{kind + ".partial", good, bad})
	}
}

// bundled は、OBSに付属するプラグイン。拡張子は除く。
var bundled = map[string]bool{
	"aja": true, "aja-output-ui": true, "coreaudio-encoder": true, "decklink": true, "decklink-captions": true,
	"decklink-output-ui": true, "frontend-tools": true, "image-source": true, "linux-alsa": true, "linux-capture": true,
	"linux-jack": true, "linux-pipewire": true, "linux-pulseaudio": true, "linux-v4l2": true, "mac-avcapture": true,
	"mac-capture": true, "mac-syphon": true, "mac-videotoolbox": true, "mac-virtualcam": true, "nv-filters": true,
	"obs-browser": true, "obs-ffmpeg": true, "obs-filters": true, "obs-libfdk": true, "obs-nvenc": true, "obs-outputs": true,
	"obs-qsv11": true, "obs-text": true, "obs-transitions": true, "obs-vst": true, "obs-webrtc": true, "obs-websocket": true,
	"obs-x264": true, "oss-audio": true, "rtmp-services": true, "sndio": true, "text-freetype2": true, "vlc-video": true,
	"win-capture": true, "win-dshow": true, "win-wasapi": true,
}

func (d *differ) plugins(upgraded bool) {
	g, b := d.good.Plugins, d.bad.Plugins
	if !both(d, "plugin", g, b) {
		return
	}
	d.partial("plugin", g.Partial, b.Partial)
	name := func(p obslog.Plugin) string { return p.File }
	added, removed, _ := split(g.V, b.V, name)
	var merged []string
	emit := func(p obslog.Plugin, x Difference, sign string) {
		stem, _, _ := strings.Cut(p.File, ".")
		if upgraded && bundled[stem] {
			merged = append(merged, sign+p.File)
			return
		}
		x.Subject = p.File
		d.add(x)
	}
	if !g.Partial {
		for _, p := range added {
			emit(p, Difference{Kind: "plugin.added", After: "あり", Bad: []obslog.Evidence{p.Evidence}}, "+")
		}
	}
	if !b.Partial {
		for _, p := range removed {
			emit(p, Difference{Kind: "plugin.removed", Before: "あり", Good: []obslog.Evidence{p.Evidence}}, "-")
		}
	}
	if len(merged) > 0 {
		for i := range d.diffs {
			if d.diffs[i].Kind == "obs.version" {
				d.diffs[i].Detail = "付属プラグインの増減: " + strings.Join(merged, "、")
			}
		}
	}
}

// split は、良いログにないもの、悪いログにないもの、両方にあるものに分ける。順番は元の一覧に従う。
func split[T any](good, bad []T, key func(T) string) (added, removed []T, common [][2]T) {
	g := make(map[string]T, len(good))
	for _, x := range good {
		g[key(x)] = x
	}
	b := make(map[string]bool, len(bad))
	for _, x := range bad {
		b[key(x)] = true
		if old, ok := g[key(x)]; ok {
			common = append(common, [2]T{old, x})
		} else {
			added = append(added, x)
		}
	}
	for _, x := range good {
		if !b[key(x)] {
			removed = append(removed, x)
		}
	}
	return added, removed, common
}

// item は、素材とフィルターを同じ手順で比べるための形。
type item struct {
	group    string // 名前の変更とみなす範囲。素材は種類、フィルターは素材と種類
	name, id string
	subject  string
	class    string
	enabled  bool
	ev       obslog.Evidence
}

func (d *differ) sources() {
	g, b := d.good.Sources, d.bad.Sources
	if !both(d, "source", g, b) {
		both(d, "filter", d.good.Filters, d.bad.Filters)
		return
	}
	d.partial("source", g.Partial, b.Partial)
	visible := d.good.VisibilityKnown && d.bad.VisibilityKnown
	if !visible {
		d.unknowns = append(d.unknowns, UnknownItem{"source.visibility", !d.good.VisibilityKnown, !d.bad.VisibilityKnown})
	}
	sources := func(list []obslog.Source) []item {
		var out []item
		for _, s := range list {
			out = append(out, item{s.ID, s.Name, s.ID, s.Name, sourceClass(s.ID), s.Enabled, s.Evidence})
		}
		return out
	}
	renamed := d.items("source", sources(g.V), sources(b.V), g.Partial, b.Partial, visible)
	added, removed, _ := split(d.good.Scenes, d.bad.Scenes, func(s string) string { return s })
	if len(added) == 1 && len(removed) == 1 && !g.Partial && !b.Partial {
		renamed[removed[0]] = added[0] // シーンの名前だけが変わった。付いているフィルターを同じものとして比べる
	}

	filters := func(list []obslog.Filter, rename map[string]string) []item {
		var out []item
		for _, f := range list {
			parent := f.Parent
			if n, ok := rename[parent]; ok {
				parent = n
			}
			out = append(out, item{parent + "\x00" + f.ID, f.Name, f.ID, f.Name + "(" + parent + ")", filterClass(f.ID), f.Enabled, f.Evidence})
		}
		return out
	}
	d.items("filter", filters(d.good.Filters.V, renamed), filters(d.bad.Filters.V, nil), g.Partial, b.Partial, visible)
}

// items は、追加・削除・名前の変更・表示の切り替えを調べ、名前の変更(前→後)を返す。
func (d *differ) items(kind string, good, bad []item, goodPartial, badPartial, visible bool) map[string]string {
	added, removed, common := split(good, bad, func(x item) string { return x.group + "\x00" + x.name })
	renamed := map[string]string{}
	pair := map[string]*item{} // 名前の変更とみなす組。悪いログの側から引く
	if !goodPartial && !badPartial {
		count := map[string][2]int{}
		for _, x := range added {
			c := count[x.group]
			c[0]++
			count[x.group] = c
		}
		for i, x := range removed {
			c := count[x.group]
			c[1]++
			count[x.group] = c
			pair[x.group] = &removed[i]
		}
		for g, c := range count {
			if c != [2]int{1, 1} { // 1つずつのときだけ、同じものとみなせる(R4.3)
				delete(pair, g)
			}
		}
	} else {
		if goodPartial {
			added = nil
		}
		if badPartial {
			removed = nil
		}
	}
	for _, x := range added {
		if old := pair[x.group]; old != nil {
			renamed[old.name] = x.name
			d.add(Difference{Kind: kind + ".renamed", Class: x.class, Subject: x.subject, Before: old.name, After: x.name,
				Good: []obslog.Evidence{old.ev}, Bad: []obslog.Evidence{x.ev}})
			common = append(common, [2]item{*old, x}) // 表示の切り替えも調べる
			continue
		}
		diff := Difference{Kind: kind + ".added", Class: x.class, Subject: x.subject, After: x.id, Bad: []obslog.Evidence{x.ev}}
		if !x.enabled {
			diff.Class, diff.After = Hidden, x.id+"(非表示)"
		}
		d.add(diff)
	}
	for _, x := range removed {
		if pair[x.group] == nil {
			d.add(Difference{Kind: kind + ".removed", Class: x.class, Subject: x.subject, Before: x.id, Good: []obslog.Evidence{x.ev}})
		}
	}
	for _, c := range common {
		g, b := c[0], c[1]
		if !visible || g.enabled == b.enabled {
			continue
		}
		diff := Difference{Kind: kind + ".disabled", Class: b.class, Subject: b.subject, Before: "表示", After: "非表示",
			Good: []obslog.Evidence{g.ev}, Bad: []obslog.Evidence{b.ev}}
		if b.enabled {
			diff.Kind, diff.Before, diff.After = kind+".enabled", "非表示", "表示"
		}
		d.add(diff)
	}
	return renamed
}

func sourceClass(id string) string {
	switch id {
	case "game_capture", "window_capture", "monitor_capture", "display_capture", "screen_capture", "xshm_input", "xcomposite_input":
		return "capture"
	case "browser_source":
		return "browser"
	case "dshow_input", "v4l2_input", "av_capture_input", "macos-avcapture", "macos-avcapture-fast", "pipewire-camera-source", "decklink-input", "aja_source":
		return "camera"
	case "ffmpeg_source", "vlc_source", "slideshow":
		return "media"
	}
	if strings.HasPrefix(id, "pipewire-") && strings.HasSuffix(id, "-capture-source") {
		return "capture"
	}
	for _, s := range []string{"wasapi", "pulse", "coreaudio", "alsa", "jack", "sndio", "oss", "audio"} {
		if strings.Contains(id, s) {
			return "audio"
		}
	}
	return "other"
}

func filterClass(id string) string {
	switch id {
	case "noise_suppress_filter", "noise_gate_filter", "compressor_filter", "limiter_filter", "expander_filter",
		"upward_compressor_filter", "gain_filter", "invert_polarity_filter", "basic_eq_filter", "vst_filter", "nvidia_audiofx_filter":
		return "audio"
	}
	return "video"
}
