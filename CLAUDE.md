# obslogdiff(仮の名前)

OBSの「調子の良い日」と「悪い日」のログを比べ、悪化に関係していそうな違いを、可能性の高い順に示すツール。

- 会話と文書は日本語

## 今の状態

- 仕様書 0.3 は合意済み(2026-12-24に利用者が判断を任せた)
- T1〜T12が完了。動く版があり、全テストが通っている。評価の結果は `docs/evaluation.md`
- 残りは、実際のログでの確認

## 読む順番

1. `specs/001-log-compare/requirements.md`(要件)
2. `specs/001-log-compare/design.md`(設計)
3. `specs/001-log-compare/tasks.md`(作業と進み具合)
4. `docs/log-format.md`(OBSのログの書式)
5. `docs/research.md`(調査の結果と、この案を選んだ理由)
6. `docs/evaluation.md`(正解率と速度)
7. `docs/ai-development.md`(AIに任せたことと、見つかった失敗)

## 進め方(仕様駆動)

- 仕様を変えるときは、要件・設計 → 作業表とテスト → コードの順に直す。コードに仕様を合わせない
- 要件からテストを先に書き、失敗を確認してから実装する
- テスト名に要件の番号を入れる(例: `TestR3_3_WorsenedThreshold`)
- 作業が終わったら `tasks.md` にチェックを付け、上の「今の状態」も更新する

### 使うskill(`.claude/skills/`)

| 場面 | skill |
|---|---|
| 要件を書く・変える | `spec-requirements` |
| 設計と作業表を書く・変える | `spec-design` |
| コードを書く・直す | `go-source` |
| テストと見本ログを作る | `go-test` |
| 要件・設計・作業表をレビューする | `review-spec` |
| コードとテストをレビューする | `review-code` |

番号の対応漏れの確認: `go run .claude/skills/spec-design/scripts/trace.go`

## 技術の決まり

- 言語はGo。**TypeScriptは使わない**(利用者の指定)。画面は `html/template` とCSSで、JavaScriptなしで動かす
- 外部ライブラリは原則使わず、標準ライブラリで作る
- 判定は決まった点数表で行い、AIは使わない。同じ入力なら必ず同じ結果にする

## 守ること

- ログを外部に送らない。ディスクにも保存しない
- `obsproject.com/logs/` のログは自動収集が禁止されているため、取得しない
- 公式の解析ツール `obsproject/loganalyzer` はGPL-2.0なので、コードを流用しない
- 利用者の実際のログは、許可を得てから読む。見本としてリポジトリに入れない
- 評価用の見本を見て、点数表を調整しない
