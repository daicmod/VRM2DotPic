# VRMViewer

VRM (0.x / 1.0) の閲覧・編集ソフトと、そこからドット絵の歩行シートを作るスクリプト。Blender は不要です。

## 起動

`start.bat` をダブルクリック(VRM をアイコンにドロップしても開きます)。初回だけ必要なライブラリを `.venv` に入れます。
Python 3.10 以上と OpenGL 3.3 が必要です。

| タブ | できること |
|---|---|
| 表情 | 表情の確認、モーフの直接調整、新しい表情の登録・上書き・削除 |
| ポーズ | 関節をクリックして回転、ポーズの保存(JSON) |
| 体型 | 頭・腕・手・脚・足・全身の拡大縮小(保存時に焼き込み) |
| 色・質感 | 色、陰、輪郭線、テクスチャの色調整・差し替え・書き出し、パーツの非表示 |
| ドット絵 | 編集中の状態から歩行シートを書き出し、その場で動きを確認 |
| 情報 | タイトル・作者などの編集、ライセンスの確認 |

視点は左ドラッグで回転、右ドラッグで移動、ホイールで拡大。Ctrl+Z / Ctrl+Y で取り消し・やり直し。
元の VRM は、最初の保存では必ず別名を尋ねるので、うっかり上書きされません。

## スクリプトでドット絵を作る

    .venv\Scripts\python scripts\make.py model.vrm out

途中の高解像度画像も見たいときは、2 段階に分けられます(結果は同じ)。

    .venv\Scripts\python scripts\shoot.py model.vrm raw
    .venv\Scripts\python scripts\pixelize.py raw out

| ファイル | 役割 | 直す場面 |
|---|---|---|
| `scripts/make.py` | 撮影から変換までを一気に実行。ソフトの「ドット絵」タブもこれを使う | |
| `scripts/rig.py` | 描画の設定(陰の色、光の向き) | 塗りの雰囲気を変える |
| `scripts/shoot.py` | 8方向×(待機1+歩き8)の撮影。`pose()` が動き | 歩き方を変える(GUI の歩行プレビューにも反映) |
| `scripts/pixelize.py` | 縮小・減色・縁取り・目の描き込み | ドットの仕上がりを変える |

よく使う指定(一覧は `--help`):

    make.py model.vrm out --variants chibi --expr Joy=1 --pose pose.json --sizes 48 64 --colors 16 --no-eyes

シートは縦が方向(正面から 45° ずつ)、横がコマ(左端が待機、残り 8 コマが歩き)です。

## ライブラリとして使う

```python
from vrmkit import Stage
st = Stage("model.vrm")                 # Z-up、キャラクターは +Y 向き
st.rotate("leftUpperArm", "Y", -74)     # ワールド軸まわり、度
st.expression("Joy", 1)
st.camera(az=45, height=2, cz=.8, elev=10)
st.save_png("out.png", 512, 512)        # 背景は透明
st.model.save("edited.vrm")
```

## 制限

- リムライト、MatCap、法線マップ、UV アニメーションは描画しません(ファイル内のデータは保存時も保持します)。
- 圧縮メッシュ(Draco / meshopt)の VRM は開けません。
- `pixelize.py` が描く目の色は、瞳マテリアルの「基本色」には追従しますが、瞳テクスチャの変更には追従しません。
  その場合は `pixelize.py` の `IRIS` / `IRIS2` を直してください。

## テスト

    .venv\Scripts\python -m pip install pytest
    .venv\Scripts\python -m pytest tests

## ライセンス

本体は [MIT License](LICENSE) です。依存ライブラリは [THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES) を見てください。
見本の `8590256991748008892.vrm`(AvatarSample_A / VRoid Project)は MIT の対象外で、モデル自身の利用条件に従います。
