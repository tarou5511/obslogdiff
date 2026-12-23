package obslog

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// stamp は、各行に同じ時刻を付ける。
func stamp(lines ...string) []byte {
	var b strings.Builder
	for l := range strings.SplitSeq(strings.Join(lines, "\n"), "\n") {
		b.WriteString("20:00:00.000: " + l + "\n")
	}
	return []byte(b.String())
}

func mustParse(t *testing.T, lines ...string) *Log {
	t.Helper()
	// 最後の行が終わりの行だと「途中で切れた」とみなされるので、続きの行を足す。
	l, err := Parse(append(stamp(lines...), "20:00:00.000: Freeing OBS context data\n"...))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return l
}

const version = "OBS 33.0.3 (64-bit, windows)"

func video(base, out, fps string) string {
	return "video settings reset:\n\tbase resolution:   " + base + "\n\toutput resolution: " + out +
		"\n\tdownscale filter:  Bicubic\n\tfps:               " + fps + "\n\tformat:            NV12\n\tYUV mode:          Rec. 709/Partial"
}

func total(name string) string {
	return fmt.Sprintf("Output '%s': stopping\nOutput '%s': Total frames output: 1000\nOutput '%s': Total drawn frames: 1000", name, name, name)
}

func lagged(name, rate string) string {
	return fmt.Sprintf("Output '%s': Number of lagged frames due to rendering lag/stalls: 10 (%s%%)", name, rate)
}

func dropped(name, rate string) string {
	return fmt.Sprintf("Output '%s': Number of dropped frames due to insufficient bandwidth/connection stalls: 10 (%s%%)", name, rate)
}

const (
	streamStart = "==== Streaming Start ==============================================="
	streamStop  = "==== Streaming Stop ================================================"
	recStart    = "==== Recording Start ==============================================="
	recStop     = "==== Recording Stop ================================================"
	rule        = "------------------------------------------------"
	reconnect   = "Output 'simple_stream': Reconnecting in 2.00 seconds.."
)

func TestR1_3_SizeLimit(t *testing.T) {
	for _, tt := range []struct {
		name string
		size int
		want error
	}{
		{"ちょうど上限", 20 * 1024 * 1024, nil},
		{"1バイト超", 20*1024*1024 + 1, ErrTooLarge},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b, err := Read(strings.NewReader(strings.Repeat("x", tt.size)))
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if tt.want == nil && len(b) != tt.size {
				t.Errorf("len = %d, want %d(黙って切らない)", len(b), tt.size)
			}
		})
	}
}

func TestR1_4_NotOBSLog(t *testing.T) {
	for _, tt := range []struct {
		name, in string
		want     error
	}{
		{"空", "", ErrNotOBSLog},
		{"別の文章", "こんにちは\nOBSの設定について\n", ErrNotOBSLog},
		{"別のアプリのログ", "20:00:00.000: Server started\n20:00:01.000: Output done\n", ErrNotOBSLog},
		{"時刻のない引用", "video settings reset:\n", ErrNotOBSLog},
		{"版の行だけ", "20:00:00.000: OBS 30.0.0 (64-bit, windows)\n", nil},
		{"途中から始まるログ", "20:00:00.000: Output 'adv_stream': stopping\n", nil},
		{"BOM付き", "\ufeff20:00:00.000: OBS 30.0.0 (64-bit, windows)\n", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Parse([]byte(tt.in)); !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestR2_1_Environment(t *testing.T) {
	l := mustParse(t,
		"CPU Name: Example CPU 8-Core Processor",
		"Physical Memory: 16304MB Total, 9120MB Free",
		"Windows Version: 10.0 Build 22631 (release: 23H2; revision: 4317; 64-bit)",
		version,
		"Available Video Adapters: ",
		"\tAdapter 0: Example iGPU",
		"\t  Driver Version: 31.0.1.1",
		"\tAdapter 1: Example GPU 3060 (Laptop)",
		"\t  Driver Version: 32.0.15.6094",
		"Loading up D3D11 on adapter Example GPU 3060 (Laptop) (1)",
	)
	for _, tt := range []struct {
		name string
		got  Value[string]
		want string
		line int
	}{
		{"CPU", l.CPU, "Example CPU 8-Core Processor", 1},
		{"OS", l.OS, "Windows 10.0 Build 22631 (release: 23H2; revision: 4317; 64-bit)", 3},
		{"OBS", l.OBSVersion, "33.0.3 (64-bit, windows)", 4},
		{"GPU", l.GPU, "Example GPU 3060 (Laptop)", 10},
		{"ドライバー", l.GPUDriver, "32.0.15.6094", 9},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if !tt.got.Known || tt.got.V != tt.want {
				t.Fatalf("= %+v, want %q", tt.got, tt.want)
			}
			if tt.got.Evidence[0].Line != tt.line {
				t.Errorf("行番号 = %d, want %d", tt.got.Evidence[0].Line, tt.line)
			}
		})
	}
	if !l.MemoryMB.Known || l.MemoryMB.V != 16304 {
		t.Errorf("MemoryMB = %+v", l.MemoryMB)
	}
}

func TestR2_1_OtherOS(t *testing.T) {
	mac := mustParse(t, version, "Physical Memory: 32768MB Total", "OS Name: macOS", "OS Version: Version 15.1 (Build 24B83)")
	if mac.OS.V != "macOS Version 15.1 (Build 24B83)" || mac.MemoryMB.V != 32768 {
		t.Errorf("Mac: OS = %q, MemoryMB = %d", mac.OS.V, mac.MemoryMB.V)
	}
	linux := mustParse(t, version, "Kernel Version: Linux 6.8.0", `Distribution: "Ubuntu" "24.04"`,
		"Loading up OpenGL on adapter Example Corp Example GPU/PCIe/SSE2")
	if linux.OS.V != `"Ubuntu" "24.04" (Linux 6.8.0)` || linux.GPU.V != "Example Corp Example GPU/PCIe/SSE2" {
		t.Errorf("Linux: OS = %q, GPU = %q", linux.OS.V, linux.GPU.V)
	}
}

func TestR2_1_VideoAudioPlugins(t *testing.T) {
	l := mustParse(t, version, video("2560x1440", "1920x1080", "60000/1001"),
		"audio settings reset:\n\tsamples per sec: 48000\n\tspeakers:        2",
		"  Loaded Modules:\n    win-capture.dll\n    obs-browser.dll", rule, "    ただの字下げ.dll")
	if l.Video.Base.V != (Resolution{2560, 1440}) || l.Video.Output.V != (Resolution{1920, 1080}) || l.Video.FPS.V != (Ratio{60000, 1001}) {
		t.Errorf("Video = %+v", l.Video)
	}
	if l.Video.Downscale.V != "Bicubic" || l.Video.Format.V != "NV12" || l.Video.Color.V != "Rec. 709/Partial" {
		t.Errorf("Video = %+v", l.Video)
	}
	if l.Audio.SampleRate.V != "48000" || l.Audio.Speakers.V != "2" {
		t.Errorf("Audio = %+v", l.Audio)
	}
	var files []string
	for _, p := range l.Plugins.V {
		files = append(files, fmt.Sprint(p.File, ":", p.Evidence.Line))
	}
	if want := []string{"obs-browser.dll:14", "win-capture.dll:13"}; !reflect.DeepEqual(files, want) {
		t.Errorf("Plugins = %v, want %v", files, want)
	}
}

func scenes(lines ...string) string {
	return rule + "\nLoaded scenes:\n" + strings.Join(lines, "\n") + "\n" + rule
}

func describe(l *Log) []string {
	var out []string
	for _, s := range l.Sources.V {
		out = append(out, fmt.Sprintf("%s|%s|%t", s.Name, s.ID, s.Enabled))
	}
	for _, f := range l.Filters.V {
		out = append(out, fmt.Sprintf("%s>%s|%s|%t", f.Parent, f.Name, f.ID, f.Enabled))
	}
	return out
}

func TestR2_1_Scenes(t *testing.T) {
	l := mustParse(t, version, scenes(
		"- scene 'メイン':",
		"    - source: 'ゲーム' (game_capture)",
		"        - monitoring: enabled",
		"        - filter: '色' (color_filter_v2)",
		"    - source: 'まとめ' (group)",
		"        - filter: '全体' (crop_filter)",
		"        - source: 'It's (new) cam' (dshow_input) (disabled)",
		"            - filter: 'ぼかし' (nv_blur_filter) (disabled)",
		"    - filter: 'シーン用' (scale_filter)",
		"- scene '休憩':",
		"    - source: 'ゲーム' (game_capture) (disabled)",
	), "- source: '範囲外' (browser_source)")
	want := []string{
		"It's (new) cam|dshow_input|false", "まとめ|group|true", "ゲーム|game_capture|true",
		"It's (new) cam>ぼかし|nv_blur_filter|false", "まとめ>全体|crop_filter|true",
		"ゲーム>色|color_filter|true", "メイン>シーン用|scale_filter|true",
	}
	if got := describe(l); !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestR2_1_Encoders(t *testing.T) {
	l := mustParse(t, version,
		"[x264 encoder: 'simple_video_stream'] preset: veryfast",
		"[x264 encoder: 'simple_video_stream'] settings:\n\trate_control: CBR\n\tbitrate:      6000\n\tcrf:          0\n",
		"[FFmpeg aac encoder: 'simple_aac'] bitrate: 160, channels: 2, channel_layout: stereo, track: 1",
		"[Media Source '動画']: settings:\n\tinput:                   C:/a.mp4",
		"[qsv encoder: 'simple_video_recording'] settings:\n\tcodec:          AVC\n\trate_control:   ICQ",
		"\tICQ Quality:    23",
		"\ttarget_usage:   TU4",
		"別の行", "\tbitrate: 999",
	)
	if len(l.Encoders.V) != 2 {
		t.Fatalf("Encoders = %+v", l.Encoders.V)
	}
	rec, st := l.Encoders.V[0], l.Encoders.V[1]
	if st.Type != "x264 encoder" || st.Settings["preset"].Value != "veryfast" || st.Settings["bitrate"].Value != "6000" || len(st.Settings) != 4 {
		t.Errorf("配信 = %+v", st)
	}
	if rec.Type != "qsv encoder" || rec.Settings["icq quality"].Value != "23" || rec.Settings["target_usage"].Value != "TU4" || rec.Settings["bitrate"].Value != "" {
		t.Errorf("録画 = %+v", rec)
	}
}

func TestR2_2_UnknownLinesIgnored(t *testing.T) {
	l := mustParse(t, "まったく知らない行", version, "[plugin] ???", video("1920x1080", "こわれた", "60"), "Physical Memory: たくさん")
	if !l.OBSVersion.Known || !l.Video.Base.Known {
		t.Error("読める項目まで失われた")
	}
	if l.Video.Output.Known || l.Video.FPS.Known || l.MemoryMB.Known {
		t.Errorf("読めない値が不明になっていない: %+v %+v %+v", l.Video.Output, l.Video.FPS, l.MemoryMB)
	}
}

func TestR2_3_MissingIsUnknown(t *testing.T) {
	l := mustParse(t, version)
	if l.CPU.Known || l.GPU.Known || l.GPUDriver.Known || l.Plugins.Known || l.Sources.Known || l.Filters.Known || l.Encoders.Known || l.Audio.Speakers.Known {
		t.Errorf("記録のない項目が不明になっていない: %+v", l.Config)
	}
	cut := mustParse(t, version, "Loaded scenes:", "- scene 'メイン':", "    - source: 'ゲーム' (game_capture)")
	if cut.Sources.Known {
		t.Error("一覧の途中で切れたのに、素材を全部読めたことになっている")
	}
	cut = mustParse(t, version, "  Loaded Modules:", "    a.dll")
	if cut.Plugins.Known {
		t.Error("一覧の途中で切れたのに、プラグインを全部読めたことになっている")
	}
	empty := mustParse(t, version, scenes("- scene 'メイン':"))
	if !empty.Sources.Known || len(empty.Sources.V) != 0 {
		t.Error("素材が0件のときは「不明」ではない")
	}
}

func TestR2_4_SettingsAtLastSession(t *testing.T) {
	first, second, after := video("1280x720", "1280x720", "30/1"), video("1920x1080", "1920x1080", "60/1"), video("640x480", "640x480", "10/1")
	l := mustParse(t, version, first, streamStart, total("simple_stream"), streamStop, second,
		streamStart, total("simple_stream"), streamStop, after)
	if l.Video.Base.V != (Resolution{1920, 1080}) {
		t.Errorf("最後の配信の設定ではない: %+v", l.Video.Base.V)
	}
	l = mustParse(t, version, first, second)
	if l.Video.Base.V != (Resolution{1920, 1080}) {
		t.Errorf("配信がないときは最後の値: %+v", l.Video.Base.V)
	}
	l = mustParse(t, version, first, streamStart, total("simple_stream"), streamStop, second, total("virtualcam_output"))
	if l.Video.Base.V != (Resolution{1280, 720}) {
		t.Errorf("仮想カメラの終了は、配信・録画の終了ではない: %+v", l.Video.Base.V)
	}
}

func TestR2_5_RuntimeChanges(t *testing.T) {
	l := mustParse(t, version, scenes("- scene 'メイン':", "    - source: '古い' (image_source)", "        - filter: 'F' (crop_filter)",
		"    - source: '共用' (color_source)", "- scene '休憩':", "    - source: '共用' (color_source)"),
		"User added source 'a' (b)' (browser_source) to scene 'メイン'",
		"User added filter '新' (clut_filter) to source '共用'",
		"User Removed source '古い' (image_source) from scene 'メイン'",
		"User Removed source '共用' (color_source) from scene 'メイン'",
		streamStart, total("adv_stream"), streamStop,
		"User added source '配信後' (game_capture) to scene 'メイン'")
	want := []string{"a' (b)|browser_source|true", "共用|color_source|true", "共用>新|clut_filter|true"}
	if got := describe(l); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestR3_2_WorstSession(t *testing.T) {
	l := mustParse(t, version, streamStart, total("simple_stream"), lagged("simple_stream", "1.2"), streamStop,
		recStart, total("simple_file_output"), lagged("simple_file_output", "12.5"), recStop,
		streamStart, total("simple_stream"), lagged("simple_stream", "3.4"), streamStop)
	if l.RenderLag.State != Measured || l.RenderLag.Rate != 125 {
		t.Fatalf("RenderLag = %+v, want 12.5%%", l.RenderLag)
	}
	if !strings.Contains(l.RenderLag.Where, "録画") || !strings.Contains(l.RenderLag.Where, "1回目") {
		t.Errorf("Where = %q(録画の1回目と分かること)", l.RenderLag.Where)
	}
	if e := l.RenderLag.Evidence; len(e) != 1 || e[0].Line != 12 || !strings.Contains(e[0].Text, "12.5%") {
		t.Errorf("Evidence = %+v", e)
	}
}

func TestR3_5_R3_7_R3_8_R3_11_States(t *testing.T) {
	encode := "Video stopped, number of skipped frames due to encoding lag: 10/1000 (1.0%)"
	for _, tt := range []struct {
		name                    string
		lines                   []string
		render, encode, network Measure
	}{
		{"何も始めていない", nil, Measure{}, Measure{}, Measure{}},
		{"配信が終わり、症状の行がない", []string{streamStart, total("simple_stream"), streamStop},
			Measure{State: Measured}, Measure{State: Measured}, Measure{State: Measured}},
		{"録画だけ", []string{recStart, total("adv_file_output"), recStop},
			Measure{State: Measured}, Measure{State: Measured}, Measure{}},
		{"配信の途中で切れた", []string{streamStart},
			Measure{State: Unknown}, Measure{State: Unknown}, Measure{State: Unknown}},
		{"配信は終わり、録画の途中で切れた", []string{streamStart, recStart, total("simple_stream"), streamStop},
			Measure{State: Measured, Partial: true}, Measure{State: Measured, Partial: true}, Measure{State: Measured}},
		{"再接続の後で切れた", []string{streamStart, total("simple_stream"), reconnect},
			Measure{State: Measured, Partial: true}, Measure{State: Measured, Partial: true}, Measure{State: Measured, Partial: true}},
		{"再接続して最後まで終わった", []string{streamStart, total("simple_stream"), dropped("simple_stream", "4.0"), reconnect, total("simple_stream"), streamStop},
			Measure{State: Measured}, Measure{State: Measured}, Measure{State: Measured, Rate: 40}},
		{"仮想カメラだけ", []string{"==== Virtual Camera Start ====", total("virtualcam_output"), lagged("virtualcam_output", "9.0")},
			Measure{}, Measure{}, Measure{}},
		{"録画の途中で切れ、配信なし", []string{recStart}, Measure{State: Unknown}, Measure{State: Unknown}, Measure{}},
		{"全部に値がある", []string{streamStart, total("simple_stream"), lagged("simple_stream", "2.0"), dropped("simple_stream", "3.0"), encode, streamStop},
			Measure{State: Measured, Rate: 20}, Measure{State: Measured, Rate: 10}, Measure{State: Measured, Rate: 30}},
		{"割合が読めない", []string{streamStart, total("simple_stream"), lagged("simple_stream", "-nan"), streamStop},
			Measure{State: Unknown}, Measure{State: Measured}, Measure{State: Measured}},
		{"途中から始まるログ", []string{total("simple_stream"), streamStop},
			Measure{State: Measured}, Measure{State: Measured}, Measure{State: Measured}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := mustParse(t, append([]string{version}, tt.lines...)...)
			for _, c := range []struct {
				name      string
				got, want Measure
			}{{"描画", l.RenderLag, tt.render}, {"エンコード", l.EncodeLag, tt.encode}, {"回線", l.NetworkDrop, tt.network}} {
				if c.got.State != c.want.State || c.got.Partial != c.want.Partial || c.got.State == Measured && c.got.Rate != c.want.Rate {
					t.Errorf("%s = %+v, want %+v", c.name, c.got, c.want)
				}
				if c.got.State == Measured && len(c.got.Evidence) == 0 {
					t.Errorf("%s: 0.0%%でも根拠の行が必要", c.name)
				}
			}
		})
	}
}

func TestR6_1_LineNumbers(t *testing.T) {
	for _, tt := range []struct{ name, sep string }{{"LF", "\n"}, {"CRLF", "\r\n"}} {
		t.Run(tt.name, func(t *testing.T) {
			in := strings.Join([]string{"", "20:00:00.000: " + strings.Repeat("長い", 50000), "20:00:01.000: " + version}, tt.sep) // 最後の改行なし
			l, err := Parse([]byte(in))
			if err != nil {
				t.Fatal(err)
			}
			if e := l.OBSVersion.Evidence[0]; e.Line != 3 || e.Text != "20:00:01.000: "+version {
				t.Errorf("Evidence = %+v", e)
			}
		})
	}
}

func TestR3_2_ShortSessions(t *testing.T) {
	session := func(name string, frames int, extra ...string) string {
		return strings.Join(append([]string{fmt.Sprintf("Output '%s': stopping\nOutput '%s': Total drawn frames: 9 (%d attempted)", name, name, frames)}, extra...), "\n")
	}
	encode := func(total int, rate string) string {
		return fmt.Sprintf("Video stopped, number of skipped frames due to encoding lag: 1/%d (%s%%)", total, rate)
	}
	fps30 := video("1x1", "1x1", "30/1")
	for _, tt := range []struct {
		name           string
		lines          []string
		render, encode Permille
	}{
		{"1分未満は使わない", []string{fps30, session("simple_file_output", 1799, lagged("simple_file_output", "15.0")), encode(1799, "20.0"),
			session("simple_stream", 1800, lagged("simple_stream", "0.1"))}, 1, 0},
		{"ちょうど1分は使う", []string{fps30, session("simple_file_output", 1800, lagged("simple_file_output", "15.0")), encode(1800, "20.0"),
			session("simple_stream", 1800, lagged("simple_stream", "0.1"))}, 150, 200},
		{"短い回しかなければ使う", []string{fps30, session("simple_file_output", 300, lagged("simple_file_output", "15.0")), encode(300, "20.0")}, 150, 200},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := mustParse(t, append([]string{version}, tt.lines...)...)
			if l.RenderLag.Rate != tt.render || l.EncodeLag.Rate != tt.encode {
				t.Errorf("描画 = %d, エンコード = %d, want %d, %d", l.RenderLag.Rate, l.EncodeLag.Rate, tt.render, tt.encode)
			}
		})
	}
}

func TestR2_5_RenameAndVisibility(t *testing.T) {
	l := mustParse(t, version, scenes("- scene 'メイン':", "    - source: 'a' (browser_source)", "        - filter: 'f' (clut_filter)",
		"    - source: 'b' (image_source) (disabled)", "    - source: 'G' (group)", "        - source: '子' (color_source)",
		"- scene '消す':", "    - source: 'c' (image_source)", "    - source: 'G2' (group)", "        - source: '孫' (color_source)"),
		"Source 'a' renamed to 'A'",
		"User renamed filter 'f' on source 'A' to 'F'",
		"User duplicated filter 'F' (clut_filter) from 'F' to source 'b'",
		"User set sceneitem 'b' (2) on scene 'メイン' to enabled",
		"User set sceneitem '子' (1) on scene 'G' to disabled (undo_redo)",
		"User set filter 'F' on source 'b' to disabled",
		"User Removed scene '消す'")
	want := []string{"A|browser_source|true", "G|group|true", "b|image_source|true", "子|color_source|false", "A>F|clut_filter|true", "b>F|clut_filter|false"}
	if got := describe(l); !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestR2_6_TruncatedLists(t *testing.T) {
	const omitted = "Last log entry repeated for 4 more lines"
	l := mustParse(t, version, "  Loaded Modules:", "    a.dll", omitted, rule,
		"Loaded scenes:", "- scene 'S':", "    - source: 'a' (image_source)", omitted, "    - source: 'b' (browser_source)", rule)
	if !l.Plugins.Known || !l.Plugins.Partial || !l.Sources.Partial || !l.Filters.Partial || len(l.Sources.V) != 2 {
		t.Errorf("省略を記録していない: Plugins=%+v Sources=%+v", l.Plugins, l.Sources)
	}
	l = mustParse(t, version, "  Loaded Modules:", "    a.dll", rule, omitted, scenes("- scene 'S':"))
	if l.Plugins.Partial || l.Sources.Partial {
		t.Error("一覧の外の省略で、一部不明になった")
	}
}

func TestR2_7_VisibilityKnown(t *testing.T) {
	for v, want := range map[string]bool{"30.0.0": false, "32.2.2": false, "33.0.0": true, "34.1.0-beta1": true} {
		if got := mustParse(t, "OBS "+v+" (64-bit, windows)").VisibilityKnown; got != want {
			t.Errorf("%s: VisibilityKnown = %v, want %v", v, got, want)
		}
	}
}

func TestR3_2_LengthFromAttempted(t *testing.T) {
	long, fps := total("simple_stream"), video("1x1", "1x1", "10/1")
	for _, tt := range []struct {
		name, drawn string
		want        Permille
	}{
		{"遅れのため描けた数だけが1分未満", "350 (700 attempted)", 500},
		{"試みた数も1分未満", "350 (599 attempted)", 0},
	} {
		l := mustParse(t, fps, "Output 'simple_file_output': stopping", "Output 'simple_file_output': Total drawn frames: "+tt.drawn, lagged("simple_file_output", "50.0"), long)
		if l.RenderLag.Rate != tt.want {
			t.Errorf("%s: %+v", tt.name, l.RenderLag)
		}
	}
	l := mustParse(t, fps, "Output 'simple_file_output': stopping", "Output 'simple_file_output': Total drawn frames: 18 (35 attempted)", lagged("simple_file_output", "48.6"),
		"Output 'simple_stream': stopping", "Output 'simple_stream': Total drawn frames: 0")
	if l.RenderLag.Rate != 486 {
		t.Errorf("0コマの回が、値のある回を押しのけた: %+v", l.RenderLag)
	}
}

func TestR3_2_ReplayBufferEncodeLag(t *testing.T) {
	const stopped = "Video stopped, number of skipped frames due to encoding lag: "
	replay := "==== Replay Buffer Start ====\nOutput 'replay_buffer': stopping\n" + stopped + "10800/36000 (30.0%)\n==== Replay Buffer Stop ===="
	l := mustParse(t, streamStart, total("simple_stream"), stopped+"360/36000 (1.0%)", streamStop, replay)
	if l.EncodeLag.State != Measured || l.EncodeLag.Rate != 10 {
		t.Errorf("後のリプレイバッファを数えた: %+v", l.EncodeLag)
	}
	l = mustParse(t, streamStart, total("simple_stream"), streamStop, replay)
	if l.EncodeLag.State != Measured || l.EncodeLag.Rate != 0 {
		t.Errorf("配信中の遅れが0のとき、後のリプレイバッファを数えた: %+v", l.EncodeLag)
	}
	l = mustParse(t, replay, streamStart, total("simple_stream"), stopped+"360/36000 (1.0%)", streamStop)
	if l.EncodeLag.Rate != 10 {
		t.Errorf("前のリプレイバッファを数えた: %+v", l.EncodeLag)
	}
}

func TestR3_8_R3_11_CutWhileStopping(t *testing.T) {
	const out = "Output 'simple_stream': "
	stop := out + "stopping\n" + out + "Total frames output: 1000\n"
	for _, tt := range []struct {
		name                 string
		lines                []string
		render, encode, drop State
		partial              bool
	}{
		{"症状の行の前で切れた", []string{streamStart, stop + out + "Total drawn frames: 900 (1000 attempted)"}, Unknown, Unknown, Unknown, false},
		{"描画の行の後で切れた", []string{streamStart, stop + out + "Total drawn frames: 900 (1000 attempted)", lagged("simple_stream", "10.0")}, Measured, Unknown, Unknown, false},
		{"2回目がstoppingで切れた", []string{streamStart, total("simple_stream"), streamStop, streamStart, out + "stopping"}, Measured, Measured, Measured, true},
		{"切れていない", []string{streamStart, total("simple_stream"), streamStop}, Measured, Measured, Measured, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l, err := Parse(stamp(tt.lines...))
			if err != nil {
				t.Fatal(err)
			}
			if l.RenderLag.State != tt.render || l.EncodeLag.State != tt.encode || l.NetworkDrop.State != tt.drop || l.RenderLag.Partial != tt.partial {
				t.Errorf("描画 %+v\nエンコード %+v\n回線 %+v", l.RenderLag, l.EncodeLag, l.NetworkDrop)
			}
		})
	}
	l := mustParse(t, streamStart, out+"stopping", out+"Total frames output: 900 (1000 attempted)", out+"Total drawn frames: 900 (1000 attempted)", streamStop)
	if l.RenderLag.State != Unknown || l.NetworkDrop.State != Unknown || l.EncodeLag.State != Measured {
		t.Errorf("attemptedがあるのに症状の行がない: %+v %+v", l.RenderLag, l.NetworkDrop)
	}
}

func TestR2_4_EncodersOfLastSession(t *testing.T) {
	enc := func(name string) string { return "[obs-nvenc: '" + name + "'] settings:\n\tbitrate: 1" }
	names := func(l *Log) (out []string) {
		for _, e := range l.Config.Encoders.V {
			out = append(out, e.Name)
		}
		return out
	}
	rec, str := enc("simple_video_recording"), enc("simple_video_stream")
	for _, tt := range []struct {
		name  string
		lines []string
		want  []string
	}{
		{"前の録画だけで使った", []string{rec, recStart, total("simple_file_output"), recStop, str, streamStart, total("simple_stream"), streamStop}, []string{"simple_video_stream"}},
		{"同時に使った", []string{str, streamStart, rec, recStart, total("simple_file_output"), recStop, total("simple_stream"), streamStop}, []string{"simple_video_recording", "simple_video_stream"}},
		{"再接続では捨てない", []string{str, streamStart, rec, recStart, total("simple_file_output"), recStop, "Output 'simple_stream': stopping", reconnect, str, total("simple_stream"), streamStop}, []string{"simple_video_recording", "simple_video_stream"}},
	} {
		if got := names(mustParse(t, tt.lines...)); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestR2_5_SameSourceTwice(t *testing.T) {
	twice := scenes("- scene 'S':", "    - source: 'a' (x)", "    - source: 'a' (x)")
	for _, tt := range []struct {
		name    string
		actions []string
		exists  bool
		enabled bool
	}{
		{"1つ消す", []string{"User Removed source 'a' (x) from scene 'S'"}, true, true},
		{"2つ消す", []string{"User Removed source 'a' (x) from scene 'S'", "User Removed source 'a' (x) from scene 'S'"}, false, false},
		{"1つ隠す", []string{"User set sceneitem 'a' (2) on scene 'S' to disabled"}, true, true},
		{"2つとも隠す", []string{"User set sceneitem 'a' (2) on scene 'S' to disabled", "User set sceneitem 'a' (1) on scene 'S' to disabled"}, true, false},
		{"同じ1つを2度隠す", []string{"User set sceneitem 'a' (2) on scene 'S' to disabled", "User set sceneitem 'a' (2) on scene 'S' to disabled"}, true, true},
		{"隠して戻す", []string{"User set sceneitem 'a' (2) on scene 'S' to disabled", "User set sceneitem 'a' (1) on scene 'S' to disabled", "User set sceneitem 'a' (2) on scene 'S' to enabled"}, true, true},
	} {
		v := mustParse(t, append([]string{version, twice}, tt.actions...)...).Config.Sources.V
		if (len(v) == 1) != tt.exists || tt.exists && v[0].Enabled != tt.enabled {
			t.Errorf("%s: %+v", tt.name, v)
		}
	}
}

func TestR2_5_FilterOnUnlistedSource(t *testing.T) {
	l := mustParse(t, version, scenes("- scene 'S':", "    - source: 'a' (x)"), "User added filter 'f' (gain_filter) to source 'マイク'", "User added filter 'g' (gain_filter) to source 'a'")
	if f := l.Config.Filters.V; len(f) != 1 || f[0].Name != "g" {
		t.Errorf("一覧に出ない全体の音声機器のフィルターを足した: %+v", f)
	}
}

func TestR2_6_FilterAfterOmission(t *testing.T) {
	l := mustParse(t, version, scenes("- scene 'S':", "    - source: 'a' (x)", "Last log entry repeated for 4 more lines", "        - filter: 'f' (y)", "    - source: 'b' (x)", "        - filter: 'g' (y)"))
	if f := l.Config.Filters.V; len(f) != 1 || f[0].Name != "g" || f[0].Parent != "b" {
		t.Errorf("省略された素材のフィルターを、別の素材に付けた: %+v", f)
	}
}

func TestR2_1_InterruptedPluginList(t *testing.T) {
	l := mustParse(t, "  Loaded Modules:", "    a.dll", "CPU Name: 割り込み", "    b.dll", rule, "    c.dll")
	if p := l.Config.Plugins.V; len(p) != 2 || l.Config.CPU.V != "割り込み" {
		t.Errorf("%+v %+v", p, l.Config.CPU)
	}
}

func TestR2_1_R2_4_CRLF(t *testing.T) {
	text := string(stamp(version, video("1920x1080", "1280x720", "60/1"), "audio settings reset:\n\tspeakers:        2", "  Loaded Modules:\n    a.dll", rule,
		scenes("- scene 'S':", "    - source: 'a' (x)", "        - filter: 'f' (y)"), "[x264 encoder: 'simple_video_stream'] settings:\n\tbitrate: 1",
		streamStart, total("simple_stream"), lagged("simple_stream", "5.0"), streamStop, video("640x480", "640x480", "10/1")))
	lf, err1 := Parse([]byte(text))
	crlf, err2 := Parse([]byte(strings.ReplaceAll(text, "\n", "\r\n")))
	if err1 != nil || err2 != nil || !reflect.DeepEqual(lf, crlf) {
		t.Errorf("改行の違いで結果が変わった\nLF   %+v\nCRLF %+v", lf, crlf)
	}
	if lf.Video.Base.V != (Resolution{1920, 1080}) || lf.RenderLag.Rate != 50 || len(lf.Filters.V) != 1 {
		t.Errorf("比べる元の結果が違う: %+v", lf)
	}
}

func TestR3_2_WhichSession(t *testing.T) {
	str := func(rate string) string { return total("simple_stream") + "\n" + lagged("simple_stream", rate) }
	for _, tt := range []struct {
		name  string
		lines []string
		rate  Permille
		where string
	}{
		{"2回目が悪い", []string{str("1.0"), str("9.0")}, 90, "配信の2回目"},
		{"同じ値なら先の回", []string{str("5.0"), str("5.0")}, 50, "配信の1回目"},
	} {
		if m := mustParse(t, tt.lines...).RenderLag; m.Rate != tt.rate || !strings.Contains(m.Where, tt.where) {
			t.Errorf("%s: %+v", tt.name, m)
		}
	}
}

func TestR3_2_R3_5_OutputNames(t *testing.T) {
	if m := mustParse(t, total("rtmp multitrack video"), dropped("rtmp multitrack video", "4.0")).NetworkDrop; m.Rate != 40 {
		t.Errorf("複数の画質の配信: %+v", m)
	}
	l := mustParse(t, total("adv_ffmpeg_output"), lagged("adv_ffmpeg_output", "4.0"))
	if l.RenderLag.Rate != 40 || l.NetworkDrop.State != NoRecord {
		t.Errorf("FFmpegでの録画: %+v", l)
	}
	l = mustParse(t, total("simple_file_output"), dropped("simple_file_output", "9.0"), total("simple_stream"))
	if l.NetworkDrop.State != Measured || l.NetworkDrop.Rate != 0 {
		t.Errorf("録画の回線の値を数えた: %+v", l.NetworkDrop)
	}
}

func TestR3_8_R3_11_OpenSessions(t *testing.T) {
	if m := mustParse(t, streamStart, total("simple_stream"), reconnect, streamStop).RenderLag; m.State != Measured || m.Partial {
		t.Errorf("Stopの線で終わったのに、途中まで: %+v", m)
	}
	if m := mustParse(t, version, streamStart).RenderLag; m.State != Unknown || len(m.Evidence) != 1 || m.Evidence[0].Line != 2 {
		t.Errorf("不明の根拠: %+v", m)
	}
}

func TestR2_4_LastValuesWin(t *testing.T) {
	src := func(scene, name string) string {
		return scenes("- scene '"+scene+"':", "    - source: '"+name+"' (x)", "        - filter: 'F"+name+"' (y)")
	}
	l := mustParse(t, version, src("S1", "旧"), src("S2", "新"))
	if len(l.Sources.V) != 1 || l.Sources.V[0].Name != "新" || len(l.Filters.V) != 1 || !reflect.DeepEqual(l.Scenes, []string{"S2"}) {
		t.Errorf("前のシーンコレクションが残った: %+v", l.Config)
	}
	l = mustParse(t, video("1x1", "1x1", "60/1"), "video settings reset:\n\tbase resolution: 2x2")
	if l.Video.FPS.Known || l.Video.Base.V.W != 2 {
		t.Errorf("前の映像設定が残った: %+v", l.Video)
	}
	l = mustParse(t, version, "Available Video Adapters: ", "\tAdapter 0: G", "\t  Driver Version: 1", "Loading up D3D11 on adapter G (0)", "Loading up D3D11 on adapter H (1)")
	if l.GPU.V != "H" || l.GPUDriver.Known {
		t.Errorf("前のGPUのドライバーが残った: %+v", l.GPUDriver)
	}
	enc := func(name string) string { return "[x: '" + name + "'] settings:\n\tbitrate: 1" }
	rec := []string{enc("simple_video_recording"), recStart, total("simple_file_output"), recStop}
	l = mustParse(t, enc("simple_video_stream"), streamStart, strings.Join(rec, "\n"), strings.Join(rec, "\n"), total("simple_stream"), streamStop)
	if len(l.Encoders.V) != 2 {
		t.Errorf("配信中に録画だけ終わったとき、配信のエンコーダーを捨てた: %+v", l.Encoders.V)
	}
}

func TestR2_5_Operations(t *testing.T) {
	two := scenes("- scene 'A':", "    - source: 'x' (i)", "- scene 'B':", "    - source: 'x' (i) (disabled)")
	for _, tt := range []struct {
		name  string
		lines []string
		want  string
	}{
		{"別のシーンの表示は変えない", []string{two, "User set sceneitem 'x' (1) on scene 'B' to disabled"}, "x:true"},
		{"両方のシーンで隠す", []string{two, "User set sceneitem 'x' (1) on scene 'A' to disabled"}, "x:false"},
		{"シーンの改名の後に隠す", []string{two, "Source 'A' renamed to 'C'", "User set sceneitem 'x' (1) on scene 'C' to disabled"}, "x:false"},
		{"足したシーンの素材は残る", []string{two, "User added scene 'N'", "User added source 'y' (i) to scene 'N'", "User Removed scene 'A'", "User Removed scene 'B'"}, "y:true"},
		{"表示中と非表示が1つずつなら、消した後も表示", []string{scenes("- scene 'S':", "    - source: 'a' (i)", "    - source: 'a' (i) (disabled)"), "User Removed source 'a' (i) from scene 'S'"}, "a:true"},
	} {
		var got []string
		for _, s := range mustParse(t, append([]string{version}, tt.lines...)...).Sources.V {
			got = append(got, fmt.Sprintf("%s:%v", s.Name, s.Enabled))
		}
		if strings.Join(got, " ") != tt.want {
			t.Errorf("%s: %v, want %s", tt.name, got, tt.want)
		}
	}
	l := mustParse(t, version, scenes("- scene 'S':", "    - source: 'a' (i)", "        - filter: 'f' (y)"), "User removed filter 'f' (y) from source 'a'")
	if len(l.Filters.V) != 0 {
		t.Errorf("消したフィルターが残った: %+v", l.Filters.V)
	}
}

func FuzzQ2_Parse(f *testing.F) {
	full := stamp(version, video("1920x1080", "1280x720", "60/1"), scenes("- scene 'a':", "    - source: 'b' (game_capture)", "        - filter: 'c' (clut_filter)"),
		"[x264 encoder: 'simple_video_stream'] settings:\n\tbitrate: 1", "User added source 'x' (y) to scene 'a'",
		streamStart, total("simple_stream"), lagged("simple_stream", "1.0"), streamStop)
	f.Add(full)
	f.Add(full[:len(full)/2])
	f.Add([]byte(strings.ReplaceAll(string(full), "\n", "\r\n")))
	f.Add([]byte("20:00:00.000: OBS 30.0.0 (\xff\xfe)\n20:00:00.000: Output '': stopping"))
	f.Add([]byte("20:00:00.000: Loaded scenes:\n20:00:00.000:         - filter: 'x' (y)"))
	f.Add([]byte(strings.Repeat("x", 70000)))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		l, err := Parse(data)
		if err != nil {
			if !errors.Is(err, ErrNotOBSLog) {
				t.Fatalf("想定外のエラー: %v", err)
			}
			return
		}
		lines := strings.Count(string(data), "\n") + 1
		check := func(evs ...Evidence) {
			for _, e := range evs {
				if e.Line < 1 || e.Line > lines {
					t.Fatalf("行番号 %d が範囲外(全%d行)", e.Line, lines)
				}
			}
		}
		check(l.OBSVersion.Evidence...)
		check(l.Video.Base.Evidence...)
		for _, m := range []Measure{l.RenderLag, l.EncodeLag, l.NetworkDrop} {
			check(m.Evidence...)
			if m.State == Measured && (m.Rate < 0 || m.Rate > 1000) {
				t.Fatalf("割合が0〜100%%の外: %+v", m)
			}
		}
		for _, s := range l.Sources.V {
			check(s.Evidence)
		}
		again, _ := Parse(data)
		if !reflect.DeepEqual(l, again) {
			t.Fatal("同じ入力で結果が違う")
		}
	})
}
