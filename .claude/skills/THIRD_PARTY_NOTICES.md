# 流用元とライセンス

このフォルダのskillは、次のMITライセンスの公開skillを参考に、このプロジェクト用に日本語で書き直したもの。

| 流用元 | 確認した版 | 取り入れた内容 | 使った場所 |
|---|---|---|---|
| [gotalab/cc-sdd](https://github.com/gotalab/cc-sdd) | `e2a0c67` | 要件の文型(EARS)、要件と設計の点検項目、要件番号での追跡、合意してから進む流れ | `spec-requirements`、`spec-design` |
| [obra/superpowers](https://github.com/obra/superpowers) | `522986d` | 失敗を見てから実装する流れ、良いテストの条件、確かめてから完了と言う決まり | `go-test`、`go-source` |
| [samber/cc-skills-golang](https://github.com/samber/cc-skills-golang) | `545e9d9` | Goのエラー処理、書き方、表形式のテスト、安全対策 | `go-source`、`go-test` |

`spec-design/scripts/trace.go` は、このプロジェクトで新しく書いた。

## 著作権の表示

- gotalab/cc-sdd: Copyright (c) 2025 gotalab
- obra/superpowers: Copyright (c) 2025 Jesse Vincent
- samber/cc-skills-golang: Copyright (c) 2026 Samuel Berthe

## MIT License

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
