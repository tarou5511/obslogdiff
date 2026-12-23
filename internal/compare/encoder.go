package compare

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/tarou5511/obslogdiff/internal/obslog"
)

func (d *differ) encoders() {
	if !both(d, "encoder", d.good.Encoders, d.bad.Encoders) {
		return
	}
	good, bad := byRole(d.good.Encoders.V), byRole(d.bad.Encoders.V)
	roles := slices.Sorted(maps.Keys(good))
	for r := range bad {
		if _, ok := good[r]; !ok {
			roles = append(roles, r)
		}
	}
	slices.Sort(roles)
	for _, r := range roles {
		g, inGood := good[r]
		b, inBad := bad[r]
		switch {
		case !inGood:
			d.add(Difference{Kind: "encoder.added", Subject: r, After: b.Type, Bad: []obslog.Evidence{b.Evidence}})
		case !inBad:
			d.add(Difference{Kind: "encoder.removed", Subject: r, Before: g.Type, Good: []obslog.Evidence{g.Evidence}})
		default:
			d.encoder(r, g, b)
		}
	}
}

// byRole は、エンコーダーを役割ごとに1つ選ぶ。出力モードを変えると名前が変わるので、名前では比べない。
func byRole(list []obslog.Encoder) map[string]obslog.Encoder {
	out := map[string]obslog.Encoder{}
	for _, e := range list {
		role := e.Name
		if strings.Contains(role, "stream") {
			role = "配信"
		} else if strings.Contains(role, "record") {
			role = "録画"
		}
		if old, ok := out[role]; !ok || e.Evidence.Line > old.Evidence.Line {
			out[role] = e
		}
	}
	return out
}

func (d *differ) encoder(role string, g, b obslog.Encoder) {
	differ := func(kind, class, before, after string, ge, be obslog.Evidence) {
		d.add(Difference{Kind: kind, Class: class, Subject: role, Before: before, After: after,
			Good: []obslog.Evidence{ge}, Bad: []obslog.Evidence{be}})
	}
	bitrateChanged := false
	if gk, gn := positive(g, "bitrate", "target_bitrate"); gn > 0 {
		if bk, bn := positive(b, "bitrate", "target_bitrate"); bn > 0 && gn != bn {
			bitrateChanged = true
			differ("encoder.bitrate", trend(float64(gn), float64(bn), 10), strconv.Itoa(gn), strconv.Itoa(bn), g.Settings[gk].Evidence, b.Settings[bk].Evidence)
		}
	}
	if g.Type != b.Type {
		// 種類が違うと、画質やプリセットの名前と意味が違うので比べない。
		differ("encoder.type", "", g.Type, b.Type, g.Evidence, b.Evidence)
		return
	}

	gr, br := g.Settings["rate_control"], b.Settings["rate_control"]
	sameMode := strings.EqualFold(gr.Value, br.Value)
	if !sameMode && gr.Value != "" && br.Value != "" {
		differ("encoder.rate_control", "", gr.Value, br.Value, gr.Evidence, br.Evidence)
	}
	handled := map[string]bool{"rate_control": true, "bitrate": true, "target_bitrate": true, "width": true, "height": true, "fps_num": true, "fps_den": true}
	if bitrateChanged || !sameMode {
		handled["buffer size"], handled["max_bitrate"] = true, true // ビットレートか方式の違いにまとめる(R4.4)
	}
	qualities := []string{"crf", "cqp", "cq", "qp", "icq quality", "qpi", "qpp", "qpb"}
	for _, k := range qualities {
		handled[k] = true
	}
	for _, k := range qualities {
		gs, bs := g.Settings[k], b.Settings[k]
		gn, err1 := strconv.Atoi(gs.Value)
		bn, err2 := strconv.Atoi(bs.Value)
		if err1 != nil || err2 != nil || gn == bn || !sameMode || !usesQuality(gr.Value, k) {
			continue
		}
		class := Up // 小さいほど高画質で重い
		if bn > gn {
			class = Down
		}
		differ("encoder.quality", class, k+" "+gs.Value, k+" "+bs.Value, gs.Evidence, bs.Evidence)
		break // qpi、qpp、qpb は同じ画質の設定なので1つにまとめる
	}
	for _, k := range []string{"preset", "target_usage"} {
		handled[k] = true
		gs, bs := g.Settings[k], b.Settings[k]
		if gs.Value == "" || bs.Value == "" || strings.EqualFold(gs.Value, bs.Value) {
			continue
		}
		class := ""
		if gw, bw := weight(gs.Value), weight(bs.Value); gw > 0 && bw > 0 && sameScale(gs.Value, bs.Value) {
			class = Down
			if bw > gw {
				class = Up
			}
		}
		differ("encoder.preset", class, gs.Value, bs.Value, gs.Evidence, bs.Evidence)
	}
	d.encoderSize(role, g, b)

	for _, k := range slices.Sorted(maps.Keys(g.Settings)) {
		gs, bs := g.Settings[k], b.Settings[k]
		// 版によって出る項目が違うので、両方にあるものだけを比べる。
		before, after := plain(gs.Value), plain(bs.Value)
		if handled[k] || before == "" || after == "" || before == after {
			continue
		}
		d.add(Difference{Kind: "encoder.option", Subject: role + " " + k, Before: before, After: after,
			Good: []obslog.Evidence{gs.Evidence}, Bad: []obslog.Evidence{bs.Evidence}})
	}
}

// encoderSize は、映像の出力解像度と別に決めた大きさだけを比べる(R4.4)。
func (d *differ) encoderSize(role string, g, b obslog.Encoder) {
	size := func(e obslog.Encoder) obslog.Resolution {
		_, w := positive(e, "width")
		_, h := positive(e, "height")
		return obslog.Resolution{W: w, H: h}
	}
	gs, bs := size(g), size(b)
	follows := d.good.Video.Output.Known && gs == d.good.Video.Output.V && d.bad.Video.Output.Known && bs == d.bad.Video.Output.V
	if gs == bs || gs.W*gs.H == 0 || bs.W*bs.H == 0 || follows {
		return
	}
	rows := func(e obslog.Encoder) []obslog.Evidence {
		return []obslog.Evidence{e.Settings["width"].Evidence, e.Settings["height"].Evidence}
	}
	d.add(Difference{Kind: "encoder.resolution", Class: pixels(gs, bs), Subject: role, Before: showResolution(gs), After: showResolution(bs), Good: rows(g), Bad: rows(b)})
}

func positive(e obslog.Encoder, keys ...string) (key string, n int) {
	for _, k := range keys {
		if v, err := strconv.Atoi(e.Settings[k].Value); err == nil && v > 0 {
			return k, v
		}
	}
	return "", 0
}

// usesQuality は、その方式で画質の値を使うかを返す。使わない値も、0や初期値としてログに出る。
func usesQuality(mode, key string) bool {
	mode = strings.ToUpper(mode)
	constantQP := strings.Contains(mode, "QP")
	switch {
	case mode == "":
		return true
	case mode == "CBR", mode == "ABR":
		return false
	case key == "icq quality":
		return strings.Contains(mode, "ICQ")
	case key == "crf", key == "cq":
		return !constantQP
	}
	return constantQP // cqp、qp、qpi など
}

// plain は、「true (20 frames)」のような補足を除く。
func plain(s string) string {
	s, _, _ = strings.Cut(s, " (")
	return s
}

// scales は、エンコーダーごとのプリセット。軽い順に並べる。
var scales = [][]string{
	{"ultrafast", "superfast", "veryfast", "faster", "fast", "medium", "slow", "slower", "veryslow", "placebo"},
	{"p1", "p2", "p3", "p4", "p5", "p6", "p7"},
	{"speed", "balanced", "quality", "highquality"},
	{"tu7", "tu6", "tu5", "tu4", "tu3", "tu2", "tu1"},
}

func scaleOf(preset string) (scale, pos int) {
	preset = strings.ToLower(preset)
	for i, s := range scales {
		if j := slices.Index(s, preset); j >= 0 {
			return i, j + 1
		}
	}
	return -1, 0
}

func weight(preset string) int { _, n := scaleOf(preset); return n }

func sameScale(a, b string) bool {
	i, _ := scaleOf(a)
	j, _ := scaleOf(b)
	return i == j
}
