# 設計: OBSログの比較診断

- 状態: 合意済み(2026-12-24。要件と同じく、利用者から判断を任された)
- 対応する要件: `requirements.md` 0.2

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
| 自動確認 | GitHub Actions | 公開時に追加する |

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
    Evidence []Evidence
}

// compare
type Difference struct {                         // R4
    Kind          string      // 例: "video.fps"
    Class         string      // 素材の分類、変化の向きなど。例: "up", "browser"
    Subject       string      // 素材やプラグインの名前
    Before, After string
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
| `memory` | `up` `down` |
| `video.base_resolution` `video.output_resolution` `video.fps` | `up` `down` |
| `video.format` `video.downscale_filter` `video.color` `audio.sample_rate` `audio.speakers` | なし |
| `plugin.added` `plugin.removed` | なし |
| `source.added` `source.removed` `source.enabled` `source.disabled` `source.renamed` | `capture` `browser` `camera` `media` `audio` `other` |
| `filter.added` `filter.removed` `filter.enabled` `filter.disabled` `filter.renamed` | `video` `audio` |
| `encoder.added` `encoder.removed` `encoder.type` `encoder.rate_control` `encoder.option` | なし |
| `encoder.quality` `encoder.preset` `encoder.bitrate` `encoder.resolution` | `up` `down`。向きが分からなければなし |

- 向きは**負荷**で決める。`crf` や `cqp` は小さくなるほど重いので、下がったら `up`。
- エンコーダーは役割(配信、録画)ごとに比べる。
- GPUが変わったときは、ドライバーの違いを別には出さない。必ず変わるため。
- 同じ素材が複数のシーンにあるときは1つにまとめる。1か所でも表示されていれば「有効」とする。

## 5. 読み取り

書式は `docs/log-format.md` にまとめた(OBS 30.0.0と33.0.3のソースで確認)。

- 1行ずつ1回だけ読む。2つのログは同時に処理し、結果は決まった順に受け取る(Q1)。
- 上限より1バイト多く読み、超えたかを判定する(R1.3)。
- 長すぎる行は、先頭の64KBだけを使い、残りは読み飛ばす。行番号はずらさない(Q2)。
- 不正なUTF-8は置換文字に変える。
- 設定は、出力が1つ終わるたびに控える。最後に控えたものを使う(R2.4)。

### 症状の値の決め方

| 状況 | 描画・エンコード | 回線 |
|---|---|---|
| 値の行がある | 最も悪い値 | 最も悪い値 |
| 行はなく、出力が全部終わっている | 0.0% | 配信の出力があれば0.0%、なければ「記録なし」 |
| 行はなく、始まったまま終わっていない出力がある | 「不明」 | 配信が終わっていなければ「不明」、配信がなければ「記録なし」 |
| 出力が1つも始まっていない | 「記録なし」 | 「記録なし」 |

仮想カメラとリプレイバッファも出力なので、描画とエンコードでは数える。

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
| ビットレートの上昇 | 0 | 20 | 90 |
| GPUの変更 | 70 | 60 | 0 |
| GPUのドライバーの変更 | 50 | 45 | 0 |
| CPUの変更 | 35 | 60 | 0 |
| メモリの減少 | 40 | 35 | 0 |
| プラグインの追加 | 45 | 25 | 5 |
| OBSの版の変更 | 40 | 40 | 15 |
| OSの版の変更 | 35 | 35 | 15 |

- 高: 70以上、中: 40〜69、低: 39以下、表にないもの: 関係不明(R5.4)
- 負荷が下がる変化(下降、削除、無効化)と名前の変更は、一律10点の「低」にする(R5.1)。
- 複数の症状が悪化したときは、最も高い点を使う。
- 同点のときは、種類、名前、前後の値の順で並べる(R5.2)。
- 「関係不明」は点数のあるものの後に並べる。

**この点数は仮説。** カメラ、動画、ドライバー、CPU、メモリ、OSの行は0.2で足した。T7で見直し、変更した理由を `docs/evaluation.md` に記録する。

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

伏せ字は `diagnose` の最後の1か所で行う(R7.3)。

- **ユーザー名:** `C:\Users\名前`、`/Users/名前`、`/home/名前` の名前を伏せる。3文字以上なら、ログの他の場所に出た同じ語も伏せる。
- **メールアドレス、IPアドレス(IPv4、IPv6):** 形で見分ける。ドライバーの版(`32.0.15.6094`)のように、255を超える数を含むものはIPアドレスとみなさない。
- **配信キーらしい文字列:** Twitch(`live_…`)、YouTube(4文字ずつの区切り)、`rtmp://` のアドレスの後半、`key=` や `token=` の値、英字と数字が混ざった20文字以上の連続。
- エラー文には、ログの行の中身を入れない。

## 8. テストの方針

- 要件の番号をテスト名に入れる(例: `TestR3_3_WorsenedThreshold`)。
- 見本ログは「点数を調整する用」と「評価する用」に分ける。評価用は、点数表を見ていない別の担当(サブエージェント)が `docs/log-format.md` だけを読んで作る。評価用を見て点数を調整しない。
- 見本ログはすべて自作とし、実際の利用者のログを同意なく入れない。
- OBS公式サイトの `/logs/` は自動収集が禁止されているため、取得しない。

## 9. 品質要件の実現方法

| ID | 方法 |
|---|---|
| Q1 速度 | 1行ずつ1回だけ読み、2つのログは同時に処理する。10MBのログ2つを生成して測る |
| Q2 壊れたログ | 途中で切れた行や不正な文字も受け取り、読めた所まで返す。ファズテストで異常終了がないことを確かめる |
| Q3 正解率 | 評価用の見本で、正しい原因が上位3つに入った割合を出す。調整用の結果とは分けて記録する |
| Q4 Windows | Cに依存する機能を使わず、Windows用の実行ファイルを1つ作る。署名がないと警告が出る場合があるため、説明に書く |
| Q5 キーボード操作 | 標準のフォーム部品だけを使い、操作の順番と選択中の表示を保つ |
