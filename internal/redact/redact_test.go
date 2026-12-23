package redact

import (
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
		{"Twitch", `key live_123456789_AbCdEf`, `key ` + Key},
		{"YouTube", `ab12-cd34-ef56-gh78-ij90`, Key},
		{"RTMPのアドレス", `rtmp://live.example.com/app/secretKey1`, `rtmp://live.example.com/` + Key},
		{"RTMPS、ポートと引数", `'rtmps://live.example.com:443/x?a=b' ok`, `'rtmps://live.example.com:443/` + Key + `' ok`},
		{"アドレスの認証情報", `https://user:pa55@example.com/x`, `https://` + Login + `@example.com/x`},
		{"引数の値", `https://example.com/?token=abc&x=1`, `https://example.com/?token=` + Key + `&x=1`},
		{"streamid", `srt://example.com:9000?streamid=abc`, `srt://example.com:9000?streamid=` + Key},
		{"設定の形", `Stream Key: hunter2 end`, `Stream Key: ` + Key + ` end`},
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

func TestR7_3_KeepsUsefulText(t *testing.T) {
	for _, s := range []string{
		"20:00:00.123: OBS 33.0.3 (64-bit, windows)",
		"20:00:00.123: \t  Driver Version: 32.0.15.6094",
		"20:00:00.123: Windows Version: 10.0 Build 22631 (release: 23H2; revision: 4317; 64-bit)",
		"20:00:00.123:         - filter: '抑制' (noise_suppress_filter_v2)",
		"20:00:00.123: Output 'simple_stream': Number of lagged frames due to rendering lag/stalls: 2000 (0.9%)",
		"20:00:00.123: [obs-nvenc: 'advanced_video_recording'] settings:", "\tkeyint:       250", "\tmonkey: banana",
		"wasapi_process_output_capture", "60000/1001", "1920x1080", "std::string",
	} {
		if got := New().String(s); got != s {
			t.Errorf("必要な文字まで伏せた: %q → %q", s, got)
		}
	}
}

func TestR7_3_ControlCharacters(t *testing.T) {
	got := New().String("a\x1b[31mb\x07c\u202ed\te")
	if strings.ContainsAny(got, "\x1b\x07\u202e") || !strings.Contains(got, "\te") {
		t.Errorf("端末や画面を乱す文字が残った: %q", got)
	}
}
