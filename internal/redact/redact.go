// Package redact は、表示する文字列から個人情報を伏せる(R7.3)。
package redact

import (
	"bytes"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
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
	mail     = regexp.MustCompile(`[\p{L}\p{N}._%+\-]+(?:@|＠|%40)(?:[\p{L}\p{N}\-]+(?:\.[\p{L}\p{N}\-]+)+|localhost\b)`)
	rtmp     = regexp.MustCompile(`(?i)(\brtmp[a-z]*://[^/\s'"]+/)[^'"\r\n]+`)
	bearer   = regexp.MustCompile(`(?i)\b(bearer\s+)[A-Za-z0-9._~+/=\-]+`)

	// 項目名の前には api_ や client_ のような語が付くことがある。
	secret = regexp.MustCompile(`(?i)((?:\b(?:[a-z0-9]+[_\-])*(?:(?:stream|api|access|auth|private)?[ _\-]?key|streamid|passphrase|password|passwd|pwd|(?:access|auth)?token|secret|signature)|パスワード|合言葉|(?:配信|ストリーム)キー)\s*[=:：]\s*|\b(?:pass|sig)=)` +
		`("[^"]*"|'[^']*'|[!-%(-~]+)`)
	twitch   = regexp.MustCompile(`(?i)\blive_\d+_[a-z0-9]+`)
	facebook = regexp.MustCompile(`\bFB-\d+-\d+-[A-Za-z0-9_\-]+`)
	youtube  = regexp.MustCompile(`(?i)\b[a-z0-9]{4}(?:-[a-z0-9]{4}){3,4}\b`)
	random   = regexp.MustCompile(`[A-Za-z0-9]{20,}`)
	// 単語をつないだ名前。乱数がこの形になることは、ほとんどない。
	wordy = regexp.MustCompile(`^[a-z]*(?:[A-Z][a-z]{2,}|[A-Z]{2,4})*(?:\d{1,4}(?:[A-Z][a-z]{2,}|[A-Z]{2,4})*)?$`)

	ipv4    = regexp.MustCompile(`\d{1,3}(?:\.\d{1,3}){3}`)
	ipv6    = regexp.MustCompile(`[0-9A-Fa-f:]*:[0-9A-Fa-f.]*:[0-9A-Fa-f:.]*`)
	version = regexp.MustCompile(`(?i)(?:version|ver\.?)[\s:]*$`)
)

// common は、個人を示さない名前と、伏せると診断に必要な文字まで消える語。パスの外では伏せない。
var common = strings.Fields(`admin administrator default desktop guest home owner public root test user users
	obs game capture source video audio scene image browser window windows monitor display filter camera mic output input
	record recording stream streaming live media text color
	nvidia amd intel microsoft apple ubuntu debian fedora arch linux mac macos`)

const (
	maxName  = 256 // ユーザー名とみなす長さ(バイト)
	maxNames = 100 // 集める名前の数。ふつうは1つか2つ
)

// Redactor は、ログから見つけたユーザー名も伏せる。
type Redactor struct {
	names        *regexp.Regexp // なければ nil
	TooManyNames bool           // 集めきれなかった名前がある
}

// New は、ログやファイル名の中のパスからユーザー名を集める。
func New(texts ...[]byte) *Redactor {
	r := &Redactor{}
	var names []string
collect:
	for _, text := range texts {
		for i := range text {
			raw := nameAt(text[i:])
			if raw == nil {
				continue
			}
			name := strings.ToLower(strings.ToValidUTF8(string(raw), ""))
			number := strings.Trim(name, "0123456789") == ""
			if isASCII(name) && len(name) < 3 || number || slices.Contains(common, name) || slices.Contains(names, name) || inURL(text[:i]) {
				continue
			}
			if len(names) == maxNames {
				r.TooManyNames = true
				break collect
			}
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return r
	}
	// 長い名前を先に試す。短い名前が長い名前の一部のことがあるため。
	slices.SortFunc(names, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	for i, n := range names {
		names[i] = regexp.QuoteMeta(n)
	}
	r.names = regexp.MustCompile(`(?i)` + strings.Join(names, "|"))
	return r
}

// nameAt は、s が「\Users\名前」の形で始まれば、名前を返す。大きなログの全部の位置で呼ぶので、正規表現を使わない。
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
		if len(name) == len(rest) {
			return nil
		}
		name = name[:min(len(name), maxName)]
		end := bytes.IndexAny(name, "\\/:*?\"<>|\r\n\t")
		if end < 0 {
			end = len(name)
		}
		if end == len(name) || name[end] != '\\' && name[end] != '/' {
			// パスがここで終わっている。引用符があれば、そこまでが名前。
			if q := bytes.IndexByte(name[:end], '\''); q >= 0 {
				end = q
			}
		}
		if end == 0 {
			return nil
		}
		return name[:end]
	}
	return nil
}

// inURL は、直前が「https://example.com」のような、パスではないアドレスかを返す。
func inURL(before []byte) bool {
	before = before[max(0, len(before)-maxName):]
	before = before[bytes.LastIndexAny(before, " \t\r\n'\"")+1:]
	i := bytes.LastIndex(before, []byte("://"))
	return i >= 0 && !bytes.HasSuffix(bytes.ToLower(before[:i]), []byte("file"))
}

// Value は、設定の値を伏せる。値だけでは鍵かどうか分からないので、項目名とつないで調べる。
func (r *Redactor) Value(key, value string) string {
	if key == "" || value == "" {
		return r.String(value)
	}
	key += ": "
	if v, ok := strings.CutPrefix(r.String(key+value), key); ok {
		return v
	}
	return r.String(value)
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
	s = bearer.ReplaceAllString(s, "${1}"+Key)
	s = secret.ReplaceAllString(s, "${1}"+Key)
	s = twitch.ReplaceAllString(s, Key)
	s = facebook.ReplaceAllString(s, Key)
	s = youtube.ReplaceAllStringFunc(s, func(t string) string {
		if !strings.ContainsAny(t, "0123456789") {
			return t // main-game-left-side のような名前
		}
		return Key
	})
	s = random.ReplaceAllStringFunc(s, func(t string) string {
		if wordy.MatchString(t) || strings.Trim(t, "0123456789") == "" {
			return t
		}
		return Key
	})
	s = hideAddresses(s)
	if r.names != nil {
		s = replace(r.names, s, func(before, t, after string) string {
			if wordInside(before, t, after) {
				return t
			}
			return User
		})
	}
	return s
}

func hideAddresses(s string) string {
	s = replace(ipv4, s, func(before, t, after string) string {
		// 前後に数字が続くものと、「Version: 31.0.101.200」は版とみなす。
		if endsWith(before, isDigit) || strings.HasSuffix(before, ".") && len(before) > 1 && isDigit(before[len(before)-2]) ||
			startsWith(after, isDigit) || len(after) > 1 && after[0] == '.' && isDigit(after[1]) || version.MatchString(before[max(0, len(before)-20):]) {
			return t
		}
		for part := range strings.SplitSeq(t, ".") {
			if n, err := strconv.Atoi(part); err != nil || n > 255 {
				return t
			}
		}
		return IP
	})
	return replace(ipv6, s, func(before, t, after string) string {
		if !strings.ContainsAny(t, "0123456789") || startsWith(after, isWord) {
			return t // 20:00 のような時刻は、下の ParseAddr で外れる
		}
		core := strings.TrimRight(t, ".")
		if !strings.HasSuffix(core, "::") {
			core = strings.TrimRight(core, ":.")
		}
		// 「addr:2001:db8::1」のように、前の語や : まで含んでいることがある。1つずつ外して試す。
		for start := 0; start < len(core); {
			if start > 0 || !endsWith(before, isWord) {
				if a, err := netip.ParseAddr(core[start:]); err == nil && a.Is6() && !a.IsUnspecified() {
					return t[:start] + IP + t[len(core):]
				}
			}
			i := strings.IndexByte(core[start:], ':')
			if i < 0 {
				break
			}
			start += i + 1
		}
		return t
	})
}

// replace は、見つけた文字列を、前後の文字を見て置き換える。
func replace(re *regexp.Regexp, s string, f func(before, t, after string) string) string {
	at := re.FindAllStringIndex(s, -1)
	if at == nil {
		return s
	}
	var b strings.Builder
	last := 0
	for _, m := range at {
		b.WriteString(s[last:m[0]])
		b.WriteString(f(s[:m[0]], s[m[0]:m[1]], s[m[1]:]))
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// wordInside は、t が英数字の長い語の一部かを返す。
func wordInside(before, t, after string) bool {
	return endsWith(before, isWord) && isWord(t[0]) || startsWith(after, isWord) && isWord(t[len(t)-1])
}

func startsWith(s string, is func(byte) bool) bool { return s != "" && is(s[0]) }
func endsWith(s string, is func(byte) bool) bool   { return s != "" && is(s[len(s)-1]) }

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

func isWord(c byte) bool {
	return isDigit(c) || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

func isASCII(s string) bool {
	return !strings.ContainsFunc(s, func(c rune) bool { return c > unicode.MaxASCII })
}
