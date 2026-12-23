// Package redact は、表示する文字列から個人情報を伏せる(R7.3)。
package redact

import (
	"bytes"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// 伏せた所に入れる文字。
const (
	User  = "[ユーザー名]"
	Mail  = "[メール]"
	IP    = "[IPアドレス]"
	Key   = "[配信キー]"
	Login = "[認証情報]"
)

var (
	// 名前には空白が入ることがあるので、次の区切りまでを名前とみなす。区切りがなければ行末まで伏せる。
	homePath = regexp.MustCompile(`(?i)([\\/](?:users|home)[\\/]+)([^\\/:*?"<>|\r\n\t]+)`)
	login    = regexp.MustCompile(`(://)[^/\s@]+@`)
	mail     = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)+`)
	rtmp     = regexp.MustCompile(`(?i)(\brtmp[a-z]*://[^/\s'"]+/)[^\s'"]+`)
	secret   = regexp.MustCompile(`(?i)\b((?:stream[ _\-]?)?key|streamid|passphrase|password|(?:access[_\-]?|auth[_\-]?)?token|secret|signature)(\s*[=:]\s*)["']?[^\s&"']+`)
	twitch   = regexp.MustCompile(`\blive_\d+_[A-Za-z0-9]+`)
	youtube  = regexp.MustCompile(`\b[a-z0-9]{4}(?:-[a-z0-9]{4}){3,4}\b`)
	random   = regexp.MustCompile(`[A-Za-z0-9]{20,}`)
	address  = regexp.MustCompile(`[0-9A-Fa-f:.]{3,}`)
)

// common は、ありふれていて個人を示さない名前。パスの外でも伏せると、必要な文字まで消える。
var common = []string{"admin", "administrator", "default", "desktop", "home", "obs", "owner", "public", "stream", "user", "users", "windows"}

const maxName = 256 // ユーザー名とみなす長さ(バイト)

// Redactor は、ログから見つけたユーザー名も伏せる。
type Redactor struct{ names []*regexp.Regexp }

// New は、ログの中のパスからユーザー名を集める。
func New(logs ...[]byte) *Redactor {
	seen := map[string]bool{}
	for _, log := range logs {
		for i := range log {
			if raw := nameAt(log[i:]); raw != nil {
				name := strings.ToLower(strings.ToValidUTF8(string(raw), ""))
				if (len(name) >= 3 || !isASCII(name)) && !slices.Contains(common, name) {
					seen[name] = true
				}
			}
		}
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	// 長い名前から順に置き換える。短い名前が長い名前の一部のことがあるため。
	slices.SortFunc(names, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	r := &Redactor{}
	for _, n := range names {
		r.names = append(r.names, regexp.MustCompile(`(?i)`+regexp.QuoteMeta(n)))
	}
	return r
}

// nameAt は、s が「\\Users\\名前\\」の形で始まれば、名前を返す。大きなログの全部の位置で呼ぶので、正規表現を使わない。
func nameAt(s []byte) []byte {
	if s[0] != '\\' && s[0] != '/' {
		return nil
	}
	for _, dir := range []string{"users", "home"} {
		if len(s) <= len(dir)+1 || !strings.EqualFold(string(s[1:len(dir)+1]), dir) {
			continue
		}
		rest := s[len(dir)+1:]
		name := bytes.TrimLeft(rest, `\/`)
		end := bytes.IndexAny(name[:min(len(name), maxName)], "\\/:*?\"<>|\r\n\t")
		if len(name) == len(rest) || end <= 0 || name[end] != '\\' && name[end] != '/' {
			return nil // 区切りがないと、どこまでが名前か分からない
		}
		return name[:end]
	}
	return nil
}

// String は、個人情報を伏せ、画面を乱す制御文字を除く。
func (r *Redactor) String(s string) string {
	s = strings.Map(func(c rune) rune {
		bidi := '\u202a' <= c && c <= '\u202e' || '\u2066' <= c && c <= '\u2069' || c == '\u200e' || c == '\u200f'
		if c != '\t' && unicode.IsControl(c) || bidi {
			return '\ufffd'
		}
		return c
	}, s)
	s = homePath.ReplaceAllString(s, "${1}"+User)
	s = login.ReplaceAllString(s, "${1}"+Login+"@")
	s = mail.ReplaceAllString(s, Mail)
	s = rtmp.ReplaceAllString(s, "${1}"+Key)
	s = secret.ReplaceAllString(s, "${1}${2}"+Key)
	s = twitch.ReplaceAllString(s, Key)
	s = youtube.ReplaceAllString(s, Key)
	s = random.ReplaceAllStringFunc(s, func(t string) string {
		if strings.ContainsAny(t, "0123456789") && strings.ContainsFunc(t, unicode.IsLetter) {
			return Key
		}
		return t
	})
	s = replaceWords(address, s, func(t string) (string, bool) {
		core := strings.TrimRight(t, ".")
		if !strings.HasSuffix(core, "::") {
			core = strings.TrimRight(core, ":.")
		}
		tail := t[len(core):]
		if host, port, ok := strings.Cut(core, ":"); ok && strings.Count(core, ":") == 1 {
			core, tail = host, ":"+port+tail // 192.0.2.1:1935
		}
		a, err := netip.ParseAddr(core)
		if err != nil || a.Is6() && a.IsUnspecified() {
			return "", false
		}
		return IP + tail, true
	})
	for _, n := range r.names {
		s = replaceWords(n, s, func(string) (string, bool) { return User, true })
	}
	return s
}

// replaceWords は、英数字の語の途中を除いて置き換える。
func replaceWords(re *regexp.Regexp, s string, f func(string) (string, bool)) string {
	var b strings.Builder
	last := 0
	for _, m := range re.FindAllStringIndex(s, -1) {
		if m[0] > 0 && isWord(s[m[0]-1]) && isWord(s[m[0]]) || m[1] < len(s) && isWord(s[m[1]]) && isWord(s[m[1]-1]) {
			continue
		}
		if to, ok := f(s[m[0]:m[1]]); ok {
			b.WriteString(s[last:m[0]])
			b.WriteString(to)
			last = m[1]
		}
	}
	b.WriteString(s[last:])
	return b.String()
}

func isWord(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

func isASCII(s string) bool {
	return !strings.ContainsFunc(s, func(c rune) bool { return c > unicode.MaxASCII })
}
