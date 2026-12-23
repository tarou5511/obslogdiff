# 設計: OBSログの比較診断

- 状態: **確認待ち**
- 対応する要件: `requirements.md` 0.1

## 1. 全体の流れ

```text
ログ2つ → 読み取り → 症状の比較 → 違いの検出 → 順位付け → 伏せ字 → 画面 / 文字 / JSON
          (obslog)   (compare)    (compare)    (rules)    (redact)   (web / report)
```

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

```text
cmd/obslogdiff/     起動と引数の処理(R8)
internal/obslog/    ログの読み取り(R1.3, R1.4, R2)
internal/compare/   症状の比較と違いの検出(R3, R4)
internal/rules/     順位付けと説明文(R5, R6.2)
internal/redact/    伏せ字(R7.3)
internal/report/    文字とJSONの出力(R8.2, R8.3)
internal/web/       画面とログ一覧(R1.1, R1.2, R7.4, R8.1)
testdata/           自作の見本ログ(R8.4, Q3)
```

`obslog`、`compare`、`rules` は、画面・ファイル・時刻に依存させない。同じ入力なら同じ結果になる(R5.2)。

## 4. 主なデータ

```go
type Evidence struct { Line int; Text string }            // R6.1

type Value[T any] struct {                                // R2.3
    V        T
    Known    bool       // false は「不明」。「変化なし」と区別する
    Evidence Evidence
}

type Symptom string // "render_lag" | "encode_lag" | "network_drop"

type Difference struct {                                  // R4
    Kind          string     // 例: "video.output_resolution", "source.added"
    Before, After string
    Good, Bad     []Evidence
}

type Finding struct {                                     // R5, R6
    Difference Difference
    Likelihood string // "high" | "medium" | "low" | "unknown"
    Score      int
    Reason     string
    NextSteps  []string
}
```

## 5. 読み取る行

OBSのソースコード(masterブランチ、2026-12-24に確認)にある出力の形。

| 項目 | ログの文 | 確認 |
|---|---|---|
| 描画の遅れ | `Output '…': Number of lagged frames due to rendering lag/stalls: N (P%)` | 済 |
| エンコードの遅れ | `Video stopped, number of skipped frames due to encoding lag: N/M (P%)` | 済 |
| 回線による欠落 | `Output '…': Number of dropped frames due to insufficient bandwidth/connection stalls: N (P%)` | 済 |
| 映像設定 | `video settings reset:` に続く `base resolution` `output resolution` `fps` `format` | 済 |
| 音声設定 | `audio settings reset:` に続く `samples per sec` など | 済 |
| 素材 | `- scene '…':`、`- source: '…' (種類)`、`- filter: '…' (種類)` | 済 |
| CPU・メモリ | `CPU Name:`、`Physical Memory:` | 済 |
| プラグイン | `Loaded Modules:` に続く一覧 | 見出しだけ済 |
| OBSの版、GPU、配信の開始と終了、エンコーダーの設定 | — | **T1で確認** |

- 症状の値は、出力がないと記録されない。遅れが0のときに行が出るかもT1で確認する。
- 公式の解析ツール(GPL-2.0)のコードは流用しない。

## 6. 順位の付け方

点数 = 症状との関係の強さ(0〜100)。表で管理し、コードから分ける。

| 違い | 描画の遅れ | エンコードの遅れ | 回線の欠落 |
|---|---:|---:|---:|
| 出力解像度・fpsの上昇 | 70 | 90 | 20 |
| 基本解像度の上昇 | 80 | 50 | 0 |
| 画面・ゲーム取り込みの追加 | 75 | 20 | 0 |
| ブラウザ素材の追加 | 60 | 20 | 0 |
| フィルターの追加 | 65 | 20 | 0 |
| エンコーダーの種類の変更 | 30 | 90 | 10 |
| エンコーダーの品質設定の上昇 | 20 | 85 | 0 |
| ビットレートの上昇 | 0 | 20 | 90 |
| GPUの変更 | 70 | 60 | 0 |
| プラグインの追加 | 45 | 25 | 5 |
| OBSの版の変更 | 40 | 40 | 15 |

- 高: 70以上、中: 40〜69、低: 1〜39、表にないもの: 関係不明(R5.4)
- 値が下がった場合(例: 解像度を下げた)は、悪化の理由になりにくいため「低」にする。
- 複数の症状が悪化したときは、最も高い点を使う。
- 同点のときは、違いの種類と名前の順で並べる(R5.2)。

**この点数は仮説。** T7の評価で見直し、変更した理由を記録する。

## 7. 安全のための設計

| 心配なこと | 対策 | 要件 |
|---|---|---|
| 同じネットワークの他人が開く | `127.0.0.1` だけで待ち受ける | R7.4 |
| 悪意あるサイトが画面を操作する | `Host` と `Origin` を確認し、起動ごとの合言葉を求める | R7.4 |
| ログに仕込まれた文字が画面で動く | `html/template` の自動無害化を使う | R7 |
| 一覧から別のファイルを読まれる | 保存先の直下にある、一覧に出したファイルだけを開く | R1.2 |
| 巨大なファイルで止まる | 20MBで打ち切る | R1.3 |

伏せ字は出力の直前に1か所で行い、画面・文字・JSONのすべてに同じ処理を通す(R7.3)。

## 8. テストの方針

- 要件の番号をテスト名に入れる(例: `TestR3_3_WorsenedThreshold`)。
- 見本ログは「点数を調整する用」と「評価する用」に分ける。評価用を見て点数を調整しない。
- 見本ログはすべて自作とし、実際の利用者のログを同意なく入れない。
- OBS公式サイトの `/logs/` は自動収集が禁止されているため、取得しない。

## 9. 品質要件の実現方法

| ID | 方法 |
|---|---|
| Q1 速度 | 1行ずつ1回だけ読み、2つのログは同時に処理する。10MBの見本を生成して測る |
| Q2 壊れたログ | 途中で切れた行や不正な文字も受け取り、読めた所まで返す。ファズテストで異常終了がないことを確かめる |
| Q3 正解率 | 評価用の見本で、正しい原因が上位3つに入った割合を出す。調整用の結果とは分けて記録する |
| Q4 Windows | Cに依存する機能を使わず、Windows用の実行ファイルを1つ作る。署名がないと警告が出る場合があるため、説明に書く |
| Q5 キーボード操作 | 標準のフォーム部品だけを使い、操作の順番と選択中の表示を保つ |
