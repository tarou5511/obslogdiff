package compare

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/tarou5511/obslogdiff/internal/obslog"
)

func TestR3_3_R3_6_Worsened(t *testing.T) {
	for _, tt := range []struct {
		name      string
		good, bad obslog.Permille // 1.0% = 10
		want      bool
	}{
		{"差がちょうど1.0ポイントで2倍", 10, 20, true},
		{"差がちょうど1.0ポイントで2倍以上", 4, 14, true},
		{"差が0.9ポイント", 1, 10, false},
		{"ちょうど2倍で差は1.0ポイント以上", 20, 40, true},
		{"2倍にわずかに届かない", 20, 39, false},
		{"良いログが0", 0, 10, true},
		{"良いログが0で差が足りない", 0, 9, false},
		{"差がちょうど10.0ポイントで2倍未満", 300, 400, true},
		{"差が9.9ポイントで2倍未満", 300, 399, false},
		{"同じ", 500, 500, false},
		{"良くなった", 400, 10, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := Worsened(tt.good, tt.bad); got != tt.want {
				t.Errorf("Worsened(%d, %d) = %v, want %v", tt.good, tt.bad, got, tt.want)
			}
		})
	}
}

func parse(t *testing.T, lines ...string) *obslog.Log {
	t.Helper()
	var b strings.Builder
	for l := range strings.SplitSeq(strings.Join(append([]string{"OBS 33.0.3 (64-bit, windows)"}, lines...), "\n"), "\n") {
		b.WriteString("20:00:00.000: " + l + "\n")
	}
	b.WriteString("20:00:00.000: Freeing OBS context data\n") // 終わりの行で途切れた形にしない
	l, err := obslog.Parse([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func scenes(lines ...string) string {
	return "Loaded scenes:\n- scene 'S':\n" + strings.Join(append(lines, "--------"), "\n")
}

func src(name, id string) string { return fmt.Sprintf("    - source: '%s' (%s)", name, id) }
func flt(name, id string) string { return fmt.Sprintf("        - filter: '%s' (%s)", name, id) }

func enc(typ, name string, settings ...string) string {
	return fmt.Sprintf("[%s: '%s'] settings:\n\t%s", typ, name, strings.Join(settings, "\n\t"))
}

func video(base, out, fps string) string {
	return "video settings reset:\n\tbase resolution: " + base + "\n\toutput resolution: " + out + "\n\tfps: " + fps
}

// brief は、違いを「種類:分類|対象|前>後」の形にする。
func brief(ds []Difference) []string {
	out := []string{}
	for _, d := range ds {
		k := d.Kind
		if d.Class != "" {
			k += ":" + d.Class
		}
		out = append(out, fmt.Sprintf("%s|%s|%s>%s", k, d.Subject, d.Before, d.After))
	}
	return out
}

func TestR4_1_Differences(t *testing.T) {
	const st = "simple_video_stream"
	for _, tt := range []struct {
		name      string
		good, bad []string
		want      []string
	}{
		{"映像の上昇", []string{video("1920x1080", "1280x720", "30/1")}, []string{video("2560x1440", "1920x1080", "60/1")},
			[]string{"video.base_resolution:up||1920x1080>2560x1440", "video.output_resolution:up||1280x720>1920x1080", "video.fps:up||30>60"}},
		{"fpsの下降と小数", []string{video("1x1", "1x1", "60/1")}, []string{video("1x1", "1x1", "60000/1001")}, []string{"video.fps:slight||60>59.94"}},
		{"fpsの下降", []string{video("1x1", "1x1", "60/1")}, []string{video("1x1", "1x1", "30/1")}, []string{"video.fps:down||60>30"}},
		{"画素数がちょうど5%増", []string{video("100x100", "1x1", "60/1")}, []string{video("105x100", "1x1", "60/1")}, []string{"video.base_resolution:up||100x100>105x100"}},
		{"画素数が5%未満の増", []string{video("100x100", "1x1", "60/1")}, []string{video("104x100", "1x1", "60/1")}, []string{"video.base_resolution:slight||100x100>104x100"}},
		{"メモリがわずかに減少", []string{"Physical Memory: 16304MB Total"}, []string{"Physical Memory: 16300MB Total"}, []string{"memory:slight||16304MB>16300MB"}},
		{"画素数が同じ", []string{video("1920x1080", "1x1", "60/1")}, []string{video("1080x1920", "1x1", "60/1")}, []string{"video.base_resolution:slight||1920x1080>1080x1920"}},
		{"メモリ", []string{"Physical Memory: 32000MB Total, 1MB Free"}, []string{"Physical Memory: 16000MB Total, 2MB Free"}, []string{"memory:down||32000MB>16000MB"}},
		{"プラグイン", []string{"  Loaded Modules:\n    a.dll\n    b.dll", "-"}, []string{"  Loaded Modules:\n    b.dll\n    c.dll", "-"},
			[]string{"plugin.added|c.dll|>あり", "plugin.removed|a.dll|あり>"}},
		{"素材の追加と削除", []string{scenes(src("古い", "image_source"))}, []string{scenes(src("画面", "monitor_capture"), src("絵", "browser_source"))},
			[]string{"source.added:capture|画面|>monitor_capture", "source.added:browser|絵|>browser_source", "source.removed:other|古い|image_source>"}},
		{"素材の表示", []string{scenes(src("カメラ", "dshow_input") + " (disabled)")}, []string{scenes(src("カメラ", "dshow_input"))},
			[]string{"source.enabled:camera|カメラ|非表示>表示"}},
		{"非表示のままの追加", []string{scenes()}, []string{scenes(src("カメラ", "dshow_input") + " (disabled)")},
			[]string{"source.added:hidden|カメラ|>dshow_input(非表示)"}},
		{"フィルター", []string{scenes(src("a", "x"), flt("音", "noise_gate_filter"))}, []string{scenes(src("a", "x"), flt("色", "clut_filter"))},
			[]string{"filter.added:video|色(a)|>clut_filter", "filter.removed:audio|音(a)|noise_gate_filter>"}},
		{"同じ名前で種類が違う", []string{scenes(src("a", "image_source"))}, []string{scenes(src("a", "browser_source"))},
			[]string{"source.added:browser|a|>browser_source", "source.removed:other|a|image_source>"}},
		{"エンコーダーの種類", []string{enc("obs-nvenc", st, "rate_control: CBR", "bitrate: 6000", "preset: p5")}, []string{enc("x264 encoder", st, "rate_control: CBR", "bitrate: 8000", "preset: fast")},
			[]string{"encoder.type|配信|obs-nvenc>x264 encoder", "encoder.bitrate:up|配信|6000>8000"}},
		{"画質は小さいほど重い", []string{enc("obs-nvenc", st, "rate_control: CQP", "cqp: 23")}, []string{enc("obs-nvenc", st, "rate_control: CQP", "cqp: 16")},
			[]string{"encoder.quality:up|配信|cqp 23>cqp 16"}},
		{"x264のプリセット", []string{enc("x264 encoder", st, "preset: veryfast")}, []string{enc("x264 encoder", st, "preset: medium")}, []string{"encoder.preset:up|配信|veryfast>medium"}},
		{"NVENCのプリセット", []string{enc("obs-nvenc", st, "preset: p6")}, []string{enc("obs-nvenc", st, "preset: p2")}, []string{"encoder.preset:down|配信|p6>p2"}},
		{"Intelのプリセット", []string{enc("qsv encoder", st, "target_usage: TU7")}, []string{enc("qsv encoder", st, "target_usage: TU1")}, []string{"encoder.preset:up|配信|TU7>TU1"}},
		{"知らないプリセット", []string{enc("obs-nvenc", st, "preset: p6")}, []string{enc("obs-nvenc", st, "preset: 謎")}, []string{"encoder.preset|配信|p6>謎"}},
		{"Intelのビットレート", []string{enc("qsv encoder", st, "target_bitrate: 9000")}, []string{enc("qsv encoder", st, "target_bitrate: 6000")}, []string{"encoder.bitrate:down|配信|9000>6000"}},
		{"値だけを示す項目", []string{"Windows Version: 1\n" + video("1x1", "1x1", "60/1") + "\n\tdownscale filter: Bicubic\n\tformat: NV12\n\tYUV mode: Rec. 709/Partial\naudio settings reset:\n\tsamples per sec: 48000\n\tspeakers: 2"},
			[]string{"Windows Version: 2\n" + video("1x1", "1x1", "60/1") + "\n\tdownscale filter: Lanczos\n\tformat: P010\n\tYUV mode: Rec. 2100/Full\naudio settings reset:\n\tsamples per sec: 44100\n\tspeakers: 6"},
			[]string{"os.version||Windows 1>Windows 2", "video.format||NV12>P010", "video.downscale_filter||Bicubic>Lanczos", "video.color||Rec. 709/Partial>Rec. 2100/Full", "audio.sample_rate||48000>44100", "audio.speakers||2>6"}},
		{"非表示にした", []string{scenes(src("a", "browser_source"))}, []string{scenes(src("a", "browser_source") + " (disabled)")}, []string{"source.disabled:browser|a|表示>非表示"}},
		{"録画をやめた", []string{enc("obs-nvenc", st), enc("obs-nvenc", "simple_video_recording")}, []string{enc("obs-nvenc", st)}, []string{"encoder.removed|録画|obs-nvenc>"}},
		{"AMDのプリセット", []string{enc("a", st, "preset: speed")}, []string{enc("a", st, "preset: highQuality")}, []string{"encoder.preset:up|配信|speed>highQuality"}},
		{"別の体系のプリセット", []string{enc("a", st, "preset: p7")}, []string{enc("a", st, "preset: fast")}, []string{"encoder.preset|配信|p7>fast"}},
		{"ICQの画質", []string{enc("a", st, "rate_control: ICQ", "ICQ Quality: 23")}, []string{enc("a", st, "rate_control: ICQ", "ICQ Quality: 18")}, []string{"encoder.quality:up|配信|icq quality 23>icq quality 18"}},
		{"方式が分からないときの画質", []string{enc("a", st, "qp: 23")}, []string{enc("a", st, "qp: 18")}, []string{"encoder.quality:up|配信|qp 23>qp 18"}},
		{"ABRでは画質を使わない", []string{enc("a", st, "rate_control: ABR", "crf: 0")}, []string{enc("a", st, "rate_control: ABR", "crf: 23")}, []string{}},
		{"方式の大文字と小文字", []string{enc("a", st, "rate_control: cbr")}, []string{enc("a", st, "rate_control: CBR")}, []string{}},
		{"ビットレートがちょうど10%増", []string{enc("a", st, "bitrate: 6000")}, []string{enc("a", st, "bitrate: 6600")}, []string{"encoder.bitrate:up|配信|6000>6600"}},
		{"ビットレートがちょうど10%減", []string{enc("a", st, "bitrate: 6000")}, []string{enc("a", st, "bitrate: 5400")}, []string{"encoder.bitrate:down|配信|6000>5400"}},
		{"メモリがちょうど10%減", []string{"Physical Memory: 16000MB Total"}, []string{"Physical Memory: 14400MB Total"}, []string{"memory:down||16000MB>14400MB"}},
		{"メモリが10%未満の減", []string{"Physical Memory: 16000MB Total"}, []string{"Physical Memory: 14401MB Total"}, []string{"memory:slight||16000MB>14401MB"}},
		{"fpsがちょうど5%増", []string{video("1x1", "1x1", "60/1")}, []string{video("1x1", "1x1", "63/1")}, []string{"video.fps:up||60>63"}},
		{"同じ役割なら後のもの", []string{enc("a", "advanced_video_stream", "bitrate: 1000"), enc("a", st, "bitrate: 6000")}, []string{enc("a", st, "bitrate: 6000")}, []string{}},
		{"別の素材のフィルターは改名ではない", []string{scenes(src("a", "i"), src("b", "i"), flt("旧", "clut_filter"))}, []string{scenes(src("a", "i"), flt("新", "clut_filter"), src("b", "i"))},
			[]string{"filter.added:video|新(a)|>clut_filter", "filter.removed:video|旧(b)|clut_filter>"}},
		{"方式で使わない画質", []string{enc("obs-nvenc", st, "rate_control: VBR", "cqp: 20", "cq: 30")}, []string{enc("obs-nvenc", st, "rate_control: VBR", "cqp: 10", "cq: 25")}, []string{"encoder.quality:up|配信|cq 30>cq 25"}},
		{"エンコーダーの解像度のわずかな変化", []string{enc("x", st, "width: 100", "height: 100")}, []string{enc("x", st, "width: 102", "height: 100")}, []string{"encoder.resolution:slight|配信|100x100>102x100"}},
		{"方式が違えば画質は比べない", []string{enc("x264 encoder", st, "rate_control: CRF", "bitrate: 0", "buffer size: 0", "crf: 23")}, []string{enc("x264 encoder", st, "rate_control: CBR", "bitrate: 6000", "buffer size: 6000", "crf: 0")},
			[]string{"encoder.rate_control|配信|CRF>CBR"}},
		{"ビットレートに連動する項目", []string{enc("obs-nvenc", st, "rate_control: VBR", "bitrate: 6000", "max_bitrate: 9000", "buffer size: 6000")}, []string{enc("obs-nvenc", st, "rate_control: VBR", "bitrate: 8000", "max_bitrate: 12000", "buffer size: 8000")},
			[]string{"encoder.bitrate:up|配信|6000>8000"}},
		{"ビットレートがわずかに増加", []string{enc("obs-nvenc", st, "bitrate: 6000")}, []string{enc("obs-nvenc", st, "bitrate: 6500")}, []string{"encoder.bitrate:slight|配信|6000>6500"}},
		{"方式の変更", []string{enc("x264 encoder", st, "rate_control: CBR", "bitrate: 6000", "crf: 0")}, []string{enc("x264 encoder", st, "rate_control: CRF", "bitrate: 0", "crf: 18")},
			[]string{"encoder.rate_control|配信|CBR>CRF"}},
		{"CBRのcrfは無視", []string{enc("x264 encoder", st, "rate_control: CBR", "crf: 0")}, []string{enc("x264 encoder", st, "rate_control: CBR", "crf: 23")}, []string{}},
		{"その他の設定", []string{enc("obs-nvenc", st, "lookahead: false", "psycho_aq: true", "fps_num: 30")}, []string{enc("obs-nvenc", st, "lookahead: true (20 frames)", "aq: true", "fps_num: 60")},
			[]string{"encoder.option|配信 lookahead|false>true"}},
		{"録画の同時使用", []string{enc("obs-nvenc", st, "cqp: 20")}, []string{enc("obs-nvenc", st, "cqp: 20"), enc("obs-nvenc", "simple_video_recording", "cqp: 20")},
			[]string{"encoder.added|録画|>obs-nvenc"}},
		{"出力モードの変更", []string{enc("obs-nvenc", "simple_video_stream", "bitrate: 6000")}, []string{enc("obs-nvenc", "advanced_video_stream", "bitrate: 6000")}, []string{}},
		{"エンコーダーだけの拡大縮小", []string{video("1920x1080", "1920x1080", "60/1"), enc("obs-nvenc", st, "width: 1280", "height: 720")}, []string{video("1920x1080", "1920x1080", "60/1"), enc("obs-nvenc", st, "width: 1920", "height: 1080")},
			[]string{"encoder.resolution:up|配信|1280x720>1920x1080"}},
		{"出力解像度に連動", []string{video("1920x1080", "1280x720", "60/1"), enc("obs-nvenc", st, "width: 1280", "height: 720")}, []string{video("1920x1080", "1920x1080", "60/1"), enc("obs-nvenc", st, "width: 1920", "height: 1080")},
			[]string{"video.output_resolution:up||1280x720>1920x1080"}},
		{"GPU", []string{"Available Video Adapters:\n\tAdapter 0: A\n\t  Driver Version: 1", "Loading up D3D11 on adapter A (0)"}, []string{"Available Video Adapters:\n\tAdapter 0: B\n\t  Driver Version: 2", "Loading up D3D11 on adapter B (0)"},
			[]string{"gpu||A>B"}},
		{"ドライバー", []string{"Available Video Adapters:\n\tAdapter 0: A\n\t  Driver Version: 1", "Loading up D3D11 on adapter A (0)"}, []string{"Available Video Adapters:\n\tAdapter 0: A\n\t  Driver Version: 2", "Loading up D3D11 on adapter A (0)"},
			[]string{"gpu.driver||1>2"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := Compare(parse(t, tt.good...), parse(t, tt.bad...))
			if got := brief(r.Differences); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(tt.want, "\n  "))
			}
		})
	}
}

func TestR4_2_OrderAndVolatileValues(t *testing.T) {
	good := parse(t, "Physical Memory: 16000MB Total, 9000MB Free", "  Loaded Modules:\n    a.dll\n    b.dll", "-",
		scenes(src("x", "image_source"), src("y", "browser_source")))
	bad := parse(t, "知らない行", "  Loaded Modules:\n    b.dll\n    a.dll", "-", "Physical Memory: 16000MB Total, 100MB Free",
		scenes(src("y", "browser_source"), src("x", "image_source")))
	if got := brief(Compare(good, bad).Differences); len(got) != 0 {
		t.Errorf("並び順や空きメモリを違いとして扱った: %v", got)
	}
}

func TestR4_4_BundledPlugins(t *testing.T) {
	log := func(v string, plugins ...string) *obslog.Log {
		return parse(t, "OBS "+v+" (64-bit, windows)", "  Loaded Modules:\n    "+strings.Join(plugins, "\n    "), "-")
	}
	r := Compare(log("30.0.0", "obs-x264.dll"), log("33.0.3", "obs-x264.dll", "obs-nvenc.dll", "nv-filters.so", "外部.dll"))
	want := []string{"obs.version||30.0.0 (64-bit, windows)>33.0.3 (64-bit, windows)", "plugin.added|外部.dll|>あり"}
	if got := brief(r.Differences); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	for _, name := range []string{"obs-nvenc.dll", "nv-filters.so"} {
		if !strings.Contains(r.Differences[0].Detail, name) {
			t.Errorf("まとめた %s が説明にない: %q", name, r.Differences[0].Detail)
		}
	}
	r = Compare(log("33.0.3", "obs-x264.dll"), log("33.0.3", "obs-x264.dll", "obs-nvenc.dll"))
	if got := brief(r.Differences); !reflect.DeepEqual(got, []string{"plugin.added|obs-nvenc.dll|>あり"}) {
		t.Errorf("版が同じなら、付属プラグインも違いとして示す: %q", got)
	}
}

func TestR2_6_NoGuessFromTruncatedList(t *testing.T) {
	const omitted = "\nLast log entry repeated for 4 more lines"
	full := parse(t, "  Loaded Modules:\n    a.dll\n    b.dll", "-", scenes(src("画像", "image_source"), src("絵", "browser_source")))
	cut := parse(t, "  Loaded Modules:\n    a.dll\n    c.dll"+omitted, "-", scenes(src("画面", "game_capture")+omitted))
	want := []string{"plugin.added|c.dll|>あり", "source.added:capture|画面|>game_capture"}
	r := Compare(full, cut)
	if got := brief(r.Differences); !reflect.DeepEqual(got, want) {
		t.Errorf("悪いログが省略: got %q, want %q", got, want)
	}
	if !slices.Contains(r.Unknowns, UnknownItem{"source.partial", false, true}) || !slices.Contains(r.Unknowns, UnknownItem{"plugin.partial", false, true}) {
		t.Errorf("一部不明と示していない: %+v", r.Unknowns)
	}
	want = []string{"plugin.removed|c.dll|あり>", "source.removed:capture|画面|game_capture>"}
	if got := brief(Compare(cut, full).Differences); !reflect.DeepEqual(got, want) {
		t.Errorf("良いログが省略: got %q, want %q", got, want)
	}
}

func TestR6_1_EvidenceSides(t *testing.T) {
	const st = "simple_video_stream"
	for _, tt := range []struct {
		kind      string
		good, bad string
		lines     [2]int // 良いログ、悪いログの根拠の行。0はなし
	}{
		{"video.fps", video("1x1", "1x1", "30/1"), video("1x1", "1x1", "60/1"), [2]int{5, 6}},
		{"source.renamed", scenes(src("旧", "x")), scenes(src("新", "x")), [2]int{4, 5}},
		{"source.disabled", scenes(src("a", "x")), scenes(src("a", "x") + " (disabled)"), [2]int{4, 5}},
		{"source.added", scenes(), scenes(src("a", "x")), [2]int{0, 5}},
		{"source.removed", scenes(src("a", "x")), scenes(), [2]int{4, 0}},
		{"encoder.type", enc("a", st, "k: 1"), enc("b", st, "k: 1"), [2]int{2, 3}},
		{"encoder.preset", enc("a", st, "preset: p1"), enc("a", st, "preset: p5"), [2]int{3, 4}},
		{"encoder.added", enc("a", st, "k: 1"), enc("a", st, "k: 1") + "\n" + enc("a", "simple_video_recording", "k: 1"), [2]int{0, 5}},
	} {
		ds := Compare(parse(t, tt.good), parse(t, "知らない行", tt.bad)).Differences
		if len(ds) != 1 || ds[0].Kind != tt.kind {
			t.Errorf("%s: %q", tt.kind, brief(ds))
			continue
		}
		var got [2]int
		for i, evs := range [][]obslog.Evidence{ds[0].Good, ds[0].Bad} {
			if len(evs) > 0 {
				got[i] = evs[0].Line
			}
		}
		if got != tt.lines {
			t.Errorf("%s: 根拠の行 = %v, want %v", tt.kind, got, tt.lines)
		}
	}
}

func TestR2_6_TruncatedFilters(t *testing.T) {
	cut := parse(t, scenes(src("a", "x"), flt("f1", "clut_filter"), "Last log entry repeated for 4 more lines"))
	full := parse(t, scenes(src("a", "x"), flt("f1", "clut_filter"), flt("f2", "crop_filter")))
	if a, b := brief(Compare(cut, full).Differences), brief(Compare(full, cut).Differences); len(a)+len(b) != 0 {
		t.Errorf("省略されたフィルターを追加や削除とした: %q %q", a, b)
	}
}

func TestR4_1_Classes(t *testing.T) {
	// 設計4章「素材の分類」の写し。
	for class, ids := range map[string]string{
		"capture": "game_capture window_capture monitor_capture display_capture screen_capture xshm_input xcomposite_input pipewire-desktop-capture-source pipewire-window-capture-source",
		"browser": "browser_source",
		"camera":  "dshow_input v4l2_input av_capture_input macos-avcapture macos-avcapture-fast pipewire-camera-source decklink-input aja_source",
		"media":   "ffmpeg_source vlc_source slideshow",
		"audio":   "wasapi_input_capture pulse_input_capture coreaudio_input_capture alsa_input_capture jack_output_capture sndio_output_capture oss_input_capture pipewire-audio-input-capture",
		"other":   "image_source text_gdiplus color_source",
	} {
		for id := range strings.FieldsSeq(ids) {
			if got := sourceClass(id); got != class {
				t.Errorf("%s = %s, want %s", id, got, class)
			}
		}
	}
	for class, ids := range map[string]string{
		"audio": "noise_suppress_filter noise_gate_filter compressor_filter limiter_filter expander_filter upward_compressor_filter gain_filter invert_polarity_filter basic_eq_filter vst_filter nvidia_audiofx_filter",
		"video": "clut_filter crop_filter nv_blur_filter",
	} {
		for id := range strings.FieldsSeq(ids) {
			if got := filterClass(id); got != class {
				t.Errorf("%s = %s, want %s", id, got, class)
			}
		}
	}
}

func TestR2_7_VisibilityAcrossVersions(t *testing.T) {
	old := "OBS 30.0.0 (64-bit, windows)"
	shown, hidden := scenes(src("画面", "game_capture")), scenes(src("画面", "game_capture")+" (disabled)")
	up := Compare(parse(t, old, shown), parse(t, hidden)) // OBSを更新した後に調子が悪くなった形
	if got := brief(up.Differences); len(got) != 1 || !slices.Contains(up.Unknowns, UnknownItem{"source.visibility", true, false}) {
		t.Errorf("古い版から新しい版: %q %+v", got, up.Unknowns)
	}
	r := Compare(parse(t, hidden), parse(t, old, shown))
	for _, d := range r.Differences {
		if d.Kind != "obs.version" {
			t.Errorf("表示が分からない版で、切り替わったと判断した: %+v", d)
		}
	}
	if !slices.Contains(r.Unknowns, UnknownItem{"source.visibility", false, true}) {
		t.Errorf("表示・非表示を不明と示していない: %+v", r.Unknowns)
	}
}

func TestR4_3_Renamed(t *testing.T) {
	for _, tt := range []struct {
		name      string
		good, bad string
		want      []string
	}{
		{"素材の改名", scenes(src("旧", "browser_source"), flt("f", "clut_filter")), scenes(src("新", "browser_source"), flt("f", "clut_filter")),
			[]string{"source.renamed:browser|新|旧>新"}},
		{"フィルターの改名", scenes(src("a", "x"), flt("旧", "clut_filter")), scenes(src("a", "x"), flt("新", "clut_filter")),
			[]string{"filter.renamed:video|新(a)|旧>新"}},
		{"2つずつの入れ替えは追加と削除", scenes(src("旧1", "x"), src("旧2", "x")), scenes(src("新1", "x"), src("新2", "x")),
			[]string{"source.added:other|新1|>x", "source.added:other|新2|>x", "source.removed:other|旧1|x>", "source.removed:other|旧2|x>"}},
		{"数が増えたら追加として見せる", scenes(src("旧", "browser_source")), scenes(src("新1", "browser_source"), src("新2", "browser_source")),
			[]string{"source.added:browser|新1|>browser_source", "source.added:browser|新2|>browser_source", "source.removed:browser|旧|browser_source>"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := brief(Compare(parse(t, tt.good), parse(t, tt.bad)).Differences); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestR4_3_R4_4_RenamedScene(t *testing.T) {
	log := func(scene string, more ...string) *obslog.Log {
		return parse(t, "Loaded scenes:\n- scene '"+scene+"':\n    - filter: '色' (clut_filter)\n"+src("画面", "game_capture")+"\n--------\n"+strings.Join(more, "\n"))
	}
	for name, bad := range map[string]*obslog.Log{"別の名前": log("Main"), "起動中に変更": log("メイン", "Source 'メイン' renamed to 'Main'")} {
		if got := brief(Compare(log("メイン"), bad).Differences); len(got) != 0 {
			t.Errorf("%s: シーンの名前だけの変更で違いが出た: %q", name, got)
		}
	}
}

func TestR4_1_R4_3_RenamedAndShown(t *testing.T) {
	good, bad := parse(t, scenes(src("旧", "game_capture")+" (disabled)")), parse(t, scenes(src("新", "game_capture")))
	want := []string{"source.enabled:capture|新|非表示>表示", "source.renamed:capture|新|旧>新"}
	if got := brief(Compare(good, bad).Differences); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestR4_2_SameFPS(t *testing.T) {
	if got := brief(Compare(parse(t, video("1x1", "1x1", "60/1")), parse(t, video("1x1", "1x1", "60000/1000"))).Differences); len(got) != 0 {
		t.Errorf("同じfpsが違いになった: %q", got)
	}
}

func TestR6_1_EncoderHeightEvidence(t *testing.T) {
	const name = "simple_video_stream"
	r := Compare(parse(t, enc("x", name, "width: 100", "height: 100")), parse(t, enc("x", name, "width: 100", "height: 200")))
	if len(r.Differences) != 1 || len(r.Differences[0].Bad) != 2 || !strings.Contains(r.Differences[0].Bad[1].Text, "height: 200") {
		t.Errorf("高さの行が根拠にない: %+v", r.Differences)
	}
}

func TestR2_3_UnknownIsNotUnchanged(t *testing.T) {
	full := parse(t, "CPU Name: A", video("1920x1080", "1280x720", "60/1"), scenes(src("a", "browser_source")), enc("obs-nvenc", "simple_video_stream", "cqp: 1"))
	none := parse(t)
	r := Compare(full, none)
	if len(r.Differences) != 0 {
		t.Errorf("片方が不明なのに違いとした: %v", brief(r.Differences))
	}
	got := map[string]UnknownItem{}
	for _, u := range r.Unknowns {
		got[u.Kind] = u
	}
	for _, k := range []string{"cpu", "video.fps", "source", "encoder"} {
		if u, ok := got[k]; !ok || u.InGood || !u.InBad {
			t.Errorf("%s: 悪いログだけ不明と示していない: %+v", k, u)
		}
	}
	if u := got["gpu"]; !u.InGood || !u.InBad {
		t.Errorf("gpu: 両方で不明: %+v", u)
	}
	if _, ok := got["obs.version"]; ok {
		t.Error("読めた項目を不明とした")
	}
}

func TestR3_1_R3_9_R3_10_R3_11_Verdicts(t *testing.T) {
	stream := func(extra ...string) *obslog.Log {
		return parse(t, append([]string{"Output 'simple_stream': stopping", "Output 'simple_stream': Total frames output: 9"}, extra...)...)
	}
	lag := "Output 'simple_stream': Number of lagged frames due to rendering lag/stalls: 5 (5.0%)"
	for _, tt := range []struct {
		name      string
		good, bad *obslog.Log
		want      []Verdict // 描画、エンコード、回線
		all       Conclusion
	}{
		{"描画だけ悪化", stream(), stream(lag), []Verdict{WorsenedVerdict, NotWorsened, NotWorsened}, SomeWorsened},
		{"良くなった", stream(lag), stream(), []Verdict{NotWorsened, NotWorsened, NotWorsened}, NoneWorsened},
		{"良いログに記録なし", parse(t), stream(lag), []Verdict{Incomparable, Incomparable, Incomparable}, Undetermined},
		{"悪いログが途中で切れた", stream(), parse(t, "==== Streaming Start ===="), []Verdict{Incomparable, Incomparable, Incomparable}, Undetermined},
		{"途中までの値で悪化を満たす", stream(), stream(lag, "==== Recording Start ===="), []Verdict{WorsenedVerdict, Incomparable, NotWorsened}, SomeWorsened},
		{"良いログが途中までで条件を満たさない", stream("==== Recording Start ===="), stream(), []Verdict{Incomparable, Incomparable, NotWorsened}, Undetermined},
		{"悪いログは録画だけ", stream(), parse(t, "Output 'adv_file_output': stopping", "Output 'adv_file_output': Total frames output: 9"),
			[]Verdict{NotWorsened, NotWorsened, Incomparable}, Undetermined},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := Compare(tt.good, tt.bad)
			order := []Symptom{RenderLag, EncodeLag, NetworkDrop}
			if r.Conclusion != tt.all {
				t.Errorf("結論 = %q, want %q", r.Conclusion, tt.all)
			}
			if len(r.Symptoms) != 3 {
				t.Fatalf("症状が3つない: %+v", r.Symptoms)
			}
			for i, s := range r.Symptoms {
				if s.Symptom != order[i] || s.Verdict != tt.want[i] {
					t.Errorf("%s = %s, want %s", s.Symptom, s.Verdict, tt.want[i])
				}
			}
		})
	}
}
