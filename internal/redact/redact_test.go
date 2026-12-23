package redact

import (
	"fmt"
	"strings"
	"testing"
)

func TestR7_3_Hidden(t *testing.T) {
	for _, tt := range []struct{ name, in, want string }{
		{"Windowsのパス", `C:\Users\testuser\Videos\a.mp4`, `C:\Users\` + User + `\Videos\a.mp4`},
		{"斜線の向きと大文字", `d:/users/Test User/a.png`, `d:/users/` + User + `/a.png`},
		{"二重の円記号", `C:\\Users\\testuser\\a`, `C:\\Users\\` + User + `\\a`},
		{"日本語の名前", `C:\Users\試験 太郎\a`, `C:\Users\` + User + `\a`},
		{"区切りのない末尾", `open C:\Users\testuser`, `open C:\Users\` + User},
		{"Mac", `/Users/testuser/Movies`, `/Users/` + User + `/Movies`},
		{"Linux", `file:///home/testuser/x`, `file:///home/` + User + `/x`},
		{"メール", `login as a.b+c@mail.example.com ok`, `login as ` + Mail + ` ok`},
		{"IPv4", `connect 192.0.2.10:1935`, `connect ` + IP + `:1935`},
		{"IPv6", `connect [2001:db8::1]:1935`, `connect [` + IP + `]:1935`},
		{"IPv6の文末", `bind to fe80::1.`, `bind to ` + IP + `.`},
		{"IPv6の::で終わる形", `bind fe80:: ok`, `bind ` + IP + ` ok`},
		{"Twitch", `key live_123456789_AbCdEf`, `key ` + Key},
		{"YouTube", `ab12-cd34-ef56-gh78-ij90`, Key},
		{"RTMPのアドレス", `rtmp://live.example.com/app/secretKey1`, `rtmp://live.example.com/` + Key},
		{"RTMPS、ポートと引数", `'rtmps://live.example.com:443/x?a=b' ok`, `'rtmps://live.example.com:443/` + Key + `' ok`},
		{"アドレスの認証情報", `https://user:pa55@example.com/x`, `https://` + Login + `@example.com/x`},
		{"引数の値", `https://example.com/?token=abc&x=1`, `https://example.com/?token=` + Key + `&x=1`},
		{"streamid", `srt://example.com:9000?streamid=abc`, `srt://example.com:9000?streamid=` + Key},
		{"設定の形", `Stream Key: hunter2 end`, `Stream Key: ` + Key + ` end`},
		{"コロンの直後のIPv4", `スマホ:192.168.1.5`, `スマホ:` + IP},
		{"コロンの直後とポート", `host:192.168.1.5:8080`, `host:` + IP + `:8080`},
		{"語の直後のIPv4", `Cam192.168.1.5`, `Cam` + IP},
		{"0で埋めたIPv4", `x 192.168.001.005`, `x ` + IP},
		{"コロンの直後のIPv6", `addr:2001:db8::1`, `addr:` + IP},
		{"コロンの直後のIPv6(2)", `ip:fe80::1ff:fe23:4567:890a`, `ip:` + IP},
		{"前に語が付く鍵", `配信 api_key=abc123`, `配信 api_key=` + Key},
		{"つながった鍵", `apikey=abc123`, `apikey=` + Key},
		{"秘密の値", `client_secret=abc refresh_token=def widget_token=ghi`, `client_secret=` + Key + ` refresh_token=` + Key + ` widget_token=` + Key},
		{"パスワードの別の書き方", `pwd=abc passwd=def pass=ghi sig=jkl`, `pwd=` + Key + ` passwd=` + Key + ` pass=` + Key + ` sig=` + Key},
		{"日本語の項目名", `パスワード: himitsu 配信キー:abc`, `パスワード: ` + Key + ` 配信キー:` + Key},
		{"Bearer", `Authorization: Bearer abc.def`, `Authorization: Bearer ` + Key},
		{"空白を含むパスワード", `password="my long pass" x`, `password=` + Key + ` x`},
		{"空白を含むRTMP", `rtmp://h.example/app/my key`, `rtmp://h.example/` + Key},
		{"Facebook", `FB-123456789012345-0-AbCdEfGhIjKlMnOp`, Key},
		{"大文字のTwitch", `LIVE_123456789_AbCdEf`, Key},
		{"大文字のYouTube", `AB12-CD34-EF56-GH78-IJ90`, Key},
		{"数字のない乱数", `qWxZrTbNmKpLsDfGhJvCxQwE`, Key},
		{"日本語のメール", `名前@例え.jp`, Mail},
		{"URLの中のメール", `to=a%40b.com`, `to=` + Mail},
		{"全角のメール", `a＠b.com`, Mail},
		{"localhostのメール", `a@localhost`, Mail},
		{"長い乱数", `id=x a1b2c3d4e5f6a7b8c9d0 y`, `id=x ` + Key + ` y`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := New().String(tt.in); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestR7_3_NameElsewhere(t *testing.T) {
	r := New([]byte("20:00:00.000: load C:\\Users\\Testuser\\a.png\n20:00:00.000: /home/試験/x"), []byte(`C:\Users\obs\a C:\Users\ab\b`))
	for in, want := range map[string]string{
		"- source: 'testuserのPC' (x)":  "- source: '" + User + "のPC' (x)",
		"- source: 'PC-TESTUSER' (x)":  "- source: 'PC-" + User + "' (x)",
		"testusers":                    "testusers",
		"試験のカメラ":                       User + "のカメラ",
		"OBS 33.0.3 (64-bit, windows)": "OBS 33.0.3 (64-bit, windows)", // ありふれた名前は、パスの外では伏せない
		"ab":                           "ab",                           // 短すぎる名前も同じ
	} {
		if got := r.String(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestR7_3_CollectNames(t *testing.T) {
	r := New([]byte("open 'C:\\Users\\hanako' failed\nC:\\Users\\jiroh\nC:\\Users\\game\\x /home/Ubuntu/x /home/120/x https://example.com/home/news/index.html /home/O'Brien/x"))
	for in, want := range map[string]string{
		"hanako cam": User + " cam", "jiroh cam": User + " cam", "O'Brien": User,
		"(game_capture)": "(game_capture)", "Ubuntu 24.04": "Ubuntu 24.04", "keyint: 120": "keyint: 120", "news": "news",
	} {
		if got := r.String(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
	var many strings.Builder
	for i := range 200_000 {
		fmt.Fprintf(&many, "/home/u%d/a ", i)
	}
	if r := New([]byte(many.String())); !r.TooManyNames || r.String("u10") != User {
		t.Error("名前が多すぎることを示していない")
	}
	if r.TooManyNames {
		t.Error("ふつうの数で、多すぎるとした")
	}
}

func TestR7_3_LongerNameFirst(t *testing.T) {
	r := New([]byte(`C:\Users\taro\a C:\Users\taro yamada\b`))
	if got := r.String("taro yamada PC"); got != User+" PC" {
		t.Errorf("短い名前だけを伏せた: %q", got)
	}
}

func TestR7_3_ValueWithKey(t *testing.T) {
	r := New()
	for _, tt := range [][3]string{{"passphrase", "hunterone", Key}, {"Driver Version", "31.0.101.200", "31.0.101.200"}, {"", "192.0.2.1", IP}, {"bitrate", "6000", "6000"}} {
		if got := r.Value(tt[0], tt[1]); got != tt[2] {
			t.Errorf("Value(%q, %q) = %q, want %q", tt[0], tt[1], got, tt[2])
		}
	}
}

func TestR7_3_KeepsUsefulText(t *testing.T) {
	for _, s := range []string{
		"20:00:00.123: OBS 33.0.3 (64-bit, windows)",
		"20:00:00.123: \t  Driver Version: 32.0.15.6094",
		"20:00:00.123: Windows Version: 10.0 Build 22631 (release: 23H2; revision: 4317; 64-bit)",
		"20:00:00.123:         - filter: '抑制' (noise_suppress_filter_v2)",
		"20:00:00.123: Output 'simple_stream': Number of lagged frames due to rendering lag/stalls: 2000 (0.9%)",
		"20:00:00.123: [obs-nvenc: 'advanced_video_recording'] settings:", "\tkeyint:       250", "\tmonkey: banana",
		"20:00:00.123: \t  Driver Version: 31.0.101.200", "main-game-left-side", "ElgatoGameCaptureHD60Pro", "StreamDeckPlugin64Release.dll", "Key: 緑",
		"obs-multi-rtmp.dll", "pipewire-screen-capture-source", "d::x", "20:00:00", "multipass: qres", "hotkey: F1",
		"wasapi_process_output_capture", "60000/1001", "1920x1080", "std::string",
	} {
		if got := New().String(s); got != s {
			t.Errorf("必要な文字まで伏せた: %q → %q", s, got)
		}
	}
}

func TestR7_3_ControlCharacters(t *testing.T) {
	got := New().String("a\x1b[31mb\x07c\u202ed\u2066\te")
	if strings.ContainsAny(got, "\x1b\x07\u202e\u2066") || !strings.Contains(got, "\te") {
		t.Errorf("端末や画面を乱す文字が残った: %q", got)
	}
}
