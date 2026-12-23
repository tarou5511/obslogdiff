package obslog

import (
	"bytes"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// visibilitySince は、素材の表示・非表示をログに書き始めたOBSの版(R2.7)。
const visibilitySince = 33

// maxLine は、1行から使う長さの上限。異常に長い行でメモリと時間を使いすぎないようにする。
const maxLine = 64 << 10

// Read は、上限を確かめながら全体をメモリに読む。ディスクには書かない(R7.2)。
func Read(r io.Reader) ([]byte, error) {
	// LimitReader は上限で黙って切るので、1バイト多く読んで超えたかを判定する。
	b, err := io.ReadAll(io.LimitReader(r, MaxSize+1))
	if err != nil {
		return nil, fmt.Errorf("read log: %w", err)
	}
	if len(b) > MaxSize {
		return nil, ErrTooLarge
	}
	return b, nil
}

// Parse は、ログの内容を読み取る。
func Parse(data []byte) (*Log, error) {
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	p := newParser()
	p.lastStop = lastStop(data)
	line := 0
	for len(data) > 0 {
		var raw []byte
		raw, data, _ = bytes.Cut(data, []byte{'\n'})
		line++
		raw = bytes.TrimSuffix(raw, []byte{'\r'})
		if len(raw) > maxLine {
			raw = raw[:maxLine]
		}
		msg, ok := cutTime(raw)
		if !ok {
			continue // OBSの行には必ず時刻が付く
		}
		p.line(strings.ToValidUTF8(string(msg), "\ufffd"), Evidence{line, strings.ToValidUTF8(string(raw), "\ufffd")})
	}
	if !p.recognized {
		return nil, ErrNotOBSLog
	}
	log := p.finish(line)
	if p.tooComplex {
		return nil, ErrTooComplex
	}
	return log, nil
}

// lastStop は、配信・録画が最後に終わった行の番号を返す。設定を写すのを、この1回だけにするため。
func lastStop(data []byte) int {
	for end := len(data); ; {
		end = bytes.LastIndex(data[:end], []byte("': stopping"))
		if end < 0 {
			return 0
		}
		tail := bytes.TrimPrefix(data[end+len("': stopping"):], []byte{'\r'})
		if len(tail) > 0 && tail[0] != '\n' {
			continue // 行の途中。行の先頭を探す前に外さないと、長い1行で遅くなる
		}
		start := bytes.LastIndexByte(data[:end], '\n') + 1
		msg, ok := cutTime(data[start:end])
		name, isOutput := bytes.CutPrefix(msg, []byte("Output '"))
		if ok && isOutput && end-start < maxLine && outputRole(string(name)) != otherRole {
			return bytes.Count(data[:start], []byte{'\n'}) + 1
		}
	}
}

// cutTime は、行の先頭の「時:分:秒.ミリ秒: 」を外す。
func cutTime(b []byte) ([]byte, bool) {
	const layout = "00:00:00"
	if len(b) < len(layout)+1 {
		return nil, false
	}
	for i := range len(layout) {
		if layout[i] == ':' && b[i] != ':' || layout[i] == '0' && !isDigit(b[i]) {
			return nil, false
		}
	}
	b = b[len(layout):]
	if b[0] == '.' {
		b = b[1:]
		for len(b) > 0 && isDigit(b[0]) {
			b = b[1:]
		}
	}
	if rest, ok := bytes.CutPrefix(b, []byte(": ")); ok {
		return rest, true
	}
	return nil, len(b) == 1 && b[0] == ':'
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

const maxDepth = 16 // 素材の入れ子の深さ。省略の後にだけ使う

type block int

const (
	noBlock block = iota
	videoBlock
	audioBlock
	encoderBlock
	adapterBlock
	pluginBlock
	sceneBlock
)

// role は、出力の役割。
type role int

const (
	otherRole role = iota // 仮想カメラ、リプレイバッファなど
	streamRole
	recordRole
)

func (r role) String() string {
	return [...]string{"その他の出力", "配信", "録画"}[r]
}

func outputRole(name string) role {
	switch {
	case strings.Contains(name, "stream"), strings.HasPrefix(name, "rtmp multitrack"):
		return streamRole
	case strings.Contains(name, "file_output"), strings.Contains(name, "ffmpeg_output"), strings.Contains(name, "multitrack"):
		return recordRole
	}
	return otherRole
}

type adapter struct {
	name   string
	driver Value[string]
}

// sceneItem は、シーンかグループに置かれた素材。
type sceneItem struct {
	container string
	number    int // OBSが付けた番号。操作の行で初めて分かる。0は不明
	Source
}

type filterKey struct{ parent, name string }

const (
	maxEntries = 10_000     // 素材、フィルター、プラグイン、エンコーダーの設定の合計(R1.5)
	maxWork    = 20_000_000 // 一覧を調べ直す回数の合計。時間で区切ると、PCの速さで結果が変わる(R5.2)
	maxShown   = 10         // 「不明」の根拠として見せる行の数
)

type parser struct {
	work       int // 一覧を調べ直した回数
	tooComplex bool

	recognized bool
	block      block

	cfg      Config
	kernel   Value[string]
	macOS    bool
	adapters map[int]*adapter
	adapter  *adapter
	plugins  map[string]Plugin
	encoders map[string]*Encoder
	encoder  *Encoder

	scenes  map[string]bool
	parents []string // 深さごとの素材の名前。0はシーン。省略で分からなければ空
	items   []sceneItem
	filters map[filterKey]Filter

	lastStop int     // 配信・録画が最後に終わった行。なければ0
	saved    *Config // その時点の設定(R2.4)

	sessions  []*session        // 終わった配信・録画
	encodings []sample          // エンコードの遅れの行
	open      map[role]Evidence // 始まったまま終わっていない配信・録画
	seen      map[role]bool     // 記録がある役割
	count     map[role]int      // 終わった回の数
	idle      bool              // 配信・録画がすべて終わっているか
	encoded   int               // 前の「Video stopped」までに終わった回の数
	tail      *session          // 最後の行が終わりの行なら、その回
}

// session は、配信か録画の1回分。再接続でも区切られる。
type session struct {
	role      role
	name      string
	where     string
	start     Evidence
	total     *Evidence // 「Total …」の行。症状の行がないときの根拠(R3.7)
	frames    int       // 描こうとした数。-1は不明
	fps       float64
	lag, drop *sample
	// 続きが切れているか、症状の行があるはずなのにないもの(R3.8)
	cut, lagMissing, dropMissing bool
}

// sample は、1つの回の1つの症状の値。
type sample struct {
	rate     Permille
	readable bool
	short    bool // 1分に満たない(R3.2)
	where    string
	ev       Evidence
}

func newParser() *parser {
	return &parser{
		adapters: map[int]*adapter{},
		plugins:  map[string]Plugin{},
		encoders: map[string]*Encoder{},
		filters:  map[filterKey]Filter{},
		scenes:   map[string]bool{},
		open:     map[role]Evidence{},
		seen:     map[role]bool{},
		count:    map[role]int{},
	}
}

// spend は、一覧の全体を調べる前に呼ぶ。上限を超えていれば false を返し、呼んだ側は何もしない。
func (p *parser) spend(n int) bool {
	p.work += n
	p.tooComplex = p.tooComplex || p.work > maxWork
	return !p.tooComplex
}

func known[T any](v T, ev ...Evidence) Value[T] { return Value[T]{V: v, Known: true, Evidence: ev} }

var (
	obsVersion    = regexp.MustCompile(`^OBS (\d+\.\d+\S* \(.*\))$`)
	encoderHeader = regexp.MustCompile(`^\[([^\]']+): '(.*)'\] (settings:|preset: |profile: |tune: )(.*)$`)
	sourceVersion = regexp.MustCompile(`_v\d+$`)
	adapterIndex  = regexp.MustCompile(`^(.*) \((\d+)\)$`)
)

func (p *parser) line(msg string, ev Evidence) {
	if msg == "" || p.tooComplex {
		return
	}
	p.tail = nil
	p.tooComplex = len(p.items)+len(p.filters)+len(p.plugins) > maxEntries
	if p.continueBlock(msg, ev) {
		return
	}
	switch msg[0] {
	case 'O':
		if m := obsVersion.FindStringSubmatch(msg); m != nil {
			p.recognized = true
			p.cfg.OBSVersion = known(m[1], ev)
			major, _, _ := strings.Cut(m[1], ".")
			n, err := strconv.Atoi(major)
			p.cfg.VisibilityKnown = err == nil && n >= visibilitySince
		} else if rest, ok := strings.CutPrefix(msg, "OS Name: "); ok {
			p.macOS = rest == "macOS"
		} else if rest, ok := strings.CutPrefix(msg, "OS Version: "); ok && p.macOS {
			p.cfg.OS = known("macOS "+rest, ev)
		} else if rest, ok := strings.CutPrefix(msg, "Output '"); ok {
			p.output(rest, ev)
		}
	case 'C':
		if rest, ok := strings.CutPrefix(msg, "CPU Name: "); ok {
			p.cfg.CPU = known(strings.TrimSpace(rest), ev)
		}
	case 'P':
		if rest, ok := strings.CutPrefix(msg, "Physical Memory: "); ok {
			// 空きメモリは毎回変わるので、総量だけを使う(R4.2)。
			mb, _, found := strings.Cut(rest, "MB Total")
			if n, err := strconv.Atoi(mb); found && err == nil && n > 0 {
				p.cfg.MemoryMB = known(n, ev)
			}
		}
	case 'W':
		if rest, ok := strings.CutPrefix(msg, "Windows Version: "); ok {
			p.cfg.OS = known("Windows "+rest, ev)
		}
	case 'K':
		if rest, ok := strings.CutPrefix(msg, "Kernel Version: "); ok {
			p.kernel = known(rest, ev)
		}
	case 'D':
		if rest, ok := strings.CutPrefix(msg, "Distribution: "); ok {
			p.cfg.OS = known(rest, ev)
		}
	case 'A':
		if strings.HasPrefix(msg, "Available Video Adapters:") {
			p.block = adapterBlock
		}
	case 'L':
		p.loading(msg, ev)
	case 'V':
		if strings.HasPrefix(msg, "Video stopped, number of skipped frames due to encoding lag: ") {
			// リプレイバッファや仮想カメラだけの値は数えない(R3.2)。
			active := len(p.sessions) > p.encoded || len(p.open) > 0
			p.encoded = len(p.sessions)
			if !active {
				return
			}
			rate, ok := percent(msg)
			p.encodings = append(p.encodings, sample{rate, ok, isShort(totalFrames(msg), p.fps()), clock(ev) + "に終わった配信・録画", ev})
		}
	case 'v':
		if msg == "video settings reset:" {
			p.recognized, p.block, p.cfg.Video = true, videoBlock, Video{}
		}
	case 'a':
		if msg == "audio settings reset:" {
			p.recognized, p.block, p.cfg.Audio = true, audioBlock, Audio{}
		}
	case '[':
		p.encoderLine(msg, ev)
	case '=':
		p.separator(msg, ev)
	case 'U', 'S':
		p.userAction(msg, ev)
	case ' ':
		if strings.TrimSpace(msg) == "Loaded Modules:" {
			p.recognized, p.block = true, pluginBlock
			clear(p.plugins)
			p.cfg.Plugins = Value[[]Plugin]{}
		}
	}
}

// continueBlock は、続きの行なら読んで true を返す。続きでなければ、かたまりを閉じる。
func (p *parser) continueBlock(msg string, ev Evidence) bool {
	omitted := strings.HasPrefix(msg, "Last log entry repeated for ")
	switch p.block {
	case noBlock:
		return false
	case pluginBlock:
		if omitted {
			p.cfg.Plugins.Partial = true
			return true
		}
		if name, ok := strings.CutPrefix(msg, "    "); ok {
			p.plugins[name] = Plugin{name, ev}
			return true
		}
		if msg[0] != '-' {
			return false // 別の処理の行が割り込んだ
		}
		p.cfg.Plugins.Known = true
	case sceneBlock:
		if omitted {
			p.cfg.Sources.Partial, p.cfg.Filters.Partial = true, true
			// 省略された素材の名前は分からない。直前の素材にフィルターを付けない(R2.6)。
			if len(p.parents) > 0 {
				p.parents = append(p.parents[:1], make([]string, maxDepth)...)
			}
			return true
		}
		if !strings.HasPrefix(msg, "-----") {
			p.sceneLine(msg, ev)
			// 別の処理の行が割り込むことがあるので、終わりの線まで続ける。
			return strings.HasPrefix(strings.TrimLeft(msg, " "), "- ")
		}
		p.cfg.Sources.Known, p.cfg.Filters.Known = true, true
	default:
		if msg[0] == '\t' {
			p.setting(msg, ev)
			return true
		}
	}
	p.block = noBlock
	return false
}

func (p *parser) setting(msg string, ev Evidence) {
	key, val, ok := strings.Cut(strings.TrimSpace(msg), ":")
	if !ok {
		return
	}
	key, val = strings.ToLower(key), strings.TrimSpace(val)
	switch p.block {
	case videoBlock:
		v := &p.cfg.Video
		switch key {
		case "base resolution":
			v.Base = resolution(val, ev)
		case "output resolution":
			v.Output = resolution(val, ev)
		case "fps":
			if a, b, ok := pair(val, "/"); ok {
				v.FPS = known(Ratio{a, b}, ev)
			}
		case "downscale filter":
			v.Downscale = known(val, ev)
		case "format":
			v.Format = known(val, ev)
		case "yuv mode":
			v.Color = known(val, ev)
		}
	case audioBlock:
		switch key {
		case "samples per sec":
			p.cfg.Audio.SampleRate = known(val, ev)
		case "speakers":
			p.cfg.Audio.Speakers = known(val, ev)
		}
	case encoderBlock:
		p.encoder.Settings[key] = Setting{val, ev}
	case adapterBlock:
		if n, ok := strings.CutPrefix(key, "adapter "); ok {
			if i, err := strconv.Atoi(n); err == nil {
				p.adapter = &adapter{name: val}
				p.adapters[i] = p.adapter
			}
		} else if key == "driver version" && p.adapter != nil && !strings.HasPrefix(val, "Unknown") {
			p.adapter.driver = known(val, ev)
		}
	}
}

func (p *parser) loading(msg string, ev Evidence) {
	if msg == "Loaded scenes:" {
		p.recognized, p.block = true, sceneBlock
		p.parents, p.items = nil, nil
		clear(p.scenes)
		clear(p.filters)
		p.cfg.Sources, p.cfg.Filters = Value[[]Source]{}, Value[[]Filter]{}
		return
	}
	if name, ok := strings.CutPrefix(msg, "Loading up D3D11 on adapter "); ok {
		p.cfg.GPUDriver = Value[string]{}
		if m := adapterIndex.FindStringSubmatch(name); m != nil {
			name = m[1]
			i, err := strconv.Atoi(m[2])
			if a := p.adapters[i]; err == nil && a != nil && a.name == name {
				p.cfg.GPUDriver = a.driver
			}
		}
		p.cfg.GPU = known(name, ev)
	} else if name, ok := strings.CutPrefix(msg, "Loading up OpenGL on adapter "); ok {
		p.cfg.GPU, p.cfg.GPUDriver = known(name, ev), Value[string]{}
	}
}

func (p *parser) encoderLine(msg string, ev Evidence) {
	m := encoderHeader.FindStringSubmatch(msg)
	if m == nil {
		return
	}
	typ, name, key, val := m[1], m[2], strings.TrimSuffix(strings.TrimSpace(m[3]), ":"), m[4]
	if p.idle { // 前の回だけで使った設定を、同時に使っていると扱わない(R2.4)
		p.idle = false
		clear(p.encoders)
	}
	e := p.encoders[name]
	// 前回の配信で使った設定が残らないように、新しい設定が始まったら作り直す。
	if _, finished := p.finishedEncoder(e); e == nil || e.Type != typ || finished {
		e = &Encoder{Name: name, Type: typ, Settings: map[string]Setting{}, Evidence: ev}
		p.encoders[name] = e
	}
	if key == "settings" {
		e.Evidence = ev
		e.Settings[settingsSeen] = Setting{Evidence: ev}
		p.block, p.encoder = encoderBlock, e
		return
	}
	e.Settings[key] = Setting{val, ev}
}

// settingsSeen は、設定の一覧まで読んだ印。結果からは除く。
const settingsSeen = "\x00settings"

func (p *parser) finishedEncoder(e *Encoder) (Setting, bool) {
	if e == nil {
		return Setting{}, false
	}
	s, ok := e.Settings[settingsSeen]
	return s, ok
}

func (p *parser) separator(msg string, ev Evidence) {
	title, ok := strings.CutPrefix(msg, "==== ")
	if !ok {
		return
	}
	var r role
	switch {
	case strings.HasPrefix(title, "Streaming S"):
		r = streamRole
	case strings.HasPrefix(title, "Recording S"):
		r = recordRole
	case strings.HasPrefix(title, "Replay Buffer S"), strings.HasPrefix(title, "Virtual Camera S"):
		p.recognized = true
		if strings.Contains(title, " Start ") && len(p.open) == 0 {
			p.encoded = len(p.sessions) // ここからの「Video stopped」は、配信・録画のものではない
		}
		return // 症状では数えない(R3.2)
	default:
		return
	}
	p.recognized, p.seen[r] = true, true
	if strings.Contains(title, " Start ") {
		p.open[r], p.idle = ev, false
	} else if strings.Contains(title, " Stop ") {
		delete(p.open, r)
	}
}

// output は、「Output '名前': …」の名前以降を読む。
func (p *parser) output(rest string, ev Evidence) {
	i := strings.LastIndex(rest, "': ")
	if i < 0 {
		return
	}
	name, what := rest[:i], rest[i+3:]
	stopping := what == "stopping"
	p.recognized = p.recognized || stopping
	r := outputRole(name)
	if r == otherRole {
		return
	}
	switch {
	case stopping:
		delete(p.open, r)
		p.idle = len(p.open) == 0
		p.tail = p.begin(r, name, ev)
		if ev.Line == p.lastStop {
			p.saved = p.snapshot()
		}
	case strings.HasPrefix(what, "Reconnecting in "):
		// 再接続のたびに stopping が出るので、まだ終わっていない(R3.11)。
		p.seen[r], p.open[r], p.idle = true, ev, false
	case strings.HasPrefix(what, "Total frames output: "):
		s := p.find(r, name, ev)
		if s.total == nil {
			s.total = &ev
		}
		_, s.dropMissing = attempted(what)
		p.tail = s
	case strings.HasPrefix(what, "Total drawn frames: "):
		s := p.find(r, name, ev)
		s.total, s.frames = &ev, leadingInt(strings.TrimPrefix(what, "Total drawn frames: "))
		if n, ok := attempted(what); ok { // 遅れがひどい回ほど描けた数が減るので、試みた数で長さを測る
			s.frames, s.lagMissing = n, true
		}
		p.tail = s
	case strings.HasPrefix(what, "Number of lagged frames due to rendering lag"):
		rate, ok := percent(what)
		p.tail = p.find(r, name, ev)
		p.tail.lag = &sample{rate: rate, readable: ok, ev: ev}
	case strings.HasPrefix(what, "Number of dropped frames due to insufficient bandwidth"):
		rate, ok := percent(what)
		p.tail = p.find(r, name, ev)
		p.tail.drop = &sample{rate: rate, readable: ok, ev: ev}
	}
}

func (p *parser) begin(r role, name string, ev Evidence) *session {
	p.count[r]++
	n := p.count[r]
	s := &session{role: r, name: name, start: ev, frames: -1, fps: p.fps(), where: fmt.Sprintf("%sの%d回目(%s、%sに終了)", r, n, name, clock(ev))}
	p.sessions = append(p.sessions, s)
	p.seen[r] = true
	return s
}

// find は、直前に終わった同じ名前の出力を返す。ログが途中から始まっていれば新しく作る。
func (p *parser) find(r role, name string, ev Evidence) *session {
	for _, s := range slices.Backward(p.sessions) {
		if !p.spend(1) {
			break
		}
		if s.name == name {
			return s
		}
	}
	return p.begin(r, name, ev)
}

func (p *parser) fps() float64 {
	if f := p.cfg.Video.FPS; f.Known {
		return float64(f.V.Num) / float64(f.V.Den)
	}
	return 60
}

// attempted は、「N (M attempted)」の M を読む。
func attempted(s string) (int, bool) {
	s, ok := strings.CutSuffix(s, " attempted)")
	if !ok {
		return 0, false
	}
	n := leadingInt(s[strings.LastIndexByte(s, '(')+1:])
	return n, n >= 0
}

// isShort は、1分に満たない回かを返す。長さが分からなければ(負の値)短いとはみなさない。
func isShort(frames int, fps float64) bool { return frames >= 0 && float64(frames) < 60*fps }

func (p *parser) sceneLine(msg string, ev Evidence) {
	item := strings.TrimLeft(msg, " ")
	depth := (len(msg) - len(item)) / 4
	if name, ok := strings.CutPrefix(item, "- scene '"); ok && depth == 0 {
		if name, ok = strings.CutSuffix(name, "':"); ok {
			p.scenes[name] = true
			p.parents = []string{name}
		}
		return
	}
	if len(p.parents) == 0 || depth == 0 {
		return
	}
	item, disabled := strings.CutSuffix(item, " (disabled)")
	if rest, ok := strings.CutPrefix(item, "- source: '"); ok {
		if name, id, ok := nameAndID(rest); ok {
			depth = min(depth, len(p.parents))
			p.items = append(p.items, sceneItem{container: p.parents[depth-1], Source: Source{name, id, !disabled, ev}})
			p.parents = append(p.parents[:depth], name)
		}
	} else if rest, ok := strings.CutPrefix(item, "- filter: '"); ok {
		if name, id, ok := nameAndID(rest); ok {
			if parent := p.parents[min(depth, len(p.parents))-1]; parent != "" {
				p.filters[filterKey{parent, name}] = Filter{parent, name, id, !disabled, ev}
			}
		}
	}
}

// nameAndID は「名前' (種類)」を分ける。名前に ' や括弧が入ることがあるので、後ろから探す。
func nameAndID(s string) (name, id string, ok bool) {
	s, ok = strings.CutSuffix(s, ")")
	i := strings.LastIndex(s, "' (")
	if !ok || i < 0 {
		return "", "", false
	}
	return s[:i], sourceVersion.ReplaceAllString(s[i+3:], ""), true
}

// userAction は、起動中の構成の変更を反映する(R2.5)。
func (p *parser) userAction(msg string, ev Evidence) {
	// between は、「prefix 前半 sep 後半'」を前半と後半に分ける。名前に記号が入ることがあるので、sep は後ろから探す。
	between := func(prefix, sep string) (a, b string, ok bool) {
		rest, ok1 := strings.CutPrefix(msg, prefix)
		rest, ok2 := strings.CutSuffix(rest, "'")
		i := strings.LastIndex(rest, sep)
		if !ok1 || !ok2 || i < 0 {
			return "", "", false
		}
		return rest[:i], rest[i+len(sep):], true
	}
	if a, scene, ok := between("User added source '", " to scene '"); ok {
		if name, id, ok := nameAndID(a); ok {
			p.items = append(p.items, sceneItem{container: scene, Source: Source{name, id, true, ev}})
		}
	} else if a, scene, ok := between("User Removed source '", " from scene '"); ok {
		if name, _, ok := nameAndID(a); ok {
			// 同じ素材が2つあっても、どちらを消したかは記録されない。隠れているほうから消す。
			at := p.itemsNamed(scene, name)
			if i := slices.IndexFunc(at, func(i int) bool { return !p.items[i].Enabled }); i >= 0 {
				at = at[i:]
			}
			if len(at) > 0 {
				p.items = slices.Delete(p.items, at[0], at[0]+1)
				p.dropOrphans()
			}
		}
	} else if scene, ok := strings.CutPrefix(msg, "User added scene '"); ok {
		p.scenes[strings.TrimSuffix(scene, "'")] = true
	} else if scene, ok := strings.CutPrefix(msg, "User Removed scene '"); ok {
		delete(p.scenes, strings.TrimSuffix(scene, "'"))
		p.dropOrphans()
	} else if a, parent, ok := between("User added filter '", " to source '"); ok {
		if name, id, ok := nameAndID(a); ok && p.listed(parent) {
			p.filters[filterKey{parent, name}] = Filter{parent, name, id, true, ev}
		}
	} else if a, parent, ok := between("User duplicated filter '", "' to source '"); ok {
		if i := strings.LastIndex(a, " from '"); i >= 0 {
			if name, id, ok := nameAndID(a[:i]); ok && p.listed(parent) {
				p.filters[filterKey{parent, name}] = Filter{parent, name, id, true, ev}
			}
		}
	} else if a, parent, ok := between("User removed filter '", " from source '"); ok {
		if name, _, ok := nameAndID(a); ok {
			delete(p.filters, filterKey{parent, name})
		}
	} else if a, name, ok := between("User renamed filter '", "' to '"); ok {
		if old, parent, ok := cutLast(a, "' on source '"); ok {
			if f, ok := p.filters[filterKey{parent, old}]; ok {
				delete(p.filters, filterKey{parent, old})
				f.Name, f.Evidence = name, ev
				p.filters[filterKey{parent, name}] = f
			}
		}
	} else if old, name, ok := between("Source '", "' renamed to '"); ok {
		p.rename(old, name, ev)
	} else {
		p.visibility(msg, ev)
	}
}

// rename は、素材かシーンの名前の変更を反映する。
func (p *parser) rename(old, name string, ev Evidence) {
	if !p.spend(len(p.items) + len(p.filters)) {
		return
	}
	if p.scenes[old] {
		delete(p.scenes, old)
		p.scenes[name] = true
	}
	for i := range p.items {
		if p.items[i].container == old {
			p.items[i].container = name
		}
		if p.items[i].Name == old {
			p.items[i].Name, p.items[i].Evidence = name, ev
		}
	}
	for k, f := range p.filters {
		if k.parent == old {
			delete(p.filters, k)
			f.Parent = name
			p.filters[filterKey{name, k.name}] = f
		}
	}
}

func (p *parser) visibility(msg string, ev Evidence) {
	msg = strings.TrimSuffix(msg, " (undo_redo)")
	a, state, ok := cutLast(msg, "' to ")
	if !ok || state != "enabled" && state != "disabled" {
		return
	}
	enabled := state == "enabled"
	if rest, ok := strings.CutPrefix(a, "User set sceneitem '"); ok {
		item, scene, ok := cutLast(rest, " on scene '")
		if name, id, ok2 := nameAndID(item); ok && ok2 {
			if it := p.numbered(scene, name, leadingInt(id), enabled); it != nil {
				it.Enabled, it.Evidence = enabled, ev
			}
		}
	} else if rest, ok := strings.CutPrefix(a, "User set filter '"); ok {
		if name, parent, ok := cutLast(rest, "' on source '"); ok {
			if f, ok := p.filters[filterKey{parent, name}]; ok {
				f.Enabled, f.Evidence = enabled, ev
				p.filters[filterKey{parent, name}] = f
			}
		}
	}
}

// itemsNamed は、シーンに置かれた同じ名前の素材の位置を返す。
func (p *parser) itemsNamed(scene, name string) (at []int) {
	if !p.spend(len(p.items)) {
		return nil
	}
	for i, it := range p.items {
		if it.container == scene && it.Name == name {
			at = append(at, i)
		}
	}
	return at
}

// numbered は、番号の素材を返す。初めて見る番号なら、番号が分かっていない素材に割り当てる。
func (p *parser) numbered(scene, name string, n int, enabled bool) *sceneItem {
	var free *sceneItem
	for _, i := range p.itemsNamed(scene, name) {
		it := &p.items[i]
		if it.number == n {
			return it
		}
		// 切り替わったのだから、今は逆の状態のはず。
		if it.number == 0 && (free == nil || free.Enabled == enabled && it.Enabled != enabled) {
			free = it
		}
	}
	if free != nil {
		free.number = n
	}
	return free
}

// listed は、シーンの一覧にある素材かシーンかを返す。全体の音声機器は一覧に出ないので、比べない。
func (p *parser) listed(name string) bool {
	if !p.spend(len(p.items)) {
		return false
	}
	return p.scenes[name] || slices.ContainsFunc(p.items, func(it sceneItem) bool { return it.Name == name })
}

// dropOrphans は、置き場所がなくなった素材とフィルターを除く。
func (p *parser) dropOrphans() {
	for p.spend(5 * (len(p.items) + len(p.filters) + len(p.scenes))) { // 表を作り直すので、調べるだけより重い
		exists := map[string]bool{}
		for s := range p.scenes {
			exists[s] = true
		}
		for _, it := range p.items {
			exists[it.Name] = true
		}
		n := len(p.items)
		p.items = slices.DeleteFunc(p.items, func(s sceneItem) bool {
			return s.container != "" && !exists[s.container] || s.container == s.Name
		})
		if len(p.items) < n {
			continue // グループが消えると、中の素材も消える
		}
		for k := range p.filters {
			if !exists[k.parent] {
				delete(p.filters, k)
			}
		}
		return
	}
}

func cutLast(s, sep string) (before, after string, ok bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

// snapshot は、今の設定を、後の変更の影響を受けない形で写す。
func (p *parser) snapshot() *Config {
	c := p.cfg
	settings := 0
	for _, e := range p.encoders {
		settings += 1 + len(e.Settings)
	}
	p.tooComplex = p.tooComplex || settings > maxEntries
	if !p.spend(len(p.items) + len(p.filters) + len(p.plugins) + settings) {
		return &c
	}
	if p.kernel.Known && c.OS.Known && !strings.HasPrefix(c.OS.V, "macOS") && !strings.HasPrefix(c.OS.V, "Windows") {
		c.OS = known(c.OS.V+" ("+p.kernel.V+")", slices.Concat(c.OS.Evidence, p.kernel.Evidence)...)
	}
	if c.Plugins.Known {
		c.Plugins.V = make([]Plugin, 0, len(p.plugins))
		for _, v := range p.plugins {
			c.Plugins.V = append(c.Plugins.V, v)
		}
		slices.SortFunc(c.Plugins.V, func(a, b Plugin) int { return strings.Compare(a.File, b.File) })
	}
	if c.Sources.Known {
		c.Scenes = slices.Sorted(maps.Keys(p.scenes))
		byName := map[string]Source{}
		for _, it := range p.items {
			s, dup := byName[it.Name]
			if !dup || it.Enabled && !s.Enabled {
				byName[it.Name] = it.Source
			}
		}
		c.Sources.V = make([]Source, 0, len(byName))
		for _, s := range byName {
			c.Sources.V = append(c.Sources.V, s)
		}
		slices.SortFunc(c.Sources.V, func(a, b Source) int { return strings.Compare(a.Name, b.Name) })

		c.Filters.V = make([]Filter, 0, len(p.filters))
		for _, f := range p.filters {
			c.Filters.V = append(c.Filters.V, f)
		}
		slices.SortFunc(c.Filters.V, func(a, b Filter) int {
			if n := strings.Compare(a.Parent, b.Parent); n != 0 {
				return n
			}
			return strings.Compare(a.Name, b.Name)
		})
	}
	for _, e := range p.encoders {
		if _, ok := p.finishedEncoder(e); !ok {
			continue
		}
		copied := *e
		copied.Settings = make(map[string]Setting, len(e.Settings))
		for k, v := range e.Settings {
			if k != settingsSeen {
				copied.Settings[k] = v
			}
		}
		c.Encoders.Known = true
		c.Encoders.V = append(c.Encoders.V, copied)
	}
	slices.SortFunc(c.Encoders.V, func(a, b Encoder) int { return strings.Compare(a.Name, b.Name) })
	return &c
}

func (p *parser) finish(lines int) *Log {
	if p.saved == nil {
		p.saved = p.snapshot()
	}
	if p.tail != nil {
		p.tail.cut = true
	}
	lag := func(s *session) (*sample, bool) { return s.lag, s.lagMissing }
	drop := func(s *session) (*sample, bool) { return s.drop, s.dropMissing }
	render := p.samples(lag, streamRole, recordRole)
	encode := p.encodings
	if !slices.ContainsFunc(encode, func(s sample) bool { return !s.short }) {
		// 1分以上の回に行がなければ、その回は0.0%。
		encode = append(slices.Clone(encode), p.samples(func(*session) (*sample, bool) { return nil, false }, streamRole, recordRole)...)
	}
	return &Log{
		Config:      *p.saved,
		RenderLag:   p.result(render, streamRole, recordRole),
		EncodeLag:   p.result(encode, streamRole, recordRole),
		NetworkDrop: p.result(p.samples(drop, streamRole), streamRole), // 回線を使うのは配信だけ(R3.5)
		Lines:       lines,
	}
}

// samples は、終わった回ごとの値を集める。症状の行がない回は0.0%とする(R3.7)。
func (p *parser) samples(get func(*session) (v *sample, missing bool), roles ...role) []sample {
	var out []sample
	for _, s := range p.sessions {
		if !slices.Contains(roles, s.role) {
			continue
		}
		var v sample
		if got, missing := get(s); got != nil {
			v = *got
		} else if missing || s.cut {
			v.ev = s.start // 読めない値として扱う
		} else if s.total != nil {
			v = sample{readable: true, ev: *s.total}
		} else {
			continue
		}
		v.short, v.where = isShort(s.frames, s.fps), s.where
		out = append(out, v)
	}
	return out
}

// result は、使う回を選び、「記録なし」「不明」「途中まで」を分ける(R3.2、R3.5、R3.8、R3.11)。
func (p *parser) result(samples []sample, roles ...role) Measure {
	if !slices.ContainsFunc(roles, func(r role) bool { return p.seen[r] }) {
		return Measure{State: NoRecord}
	}
	unknown := Measure{State: Unknown}
	partial := false
	for _, r := range roles {
		if ev, ok := p.open[r]; ok {
			partial = true
			unknown.Evidence = append(unknown.Evidence, ev)
		}
	}
	if slices.ContainsFunc(samples, func(s sample) bool { return !s.short && s.readable }) {
		samples = slices.DeleteFunc(slices.Clone(samples), func(s sample) bool { return s.short })
	}
	var worst *sample
	for i := range samples {
		s := &samples[i]
		if !s.readable {
			partial = true
			unknown.Evidence = append(unknown.Evidence, s.ev)
		} else if worst == nil || s.rate > worst.rate {
			worst = s
		}
	}
	if worst == nil {
		unknown.Evidence = unknown.Evidence[:min(len(unknown.Evidence), maxShown)]
		return unknown
	}
	return Measure{State: Measured, Rate: worst.rate, Where: worst.where, Partial: partial, Evidence: []Evidence{worst.ev}}
}

// totalFrames は、「lag: N/M (P%)」の M を読む。
func totalFrames(msg string) int {
	_, after, _ := cutLast(msg, "/")
	return leadingInt(after)
}

// leadingInt は、先頭の数字を読む。なければ -1。
func leadingInt(s string) int {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	n, err := strconv.Atoi(s[:i])
	if err != nil {
		return -1
	}
	return n
}

// clock は、根拠の行の時刻を返す。
func clock(ev Evidence) string { return ev.Text[:min(len("00:00:00"), len(ev.Text))] }

// percent は、行の最後の「(1.2%)」を読む。
func percent(s string) (Permille, bool) {
	s, ok := strings.CutSuffix(s, "%)")
	i := strings.LastIndexByte(s, '(')
	if !ok || i < 0 {
		return 0, false
	}
	whole, frac, _ := strings.Cut(s[i+1:], ".")
	if len(frac) != 1 || len(whole) == 0 || len(whole) > 3 || !isDigit(whole[0]) {
		return 0, false
	}
	n, err := strconv.Atoi(whole + frac)
	if err != nil || n > 1000 {
		return 0, false
	}
	return Permille(n), true
}

func pair(s, sep string) (a, b int, ok bool) {
	x, y, ok := strings.Cut(s, sep)
	a, err1 := strconv.Atoi(x)
	b, err2 := strconv.Atoi(y)
	return a, b, ok && err1 == nil && err2 == nil && a > 0 && b > 0
}

func resolution(s string, ev Evidence) Value[Resolution] {
	if w, h, ok := pair(s, "x"); ok {
		return known(Resolution{w, h}, ev)
	}
	return Value[Resolution]{}
}
