# OBSのログの書式

- 確認日: 2026-12-24
- 確認元: `obsproject/obs-studio` のタグ `30.0.0` と `33.0.3` のソース。特に書かない限り、両方で同じ
- ここに書くのは、出力される文の形という事実だけ。OBSはGPL-2.0なので、コードは写さない
- 例の名前や数値は、すべて作り物

## 1行の形

`時:分:秒.ミリ秒: 本文`。複数行の本文は、**すべての行に**同じ時刻が付く。日付は行にはなく、ファイル名(`2026-12-20 20-00-00.txt`)にある。文字コードはUTF-8。

```text
20:00:00.123: OBS 33.0.3 (64-bit, windows)
```

同じ行が続くと省略され、`Last log entry repeated for N more lines` と出る。

## 環境

```text
CPU Name: Example CPU 8-Core Processor
CPU Speed: 3600MHz
Physical Cores: 8, Logical Cores: 16
Physical Memory: 16304MB Total, 9120MB Free
Windows Version: 10.0 Build 22631 (release: 23H2; revision: 4317; 64-bit)
```

- 空きメモリは毎回変わる。Macでは空きの値がない
- OSは、Macでは `OS Name: macOS` と `OS Version: …`、Linuxでは `Distribution: …` と `Kernel Version: …`

GPUは、使う機器が `Loading up` の行に出る。末尾の括弧は機器の番号。

```text
Initializing D3D11...
Available Video Adapters: 
	Adapter 0: Example GPU 3060
	  Dedicated VRAM: 12709789696 (11.8 GiB)
	  Driver Version: 32.0.15.6094
Loading up D3D11 on adapter Example GPU 3060 (0)
```

OpenGLでは `Loading up OpenGL on adapter 会社名 機器名` となり、番号は付かない。

## 映像と音声の設定

設定を変えるたびに出るので、1つのログに何度も現れる。先頭の空白はタブ。

```text
video settings reset:
	base resolution:   1920x1080
	output resolution: 1280x720
	downscale filter:  Bicubic
	fps:               60/1
	format:            NV12
	YUV mode:          Rec. 709/Partial
audio settings reset:
	samples per sec: 48000
	speakers:        2
```

## プラグイン

空白4つに続けてファイル名が並び、別の形の行(区切り線など)で終わる。

```text
  Loaded Modules:
    obs-browser.dll
    win-capture.dll
---------------------------------
```

## シーン、素材、フィルター

起動時と、シーンコレクションの切り替え時に出る。階層は空白4つずつ。

```text
Loaded scenes:
- scene 'メイン':
    - source: 'ゲーム画面' (game_capture)
        - filter: '色補正' (color_filter_v2)
    - source: 'コメント' (browser_source) (disabled)
        - monitoring: enabled
```

- 括弧の中は種類。`_v2` のような版が付くことがある
- ` (disabled)` は30.0.0にはなく、33.0.3にある
- シーン自体に付いたフィルターは、素材と同じ深さに出る
- 名前には `'` や括弧が入りうる

全体で使う音声は `[Loaded global audio device]: '名前'` に出る。

起動中の操作は次の形で出る。

```text
User added source 'カメラ' (dshow_input) to scene 'メイン'
User Removed source 'カメラ' (dshow_input) from scene 'メイン'
User added filter 'ぼかし' (nv_blur_filter) to source 'カメラ'
User removed filter 'ぼかし' (nv_blur_filter) from source 'カメラ'
```

## エンコーダー

`[種類: '名前'] settings:` の後に、タブで始まる項目が続く。

```text
[x264 encoder: 'simple_video_stream'] preset: veryfast
[x264 encoder: 'simple_video_stream'] settings:
	rate_control: CBR
	bitrate:      6000
	buffer size:  6000
	crf:          0
	fps_num:      60
	fps_den:      1
	width:        1920
	height:       1080
	keyint:       250
[obs-nvenc: 'advanced_video_recording'] settings:
	codec:        H.264
	rate_control: CQP
	cqp:          20
	keyint:       120
	preset:       p5
	tuning:       hq
	multipass:    qres
	profile:      high
	width:        1920
	height:       1080
	b-frames:     2
	lookahead:    false (0 frames)
```

- 種類: `x264 encoder`、`obs-nvenc`、`texture-amf-h264` など(AMD)、`qsv encoder`(Intel)、`FFmpeg VAAPI encoder`、`AV1 encoder` など
- 名前: 配信は `simple_video_stream` か `advanced_video_stream`、録画は `simple_video_recording` か `advanced_video_recording`。シンプル出力では、録画が配信用を共用することがある
- 画質の項目名は種類で違う: `crf`、`cqp`、`cq`、`qp`、`ICQ Quality`。どれも小さいほど高画質で重い
- ビットレートも `bitrate` と `target_bitrate` がある
- `preset` は、x264では別の行。Intelでは `target_usage` という名前になる
- x264の `crf` は、CBRでは0になる

## 配信・録画の開始と終了

```text
==== Streaming Start ===============================================
==== Streaming Stop ================================================
==== Recording Start ===============================================
==== Recording Stop ================================================
```

`Replay Buffer` と `Virtual Camera` にも同じ形がある。

## 症状

出力が止まるときに出る。

```text
Output 'simple_stream': stopping
Output 'simple_stream': Total frames output: 215000 (216000 attempted)
Output 'simple_stream': Total drawn frames: 214000 (216000 attempted)
Output 'simple_stream': Number of lagged frames due to rendering lag/stalls: 2000 (0.9%)
Output 'simple_stream': Number of dropped frames due to insufficient bandwidth/connection stalls: 1000 (0.5%)
Video stopped, number of skipped frames due to encoding lag: 1200/216000 (0.6%)
```

- **遅れや欠落が0のときは、`Number of …` と `Video stopped …` の行が出ない。** `Total …` の行は必ず出る。つまり、行がないことは、出力が終わっていれば「0%」、終わっていなければ「分からない」を意味する
- `(… attempted)` は、遅れや欠落があったときだけ付く
- 割合は小数1桁に丸めてある
- エンコードの遅れは、すべてのエンコーダーが止まったときに1回出る。どの出力の値かは書かれない
- 出力の名前: 配信は `simple_stream`、`adv_stream`、`rtmp multitrack video`。録画は `simple_file_output`、`adv_file_output` など。仮想カメラとリプレイバッファも同じ形で出る
- 回線による欠落に意味があるのは、配信の出力だけ

## 保存先

| OS | 場所 |
|---|---|
| Windows | `%APPDATA%\obs-studio\logs` |
| Mac | `~/Library/Application Support/obs-studio/logs` |
| Linux | `$XDG_CONFIG_HOME/obs-studio/logs`(なければ `~/.config/…`) |

## 確認していないこと

- 30.0.0と33.0.3の間の版は、個別には確認していない
- 実際のログでの確認はしていない。ソースから読み取った形だけ
- 外部プラグインが出す行
