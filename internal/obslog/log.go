// Package obslog は、OBSの1つのログから、症状と設定を読み取る。
//
// 書式は docs/log-format.md にまとめてある。読めない行は無視し、
// 読めなかった項目は「不明」にする(R2.2)。
package obslog

import "errors"

// MaxSize は、読み込むログの大きさの上限(R1.3)。ちょうどこの大きさまでは読む。
const MaxSize = 20 << 20

var (
	// ErrTooLarge は、ログが MaxSize を超えることを示す。
	ErrTooLarge = errors.New("log is too large")
	// ErrNotOBSLog は、OBSのログに特有の行が1つもないことを示す(R1.4)。
	// ErrTooComplex は、件数か処理量が上限を超えたことを示す(R1.5)。
	ErrTooComplex = errors.New("log is too complex")
	ErrNotOBSLog  = errors.New("not an OBS log")
)

// Evidence は、根拠になった元の行(R6.1)。Line は1から数える。
type Evidence struct {
	Line int
	Text string
}

// Value は、読み取れたかどうかを持つ値。Known が false なら「不明」で、V を使ってはならない(R2.3)。
type Value[T any] struct {
	V        T
	Known    bool
	Partial  bool // 一覧の一部が省略された(R2.6)
	Evidence []Evidence
}

// Permille は、割合を10倍した整数。1.0%は10になる。
// 小数のまま引き算すると、ちょうど1.0ポイントの差を取りこぼすため整数で持つ(R3.3)。
type Permille int

// State は、症状の値があるかどうか。
type State int

const (
	NoRecord State = iota // 配信・録画の記録がない(R3.5)
	Unknown               // 途中で切れていて分からない(R3.8)
	Measured              // 値がある。行がなく0.0%とみなした場合も含む(R3.7)
)

// Measure は、1つのログの1つの症状。Rate は State が Measured のときだけ意味がある。
type Measure struct {
	State    State
	Rate     Permille
	Where    string // どの回の値か(R3.2)
	Partial  bool   // 終わっていない回がある(R3.11)
	Evidence []Evidence
}

// Resolution は画面の大きさ。
type Resolution struct{ W, H int }

// Ratio は、60000/1001 のような分数で表した1秒あたりのコマ数。
type Ratio struct{ Num, Den int }

// Video は映像設定。
type Video struct {
	Base, Output             Value[Resolution]
	FPS                      Value[Ratio]
	Downscale, Format, Color Value[string]
}

// Audio は音声設定。
type Audio struct{ SampleRate, Speakers Value[string] }

// Plugin は読み込まれたプラグイン。
type Plugin struct {
	File     string
	Evidence Evidence
}

// Source は素材。同じ素材が複数のシーンにあるときは1つにまとめる。
type Source struct {
	Name, ID string // ID は種類。末尾の版(_v2など)は除いてある
	Enabled  bool   // 1か所でも表示されていれば true
	Evidence Evidence
}

// Filter は、素材かシーンに付いたフィルター。
type Filter struct {
	Parent, Name, ID string
	Enabled          bool
	Evidence         Evidence
}

// Setting は、エンコーダーの設定の1項目。
type Setting struct {
	Value    string
	Evidence Evidence
}

// Encoder は映像のエンコーダー。
type Encoder struct {
	Name, Type string
	Settings   map[string]Setting
	Evidence   Evidence
}

// Config は、ある時点の設定と構成。
type Config struct {
	OBSVersion, OS, CPU Value[string]
	MemoryMB            Value[int]
	GPU, GPUDriver      Value[string]
	Video               Video
	Audio               Audio
	Plugins             Value[[]Plugin]
	VisibilityKnown     bool     // 素材の表示・非表示が記録される版か(R2.7)
	Scenes              []string // 名前の変更を見分けるために使う。Sources が分かるときだけ入る
	Sources             Value[[]Source]
	Filters             Value[[]Filter]
	Encoders            Value[[]Encoder] // 名前の順
}

// Log は、1つのログから読み取った結果。
type Log struct {
	Config                            // 最後の配信・録画が終わった時点のもの(R2.4)
	RenderLag, EncodeLag, NetworkDrop Measure
	Lines                             int
}
