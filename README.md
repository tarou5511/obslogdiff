# obslogdiff

[![test](https://github.com/tarou5511/obslogdiff/actions/workflows/test.yml/badge.svg)](https://github.com/tarou5511/obslogdiff/actions/workflows/test.yml)

OBS Studioの「調子の良い日」と「悪い日」のログを比べ、配信や録画がカクつくようになった理由の候補を、可能性の高い順に示すツールです。

![見本のログを比べた結果の画面。描画の遅れが0.0%から7.4%に悪化し、基本解像度の変更が可能性「高」で1番目に出ている](docs/images/result.png)

- **根拠が見える:** どの候補にも、元のログの行番号と内容が付きます。
- **次に試すことが分かる:** 可能性が「高」と「中」の候補には、試す手順が付きます。
- **ログを外に出さない:** 処理は自分のPCの中だけで終わり、ログを保存しません。ユーザー名、メールアドレス、IPアドレス、配信キーらしい文字列は、結果から伏せます。
- **毎回同じ結果になる:** 判定は決まった点数表で行い、AIは使いません。

示すのは「可能性」です。ログの比較だけでは、原因を断定できません。

## 使い方

Go 1.27以降が必要です。

```sh
git clone https://github.com/tarou5511/obslogdiff.git
cd obslogdiff
go build ./cmd/obslogdiff
```

できた実行ファイル1つで動きます(Windowsでは `obslogdiff.exe`)。

| 実行するもの | 動き |
|---|---|
| `./obslogdiff` | ブラウザで画面を開く。OBSのログが見つかれば、一覧から選べる |
| `./obslogdiff -sample` | 見本のログの結果を表示する。OBSがなくても試せる |
| `./obslogdiff 良い日.txt 悪い日.txt` | 結果を文字で表示する |
| `./obslogdiff -json 良い日.txt 悪い日.txt` | 結果をJSONで出力する |

ログの場所は、OBSの「ヘルプ」→「ログファイル」から開けます。OBS 30以降のログが対象です。

## 測った結果

| 項目 | 目標 | 結果 |
|---|---:|---:|
| 正しい原因が上位3つに入る | 80%以上 | **90%**(20組中18組) |
| 10MBのログ2つの比較 | 1秒以内 | 約0.21秒 |

**90%は自作の見本での値です。実際のOBSのログでは、まだ確かめていません。** でたらめに並べても45%は当たる条件です。測り方と外れた2組は [docs/evaluation.md](docs/evaluation.md) にあります。

## 仕組み

```text
ログ2つ → 読み取り → 症状と違い → 順位付け → 伏せ字 → 画面 / 文字 / JSON
```

Goの標準ライブラリだけで作っています。画面はHTMLとCSSで、JavaScriptを使いません。画面のサーバーは `127.0.0.1` だけで待ち受けます。

- [要件](specs/001-log-compare/requirements.md): 何をするか。番号がテスト名と対応する
- [設計](specs/001-log-compare/design.md): 構成、点数表、安全のための対策
- [OBSのログの書式](docs/log-format.md): OBSのソースで確認した内容

## 今の限界

- 見つける症状は、描画の遅れ、エンコードの遅れ、回線による欠落の3つです。
- 点数表にない違いは「関係不明」として後ろに並びます。
- OBS 32以前は表示の切り替えをログに書かないため、素材を表示したことが理由でも見つけられません。
- 画面と出力は日本語だけです。

## AIを使った開発

コード、テスト、文書は、人の指示のもとでAI(Claude Code)が書きました。任せたこと、人が決めたこと、見つかった失敗は [docs/ai-development.md](docs/ai-development.md) に記録しています。

## ライセンス

[MIT](LICENSE)。開発用のskillの流用元は [THIRD_PARTY_NOTICES.md](.claude/skills/THIRD_PARTY_NOTICES.md) にあります。

OBS Projectとは関係のない、非公式のツールです。
