# 調査のまとめ(2026-12-24)

## この案を選んだ理由

- OBSのカクつきや処理落ちは、公式掲示板で返信の多い相談の上位にある
- 「2つのログの違いを教えて」という相談が実際にある: <https://obsproject.com/forum/threads/can-anyone-tell-me-whats-the-difference-between-these-2-obs-logs.97844>
- 2つのログの比較に特化した既存品は、調べた範囲では見つからなかった(網羅的な確認ではない)
- 比較した「配信クリップの整理」は、保存用の強い既存品(TwitchDownloader、4,207スター)があり、削除用のAPIも確認できなかったため見送った

## 近い既存品

| 名前 | 内容 | この案との違い |
|---|---|---|
| obsproject/loganalyzer(63スター、GPL-2.0) | 公式のログ診断。エンコーダー、GPU、音声、回線、プラグインなどを調べる | 確認した範囲では、1つのログの診断用 |

## 弱点と補い方

- 画面とデータ処理が中心で、Web技術の幅は狭い → 次の段階で、個人情報を消した結果の共有機能(APIとデータベース)を足す
- 2つの比較だけでは原因を断定できない → 「可能性」と表示し、根拠の行を見せる
- 自作の見本での正解率は、実際のログでの正しさを保証しない → 分けて公開する

## ログの書式の確認元

OBS本体(`obsproject/obs-studio` のmasterブランチ)の次のファイルで確認した。

| ファイル | 分かること |
|---|---|
| `libobs/obs-output.c` | 描画の遅れ、回線による欠落 |
| `libobs/media-io/video-io.c` | エンコードの遅れ |
| `libobs/obs.c` | 映像設定、音声設定 |
| `libobs/obs-windows.c` | CPU、メモリ、Windowsの版 |
| `libobs/obs-module.c` | プラグインの読み込み |
| `libobs/obs-audio.c` | 音声の遅れとバッファの増加 |
| `frontend/widgets/OBSBasic_SceneCollections.cpp` | シーン、素材、フィルター |

その後、T1でOBS 30.0.0と33.0.3のソースを確認し、`docs/log-format.md` にまとめた。

## 実績としての見せ方

- 数字(テスト結果、正解率、処理時間)を公開する
- AIに任せた部分、自分で決めた部分、直した失敗を記録する
- 悪化したログから原因の候補が出るまでの短いデモを用意する

## 開発環境(確認時点)

Go 1.27.5、git、gh、docker が使える。OSはWSL2上のLinux。
