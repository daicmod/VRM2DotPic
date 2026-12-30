# VRM2DotPic

**日本語** | [English](README.en.md)

**VRM の 3D アバターから、歩く・走る・手を振るなどのドット絵を作る Windows 用の無料ツールです。**

VRM ファイルを開いてボタンを押すだけで、ゲームに使えるドット絵のシート(スプライトシート)ができます。表情・ポーズ・体型・色を変える編集機能も付いています。

![8 方向に歩くドット絵](docs/images/walk-8dir.gif)

- **かんたん**: インストール不要。VRM をドロップして書き出すだけ
- **動きが 7 種類**: 歩く・走る・ジャンプ・手を振る・待機・おじぎ・ばんざい。モーションファイル(`.vrma` / `.bvh`)も使えます
- **ゲーム向けの設定付き**: RPGツクール MV / MZ、横スクロール、見下ろしなどを選ぶだけ
- **通常の頭身とちびキャラ**を同時に書き出せます
- **自動化もできます**: コマンドでの一括処理、台本(JSON)での編集、AI アプリからの編集(MCP)に対応

## 見本

どれも同じ VRM から書き出したものです(身長 64 px を 2 倍に拡大。左が通常の頭身、右がちび)。

| 歩く | 手を振る |
|:---:|:---:|
| ![歩く](docs/images/walk.gif) | ![手を振る](docs/images/wave.gif) |
| **走る** | **ジャンプ** |
| ![走る](docs/images/run.gif) | ![ジャンプ](docs/images/jump.gif) |
| **おじぎ** | **ばんざい** |
| ![おじぎ](docs/images/bow.gif) | ![ばんざい](docs/images/cheer.gif) |
| **待機(呼吸)** | |
| ![待機](docs/images/idle.gif) | |

実際に書き出されるのは、次のようにコマを並べた PNG 画像です。

| RPGツクール用シート(2 倍に拡大) | 顔アイコン(2 倍に拡大) |
|:---:|:---:|
| ![RPGツクール用シート](docs/images/sheet-rpgmaker.png) | ![顔アイコン](docs/images/face.png) |

<details>
<summary>標準のシート(8 方向 × 待機 1 コマ + 歩き 8 コマ)を見る</summary>

![標準のシート](docs/images/sheet-standard.png)

</details>

> ゲーム用のシートのほかに、見本のような動く GIF も書き出せます。
>
> 見本は 2 体や 8 方向を並べて作り直したものです。書き出す GIF は、動きと向きごとに 1 つずつになります。
>
> 見本には見やすいように背景色を付けていますが、書き出した画像の背景は透明です(GIF には色も付けられます)。

## ダウンロード

1. [最新版のページ](https://github.com/daicmod/VRM2DotPic/releases/latest)から、名前が `windows-amd64.zip` で終わるファイルをダウンロードします
2. zip を右クリックして「すべて展開」します
3. 中の `VRMViewer.exe` を起動します

必要なもの: 64 ビット版の Windows と、OpenGL 3.3 以上に対応したグラフィックス。

**「Windows によって PC が保護されました」と出たとき**: exe に署名をしていないために出る警告です。このページから入手したファイルであることを確かめたうえで、「詳細情報」→「実行」を選ぶと起動します。

VRM ファイルは付属していません。[VRoid Studio](https://vroid.com/studio) で作ったり、[VRoid Hub](https://hub.vroid.com/) などで配布されているものを使ったりできます。

配布モデルを使うときは、改変やゲームでの利用が許可されているか、モデルごとの利用条件を確認してください。

### 表示する言語

Windows の表示言語が日本語なら日本語、それ以外なら英語で表示します。変えるときは「表示」メニューで `日本語` か `English` を選びます。選んだ言語は次からも使われ、`vrmdot.exe` にも効きます。1 回だけ変えるなら、コマンドに `--lang en` か `--lang ja` を付けます。

## ドット絵の作り方

1. `VRMViewer.exe` の画面に VRM ファイルをドロップします
2. 右側の「**ドット絵**」タブを開きます
3. 「プリセット」で用途を選び、「動き」で作りたい動きにチェックを入れます
4. 「**ドット絵を書き出す**」を押します
5. その場で動きを確認できます。「出力先を開く」で、できた画像のフォルダが開きます

<img src="docs/images/editor-dot.png" width="400" alt="ドット絵タブの画面">

### プリセット

| プリセット | 内容 |
|---|---|
| 標準 | 8 方向。身長 48 / 64 / 96 px |
| RPGツクール MV / MZ | 48x48 のコマを 3 列 × 4 方向。ファイル名の頭に、1 枚 1 キャラを表す `$` が付きます |
| 横スクロール | 真横から見た右向きだけ。動きを 1 枚にまとめ、JSON 付き |
| 見下ろし | 4 方向。35° 見下ろし |
| クォータービュー | 斜め 4 方向。30° 見下ろし |
| 顔アイコン | 96x96 の顔を 1 コマ |

選んだあとで、大きさ・向き・コマ数・色数などを自由に変えられます。よく使う設定は「プリセット」→「ファイルに保存…」で残せます。

### 仕上がりを変えたいとき

- **歩幅や腕の振り、陰の色を変える**: 「動きと塗りの調整」を開いて調整します
- **使う色を決める**: 「パレット」で `.gpl` / `.hex` / `.png` のパレットを選ぶと、その色だけで描きます
- **自分で決めたポーズを使う**: 「ポーズ」タブでポーズを作り、「待機コマに今のポーズを使う」にチェックを入れます
- **自分で決めた体型を使う**: 「体型」タブで変えてから、頭身の「通常頭身」で書き出します(「ちび」は頭をさらに大きくします)
- **SNS やブログに載せる**: 「動く GIF も」にチェックを入れると、`_gif` で終わるフォルダに動きと向きごとの GIF ができます。拡大率と背景の色も選べます
- **ほかのソフトで使う**: 「JSON (Aseprite 形式)」でコマの位置や表示時間を、「1 コマずつの PNG も」でばらばらの画像を一緒に書き出します

## VRM の編集

ドット絵を作らずに、VRM の閲覧・編集ソフトとしても使えます。

![ポーズタブの画面](docs/images/editor-pose.png)

| タブ | できること |
|---|---|
| 表情 | 表情の確認と調整、新しい表情の登録・上書き・削除 |
| ポーズ | 関節の丸をマウスでつかんで動かす、数値で回転、ポーズの保存 |
| 動き | 内蔵の動きの再生、モーションファイル(`.vrma` / `.bvh`)の読み込み |
| 体型 | 頭身の変更(ちびキャラ化)、体の各部分の長さや太さの変更 |
| 色・質感 | 色・陰・輪郭線の変更、テクスチャの色調整・差し替え・書き出し、パーツの非表示 |
| ドット絵 | ドット絵のシートの書き出し |
| 情報 | タイトル・作者などの編集、ライセンスの確認 |

元の VRM をうっかり上書きしないよう、最初の保存では必ず保存先を尋ねます(はじめは `元の名前_edited.vrm` になっています)。

### 操作

| 操作 | 内容 |
|---|---|
| 左ドラッグ / 右ドラッグ / ホイール | 視点の回転 / 移動 / 拡大 |
| `1` `2` `3` `4` | 正面 / 斜め / 横 / 後ろから見る |
| `5` / `Home` | 平行投影の切り替え / 全身を表示 |
| `Ctrl+Z` / `Ctrl+Y` | 取り消し / やり直し |
| `Ctrl+O` / `Ctrl+S` / `Ctrl+Shift+S` | 開く / 保存 / 名前を付けて保存 |
| `Ctrl+P` | 画面を背景が透明な PNG で保存 |

スライダーの右の数値はクリックすると直接入力できます。

### ポーズの付け方

- **手・足の丸をドラッグ**: 肘や膝が自然に曲がります。届かない所へ引くと、背骨や腰も動きます
- **腰の丸をドラッグ**: 足を地面に残したまま膝が曲がります。高く引くと体ごと持ち上がります
- **赤い四角をドラッグ**: 選んだ骨だけが回ります

丸は画面と平行に動きます。前後に動かしたいときは、`3` キーなどで横から見て動かしてください。

「体を連動させる」を外すと、その腕や脚だけが動きます。

## よくある質問

### 作ったドット絵はゲームや商用作品に使えますか?

このツール側の制限はありません。ただし、元の VRM モデルの利用条件に従ってください。

### VRM が開けません

VRM 0.x と 1.0 に対応しています。圧縮メッシュ(Draco / meshopt)を使った VRM は開けません。

### モーションファイルが開けません

使えるのは VRMA と BVH です(FBX・VMD は使えません)。BVH は関節の名前が独自のものだと開けないことがあります。

### 見た目がほかのソフトと少し違います

リムライト、MatCap、法線マップ、UV アニメーションは表示しません。VRM を保存しても、これらのデータは残ります。

### 目の色が変わりません

ドット絵の目の色は、瞳の「基本色」に合わせて変わります。瞳のテクスチャだけを変えた場合は反映されません。

### 不具合を見つけました・要望があります

[Issues](https://github.com/daicmod/VRM2DotPic/issues) へお寄せください。

## コマンドでまとめて作る(上級者向け)

たくさんのモデルを処理したいときは、同じ zip に入っている `vrmdot.exe` が使えます。最後に書いたフォルダに保存します。

exe のあるフォルダをエクスプローラーで開き、アドレス欄に `cmd` と入力して Enter を押すと、コマンドを入力する画面が開きます。PowerShell を使う場合は、`vrmdot` を `.\vrmdot` に読み替えてください。

    vrmdot model.vrm out
    vrmdot model.vrm out --motion walk wave --variants chibi --sizes 64
    vrmdot model.vrm out --preset rpgmaker
    vrmdot model.vrm out --motion wave --dirs down --sizes 64 --gif-scale 4
    vrmdot models out

最後の例は `models` フォルダの中の VRM をすべて処理し、`out\モデル名` に分けて保存します(サブフォルダは見ません)。

<details>
<summary>指定の一覧</summary>

個別の指定はプリセットより優先されます。

| 指定 | 内容 |
|---|---|
| `--preset rpgmaker` | `standard` / `rpgmaker` / `side` / `topdown` / `quarter` / `face`、または保存したプリセットの `.json` |
| `--motion walk run` | `walk` / `run` / `jump` / `wave` / `idle` / `bow` / `cheer`、または `.vrma` / `.bvh` ファイル |
| `--variants normal chibi` | 通常の頭身とちび。省略すると両方 |
| `--frames 8` | 動きのコマ数(2〜32) |
| `--sizes 32 48` / `--cell 48x64` | 身長(12〜256 px)と 1 コマの大きさ(16〜512 px)。片方を省略するともう片方に合わせます |
| `--dirs 4` / `--dirs down left right up` | 向きの数(1 2 4 8 16)、または並べる順に名前か角度(0 = 正面、90 = 右向き) |
| `--elev 30` / `--framing bust` | 見下ろす角度(0〜80)、写す範囲(`full` / `bust` / `face`) |
| `--idle middle` | 待機コマの位置(`first` / `middle` / `none`)。`only` は待機の 1 コマだけ |
| `--joined` / `--swap` | 動きを 1 枚にまとめる / 縦横を入れ替える |
| `--margin 1` / `--gap 2` | 外側の余白 / コマの間(px) |
| `--colors 24` / `--palette colors.gpl` | 色数(6〜64) / 使う色を決めるパレット(256 色まで) |
| `--json` / `--split` | Aseprite 形式の JSON / 1 コマずつの PNG も書き出す |
| `--gif` | 動く GIF も書き出す(動きと向きごとに 1 つ) |
| `--gif-scale 2` / `--gif-back "#ffffff"` | GIF の拡大率(1〜8) / 背景の色(省略すると透明)。`--gif` は省略できます |
| `--prefix 文字` | ファイル名の頭に付ける文字 |
| `--expr Joy=1` / `--pose pose.json` | 表情(名前はモデルによって違います) / 待機コマに使うポーズ |
| `--no-eyes` | 目のドットを描かない(目を閉じた表情用) |
| `--config settings.json` | 「動きと塗りの調整」で保存した設定を使う |
| `--time` | 所要時間の内訳を表示する |
| `--lang en` | メッセージの言語(`ja` / `en`) |

標準のシートは縦が方向、横がコマ(左端が待機)です。一度に書き出したシートのうち、頭身と大きさが同じものは、どの動きでも同じ色を使います。

まとめて処理するときは、開けないファイルがあっても残りは続け、失敗があれば終了コード 1 を返します。

</details>

## 台本で VRM を編集する(上級者向け)

`vrmdot script` は、JSON の台本に書いた順に VRM を編集します。同じ変更を何体にもくり返したいときに便利です。

たとえば、5 頭身にして髪を赤みのある色にし、確認用の画像を描く台本 `edit.json` は次のように書きます。

```json
[
  {"op": "body.heads", "heads": 5},
  {"op": "material.set", "material": "HAIR", "color": "#ffc0d0"},
  {"op": "render", "path": "check.png", "az": [0, 90]}
]
```

    vrmdot script model.vrm edit.json new.vrm
    vrmdot new.vrm out --variants normal

1 行目で編集した `new.vrm` を作り、2 行目でそれをドット絵にします。途中で失敗したときは `new.vrm` を書きません。

台本の中でドット絵まで作ることもできます。上の台本の最後に次の行を足すと(前の行の終わりに `,` が必要です)、`sheets` フォルダにシートを書き出し、全方向の動きを 1 つに並べた確認用の `check.gif` も作ります。VRM が不要なら `new.vrm` は省略できます。

```json
  {"op": "sprite", "out": "sheets", "motions": ["walk", "wave"], "preview": "check.gif"}
```

色は元のテクスチャに掛け合わさります。材質の名前(例の `HAIR`)はモデルによって違います。次の内容を `list.json` に保存して `vrmdot script model.vrm list.json` を実行すると、一覧が表示されます。

```json
[{"op": "list", "what": "materials"}]
```

<details>
<summary>命令の一覧</summary>

| 命令 | 内容 |
|---|---|
| `info` / `list` / `mesh.measure` / `json.get` | モデルの概要、骨・材質・表情などの一覧、頂点の範囲、内部の JSON を調べる |
| `body.set` / `body.heads` / `body.reset` | 体型、頭身、元に戻す |
| `mesh.edit` | 頂点を直接動かす(移動・拡大・回転・膨らませる・ならす) |
| `material.set` | 色・陰・輪郭線・表示 |
| `texture.adjust` / `texture.replace` / `texture.export` | テクスチャの色調整・差し替え・書き出し |
| `face.set` / `expression.save` / `expression.delete` | 顔を変える、表情の登録・削除 |
| `pose.rotate` / `pose.move` / `pose.motion` / `pose.load` / `pose.save` / `pose.reset` | ポーズ |
| `meta.set` / `json.set` | タイトルや作者、内部の JSON を書き換える |
| `render` | 今の姿を PNG に描く |
| `sprite` | ドット絵のシートと、確認用の GIF を作る |
| `open` / `save` / `undo` | 開く、保存、取り消し |

それぞれの書き方は `vrmdot script --help` で表示されます。

ポーズと、登録していない表情は VRM に保存されません。ポーズは `pose.save` で保存すると、ドット絵を作るときに `--pose` で使えます。

</details>

## AI に編集してもらう(MCP)

[MCP](https://modelcontextprotocol.io/) に対応した AI アプリにつなぐと、「髪を青くして、少し背を低くして」のように言葉で頼んで VRM を編集できます。AI は編集した姿を画像で確かめながら作業します。

Claude Code では次のように登録します(パスは exe を置いた場所に変えてください)。

    claude mcp add vrmdot -- C:\Tools\VRM2DotPic\vrmdot.exe mcp

設定ファイルに書くアプリ(Claude Desktop など)では、次の内容を加えます。

```json
{
  "mcpServers": {
    "vrmdot": {
      "command": "C:\\Tools\\VRM2DotPic\\vrmdot.exe",
      "args": ["mcp"]
    }
  }
}
```

登録したら、VRM ファイルの場所と、してほしいことを AI に伝えてください。

- ドット絵も作れます。「歩きと手を振る動きのシートを `C:\Games\sprites` に書き出して、確認用の GIF も作って」のように頼んでください
- モデルの情報や確認用の画像は、つないだ AI に渡されます
- 元のファイルを残すため、「別の名前で保存して」と頼むことをおすすめします

## ライセンス

[MIT License](LICENSE) です。無料で、商用・非商用を問わず使えます。exe に含まれる Go の標準ライブラリのライセンスは [THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES) にあります。

見本の画像には、VRoid Project の「AvatarSample_A」を使っています。モデルとその画像は MIT License の対象外で、[モデルの利用条件](https://hub.vroid.com/license?allowed_to_use_user=everyone&characterization_allowed_user=everyone&corporate_commercial_use=allow&credit=unnecessary&modification=allow&personal_commercial_use=profit&redistribution=allow&sexual_expression=allow&version=1&violent_expression=allow)に従います。

ソースからのビルドや改造については[開発者向けの説明](docs/DEVELOPMENT.md)を見てください。
