# 設計: OBSログの比較診断

- 状態: 合意済み(2026-12-24。要件と同じく、利用者から判断を任された)
- 対応する要件: `requirements.md` 0.3

## 1. 全体の流れ

```text
ログ2つ → 読み取り → 症状と違い → 順位付け → 伏せ字 → 画面 / 文字 / JSON
          (obslog)   (compare)    (rules)    (redact)   (web / report)
          └──────────────── diagnose ────────────────┘
```

`diagnose` が全部の段階をまとめ、**伏せ字を済ませた結果だけ**を返す。画面、文字、JSONはこの結果しか受け取らないので、伏せ忘れが起きない(R7.3)。

## 2. 技術の選択

| 項目 | 選択 | 理由 |
|---|---|---|
| 言語 | Go | 1つの実行ファイルで配れ、Web系のサーバー開発でもよく使われる |
| 画面 | `html/template` とCSS | TypeScriptを使わない。JavaScriptなしで動く画面にする |
| 外部ライブラリ | 原則なし(標準ライブラリだけ) | 配布と点検を簡単にする |
| テスト | `go test`、ファズテスト、ベンチマーク | Goの標準機能でそろう |
| 自動確認 | GitHub Actions | 公開リポジトリで、Windows・Mac・Linuxのテストを毎回動かせる |

### 選ばなかったもの

- **ブラウザだけで動く形(WebAssembly):** 導入は不要になるが、OBSのログ保存先を自動で見つけられない(R1.2)。
- **サーバーへログを送る形:** 試しやすいが、個人情報を含むログを預かることになる(R7)。
- **AIによる判定:** 結果が毎回変わる可能性がある(R5.2)。

## 3. 構成

| 場所 | 持つもの | 使ってよい相手 |
|---|---|---|
| `internal/obslog/` | 1つのログの読み取り(R1.3, R1.4, R2) | なし |
| `internal/compare/` | 症状の比較と違いの検出(R3, R4) | `obslog` |
| `internal/rules/` | 点数表、順位、理由、次の一手(R5, R6.2) | `compare` |
| `internal/redact/` | 文字列の伏せ字(R7.3) | なし |
| `internal/diagnose/` | 全体をつなぎ、表示用の結果を作る(R6.1, R7.3) | 上の4つ |
| `internal/report/` | 文字とJSONの出力(R8.2, R8.3) | `diagnose` |
| `internal/web/` | 画面、ログ一覧(R1.1, R1.2, R7.4, R8.1) | `diagnose`、`sample` |
| `internal/sample/` | 実行ファイルに入れる見本(R8.4) | なし |
| `internal/eval/` | 見本での正解率の計算(Q3) | `diagnose` |
| `cmd/obslogdiff/` | 起動と引数の処理(R8) | すべて |
| `cmd/evaluate/` | 評価コマンド(Q3) | `eval` |
| `testdata/tuning/` | 点数を調整する用の見本 | — |
| `testdata/eval/` | 評価する用の見本 | — |

`obslog`、`compare`、`rules`、`redact`、`diagnose` は、画面・ファイル・時刻・乱数・並列処理の順番に依存させない。同じ入力なら同じ結果になる(R5.2)。ログの内容をディスクに書く処理は、どこにも置かない(R7.2)。

## 4. 主なデータ

```go
// obslog
type Evidence struct { Line int; Text string }   // R6.1。Text は時刻を含む元の行
type Permille int                                // 割合の10倍。1.0% = 10
type Value[T any] struct {                       // R2.3
    V        T
    Known    bool     // false は「不明」
    Evidence []Evidence
}
type State int                                   // Measured | NoRecord | Unknown
type Measure struct {                            // 1つのログの1つの症状(R3.2, R3.5, R3.7, R3.8)
    State    State
    Rate     Permille // State が Measured のときだけ意味がある
    Where    string   // どの回の値か
    Partial  bool     // 終わっていない回がある(R3.11)
    Evidence []Evidence
}

// compare
type Verdict string                              // "worsened" | "not_worsened" | "incomparable"
type Conclusion string                           // "worsened" | "not_worsened" | "undetermined"(R3.4, R3.10)
type Difference struct {                         // R4
    Kind          string      // 例: "video.fps"
    Class         string      // 素材の分類、変化の向きなど。例: "up", "browser"
    Subject       string      // 素材やプラグインの名前
    Before, After string
    Detail        string      // まとめた違いの説明(R4.4)
    Good, Bad     []obslog.Evidence
}

// rules
type Finding struct {                            // R5, R6
    Difference compare.Difference
    Likelihood string   // "high" | "medium" | "low" | "unknown" | ""(順位なし)
    Score      int
    Symptom    string   // 点数の元になった症状
    Reason     string
    NextSteps  []string
}
```

### 違いの種類

| Kind | Class |
|---|---|
| `obs.version` `os.version` `cpu` `gpu` `gpu.driver` | なし |
| `memory` `video.base_resolution` `video.output_resolution` `video.fps` | `up` `down` `slight` |
| `video.format` `video.downscale_filter` `video.color` `audio.sample_rate` `audio.speakers` | なし |
| `plugin.added` `plugin.removed` | なし |
| `source.added` `source.removed` `source.enabled` `source.disabled` `source.renamed` | `capture` `browser` `camera` `media` `audio` `other`。非表示で追加されたものは `hidden` |
| `filter.added` `filter.removed` `filter.enabled` `filter.disabled` `filter.renamed` | `video` `audio` |
| `encoder.added` `encoder.removed` `encoder.type` `encoder.rate_control` `encoder.option` | なし |
| `encoder.quality` `encoder.preset` | `up` `down`。向きが分からなければなし |
| `encoder.bitrate` `encoder.resolution` | `up` `down` `slight` |

- 向きは**負荷**で決める(メモリだけは、量の増減)。`crf` や `cqp` は小さくなるほど重いので、下がったら `up`。
- `slight`(わずかな変化)は、fpsと画素数で5%未満、メモリとビットレートで10%未満。
- 同じ素材が複数のシーンにあるときは1つにまとめる。1か所でも表示されていれば「有効」とする。表示・非表示は、OBS 33以降のログどうしでだけ比べる(R2.7)。
- フィルターは、付いている素材かシーンと組で比べる。素材かシーンの名前が変わったとき(1つ消えて1つ増えたとき)は、新しい名前に合わせてから比べる。
- 名前と表示の両方が変わったときは、両方を違いにする。
- fpsは約分した値で比べる(60/1と60000/1000は同じ)。

**エンコーダー**

- 役割(配信、録画)ごとに比べる。同じ役割が2つあれば、後に記録されたものを使う。
- 種類が違えば、比べるのはビットレートだけ。
- 画質(`crf` `cqp` `cq` `qp` `icq quality`)は、種類と `rate_control` が同じで、CBR・ABR以外のときだけ比べる。方式で使わない値は比べない(`cqp`・`qp` はCQP、`icq quality` はICQ、`cq` と `crf` はCQP以外)。ビットレートは、両方に0より大きい値があるときだけ比べる。
- プリセットの重い順: x264は `placebo` … `ultrafast`、NVENCは `p7` … `p1`、AMDは `highQuality` `quality` `balanced` `speed`、Intelは `TU1` … `TU7`。ここにない名前は向きなし。
- その他の設定は、両方のログにある項目だけを `encoder.option` にする。

**まとめる違い(R4.4)**

| 元の違い | まとめるもの |
|---|---|
| GPU | ドライバー |
| 出力解像度・fps | 同じ値になっているエンコーダーの幅・高さ・fps |
| ビットレート | `buffer size` `max_bitrate` |
| エンコーダーの方式 | ビットレートと画質の有無 |
| OBSの版 | OBSに付属するプラグインの増減。名前を `Detail` に書く |

**素材の分類**(版の `_v2` などは除く)

| 分類 | 種類 |
|---|---|
| `capture` | `game_capture` `window_capture` `monitor_capture` `display_capture` `screen_capture` `xshm_input` `xcomposite_input` `pipewire-*-capture-source` |
| `browser` | `browser_source` |
| `camera` | `dshow_input` `v4l2_input` `av_capture_input` `macos-avcapture` `macos-avcapture-fast` `pipewire-camera-source` `decklink-input` `aja_source` |
| `media` | `ffmpeg_source` `vlc_source` `slideshow` |
| `audio` | 名前に `wasapi` `pulse` `coreaudio` `alsa` `jack` `sndio` `oss` `audio` を含むもの |
| `other` | 上にないもの |

音声フィルターは `noise_suppress_filter` `noise_gate_filter` `compressor_filter` `limiter_filter` `expander_filter` `upward_compressor_filter` `gain_filter` `invert_polarity_filter` `basic_eq_filter` `vst_filter` `nvidia_audiofx_filter`。それ以外は `video`。

## 5. 読み取り

書式は `docs/log-format.md` にまとめた(OBS 30.0.0と33.0.3のソースで確認)。

- 1行ずつ1回だけ読む。2つのログは同時に処理し、結果は決まった順に受け取る(Q1)。
- 上限より1バイト多く読み、超えたかを判定する(R1.3)。
- 長すぎる行は、先頭の64KBだけを使い、残りは読み飛ばす。行番号はずらさない(Q2)。
- 不正なUTF-8は置換文字に変える。
- 設定は、配信か録画が1つ終わるたびに控える。最後に控えたものを使う(R2.4)。
- エンコーダーの設定は、配信・録画がすべて終わった後に新しい設定が始まったら、前のものを捨てる。前の回だけで使ったものを「同時に使っている」と扱わないため(R2.4)。
- 起動中の操作で同じシーンに同じ素材が2つ以上あるときは、番号で見分ける。見分けられなければ1つだけに反映する(R2.5)。
- 一覧の途中に別の行が割り込んでも、終わりの線まで一覧として読む。
- 省略の行の直後のフィルターは、付いている素材が分からないので、読まない(R2.6)。
- 素材、フィルター、プラグインの一覧の中に省略の行があれば、「一部不明」の印を付ける。追加と判断するのは良いログの一覧が完全なとき、削除と判断するのは悪いログの一覧が完全なときだけ(R2.6)。
- OBSのログと判断する行: 時刻に続く、OBSの版、`video settings reset:`、`audio settings reset:`、`Loaded Modules:`、`Loaded scenes:`、`Output '…': stopping`、`==== Streaming` など開始と終了の線(R1.4)。

### 症状の値の決め方

数えるのは配信と録画だけ。描画とエンコードは両方、回線は配信だけを見る。

- **始まり:** `==== … Start` の線。**終わり:** `==== … Stop` の線か、`Output '…': stopping`。ただし `Reconnecting in` が続けば、まだ終わっていない。
- 1つの回の値は、症状の行があればその割合、なければ0.0%。根拠は、症状の行か `Total …` の行。
- 回の長さは、`Total drawn frames` を、そのときのfpsで割って求める。`(N attempted)` があれば `N` を使う(遅れがひどい回ほど、描けた数が減るため)。エンコードは `N/M` の `M` を使う。1分に満たない回(0コマを含む)は、1分以上の回があれば使わない。長さが分からない回は、短いとはみなさない。
- `Video stopped …` は、前の `Video stopped …` か、配信・録画の外で始まったリプレイバッファや仮想カメラの開始の後に、配信か録画が動いていたときだけ数える。リプレイバッファや仮想カメラだけの値は使わない(R3.2)。
- **終わりの途中で切れたログ:** 終わりの行(`Output '…': …`)がログの最後の行なら、続きが切れたとみなし、その回の症状の行がない項目は読めないものとする。`(N attempted)` があるのに、対応する症状の行がないときも同じ(R3.8)。

| 状況 | 結果 |
|---|---|
| 配信・録画(回線なら配信)が1つも始まっていない | 「記録なし」 |
| 終わった回がない、または割合を読めない | 「不明」 |
| 終わった回があり、終わっていない回か、読めない回もある | 最も悪い値。「途中まで」の印を付ける |
| すべて終わっている | 最も悪い値。同じ値なら先の回 |

### 判定

| 良いログ・悪いログ | 結果 |
|---|---|
| どちらかが「記録なし」か「不明」 | 比べられない |
| 両方に値があり、悪化の条件を満たす | 悪化 |
| 条件を満たさず、どちらかが「途中まで」 | 比べられない |
| 条件を満たさず、両方とも完全 | 悪化していない |

全体の結論は、1つでも悪化があれば「悪化あり」、なければ、比べられない症状があるときは「判断できない」、3つとも比べられたときは「悪化なし」。

## 6. 順位の付け方

点数 = 症状との関係の強さ(0〜100)。表は `internal/rules/rules.json` で持ち、コードから分ける。

| 違い | 描画の遅れ | エンコードの遅れ | 回線の欠落 |
|---|---:|---:|---:|
| 出力解像度・fpsの上昇 | 70 | 90 | 20 |
| 基本解像度の上昇 | 80 | 50 | 0 |
| 画面・ゲーム取り込みの追加・有効化 | 75 | 20 | 0 |
| ブラウザ素材の追加・有効化 | 60 | 20 | 0 |
| カメラの追加・有効化 | 50 | 20 | 0 |
| 動画素材の追加・有効化 | 45 | 25 | 0 |
| 映像フィルターの追加・有効化 | 65 | 20 | 0 |
| エンコーダーの種類の変更 | 30 | 90 | 10 |
| エンコーダーの品質設定・プリセット・解像度の上昇 | 20 | 85 | 0 |
| エンコーダーの追加(配信と録画の同時使用など) | 30 | 70 | 10 |
| エンコーダーのその他の設定(先読みなど) | 20 | 40 | 0 |
| エンコーダーの方式の変更 | 5 | 35 | 40 |
| ビットレートの上昇 | 0 | 20 | 90 |
| GPUの変更 | 70 | 60 | 0 |
| GPUのドライバーの変更 | 50 | 45 | 0 |
| CPUの変更 | 35 | 60 | 0 |
| メモリの減少 | 40 | 35 | 0 |
| プラグインの追加 | 45 | 25 | 5 |
| OBSの版の変更 | 40 | 40 | 15 |
| OSの版の変更 | 35 | 35 | 15 |

- 高: 70以上、中: 40〜69、低: 39以下、表にないもの: 関係不明(R5.4)
- 負荷が下がる変化(下降、削除、無効化。メモリは増加)、わずかな変化、非表示での追加は、一律10点の「低」にする(R5.1)。
- 名前の変更か入れ替えは、入れ替えの場合があるため30点の「低」にする。
- 複数の症状が悪化したときは、最も高い点を使う。同じ点なら、描画、エンコード、回線の順で先のものを理由に使う。
- 同点のときは、上の「違いの種類」の表の順、名前の文字の順で並べる(R5.2)。
- 「関係不明」は点数のあるものの後に並べる。

**この点数は仮説。** カメラ、動画、ドライバー、CPU、メモリ、OSの行は0.2で足した。T7で確かめ、調整用の見本が全問1位だったため変えていない。変えるときは、理由を `docs/evaluation.md` に記録する。

## 7. 安全のための設計

| 心配なこと | 対策 | 要件 |
|---|---|---|
| 同じネットワークの他人が開く | `127.0.0.1` だけで待ち受ける | R7.4 |
| 悪意あるサイトが画面を操作する | `Host` を照合し、別サイトからのPOSTを拒否する。起動ごとの合言葉を最初のURLで渡し、以後は `SameSite=Strict` のCookieで確かめる | R7.4 |
| 送ったログが一時ファイルに残る | Goの標準の `ParseMultipartForm` は大きいファイルを一時ファイルに書くため、使わない。1部分ずつメモリに読む | R7.2 |
| 結果がブラウザに残る | `Cache-Control: no-store` を付ける | R7.2 |
| 画面が外部と通信する | CSPで、自分のスタイルとフォーム以外を禁止する | R7.1 |
| ログに仕込まれた文字が画面で動く | `html/template` の自動無害化を使う | R7 |
| 一覧から別のファイルを読まれる | 保存先を `os.Root` で開き、直下の一覧に出したファイルだけを読む | R1.2 |
| 巨大なファイルで止まる | 20MBで打ち切る | R1.3 |
| 小さくても、件数の積で処理が終わらないログ | 素材・フィルター・プラグイン・設定の合計を1万件、処理量を決まった上限で打ち切る。時間で打ち切ると、PCの速さで結果が変わるため使わない | R1.5, R5.2 |

伏せ字は `diagnose` の最後の1か所で行う(R7.3)。

- **ユーザー名:** `C:\Users\名前`、`/Users/名前`、`/home/名前` の名前を伏せる。3文字以上なら、ログの他の場所とファイル名に出た同じ語も伏せる。ただし、OBSの用語、OSや機器の会社名、数字だけの名前は、パスの外では伏せない(`game_capture` などが読めなくなるため)。URLの中の `/home/` は名前とみなさない。集める名前は100個までとし、超えたら画面に示す。
- **メールアドレス:** 日本語の名前とドメイン、全角の `@`、URLの中の `%40` も含める。
- **IPアドレス(IPv4、IPv6):** 形で見分ける。直前に文字や `:` が付いていても伏せる。`Version` の直後と、255を超える数を含むものは、版とみなして残す。
- **配信キーらしい文字列:** Twitch(`live_…`)、YouTube(4文字ずつの区切りで、数字を含むもの)、Facebook(`FB-…`)、`rtmp://` のアドレスの後半、`key` `token` `password` `secret` などの値(引用符で囲まれていれば閉じるまで)、20文字以上の乱数らしい連続。単語をつないだ名前(`ElgatoGameCaptureHD60Pro` など)は残す。
- 設定の値は、項目名とつないで伏せてから取り出す。値だけでは、鍵かどうかを見分けられないため。
- 一覧のファイル名に伏せる文字があるときは、元の名前の代わりに、起動ごとに変わる目印をHTMLに入れる。
- エラー文には、ログの行の中身を入れない。

**受け入れた危険:** 起動時のURLにある合言葉は、同じPCのほかの利用者がプロセスの一覧から読める可能性がある。Cookieも、同じPCの `127.0.0.1` で動くほかのサーバーに届く。対象は「同じPC以外」(R7.4)なので、対策しない。

## 8. テストの方針

- 要件の番号をテスト名に入れる(例: `TestR3_3_WorsenedThreshold`)。
- 見本ログは「点数を調整する用」と「評価する用」に分ける。評価用は、点数表を見ていない別の担当(サブエージェント)が `docs/log-format.md` だけを読んで作る。評価用を見て点数を調整しない。
- 見本ログはすべて自作とし、実際の利用者のログを同意なく入れない。
- OBS公式サイトの `/logs/` は自動収集が禁止されているため、取得しない。

### 正解率の数え方(Q3)

評価用の見本で実行する前に決めた。

- 見本1組につき、正解の症状を「悪化」と判定し、かつ正解の違いが上位3つに入れば正解とする。
- 違いは種類で照合する。素材・フィルター・プラグインは同じ種類が複数出るので、名前も照合する。
- 違いが少ない見本では、でたらめに並べても上位3つに入る。そのため、でたらめに並べた場合の期待値も一緒に示す。
- 評価用で外れても、点数表は直さない。読み取りなどの不具合が見つかって直した場合は、直す前と後の両方の値を記録する。

## 9. 品質要件の実現方法

| ID | 方法 |
|---|---|
| Q1 速度 | 1行ずつ1回だけ読み、2つのログは同時に処理する。10MBのログ2つを生成して測る |
| Q2 壊れたログ | 途中で切れた行や不正な文字も受け取り、読めた所まで返す。ファズテストで異常終了がないことを確かめる |
| Q3 正解率 | 評価用の見本で、正しい原因が上位3つに入った割合を出す。調整用の結果とは分けて記録する |
| Q4 Windows | Cに依存する機能を使わず、Windows用の実行ファイルを1つ作る。署名がないと警告が出る場合があるため、説明に書く |
| Q5 キーボード操作 | 標準のフォーム部品だけを使い、操作の順番と選択中の表示を保つ |
