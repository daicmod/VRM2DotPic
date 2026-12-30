# 開発者向けの説明

Go だけで書いてあり、外部ライブラリは使っていません(Windows 専用、OpenGL 3.3 以上)。

## ビルド

[Go](https://go.dev/dl/) 1.22 以上を入れて `build.bat` を実行すると、2 つの exe ができます。どちらも単体で動きます。

| ファイル | 用途 |
|---|---|
| `VRMViewer.exe` | 閲覧・編集ソフト |
| `vrmdot.exe` | ドット絵を作るコマンド |

テストは `go test .` です。見本の VRM(`8590256991748008892.vrm`、リポジトリには含まれません)がないと一部は省略されます。

## ソースの構成

| ファイル | 内容 |
|---|---|
| `motion.go` | 歩く・走るなどの動き(`actWalk` など)、モーションファイルの読み込み |
| `shape.go` | 体型と頭身の変更 |
| `capture.go` | カメラと光、撮影 |
| `sheet.go` | シートの指定・プリセット・並べ方・パレット・JSON |
| `gif.go` | 動く GIF の書き出し |
| `pixel.go` | 縮小・減色・縁取り・目の描き込み(目の色は `irisA` / `irisB`) |
| `render.go`, `gl.go` | シェーダーと OpenGL |
| `image.go`, `math.go` | 画像の読み書きと色調整、ベクトルや行列の計算 |
| `ik.go` | 関節をつかんで動かすときの計算 |
| `model.go`, `edit.go`, `spring.go` | VRM の読み込み、編集と保存、揺れもの |
| `app.go`, `panels.go`, `ui.go`, `win.go` | 編集ソフトの画面 |
| `script.go`, `sculpt.go` | 台本の命令(`vrmdot script`)、頂点の編集 |
| `sprite.go` | 台本と MCP からのドット絵の書き出し、確認用の GIF |
| `mcp.go` | MCP サーバー(`vrmdot mcp`)。命令は `script.go` と共用 |
| `lang.go`, `en.go` | 表示する言語の切り替え、英語の対訳表。画面や端末に出す文は `T("…")` で囲み、`en.go` に訳を足す(漏れはテストで分かる) |
| `main.go` | 起動とコマンドの指定 |
