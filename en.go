package main

// 英語の対訳表。原文を書き換えたら、ここも合わせること (TestTranslations が確かめる)

var english = map[string]string{
	// 起動とコマンド
	usage: `Make pixel-art sprite sheets from VRM models

  vrmdot model.vrm out              One model. Sheets are saved in out
  vrmdot a.vrm b.vrm folder out     Batch. Saved in out\model-name (*.vrm also works)
  vrmdot script --help              Edit a model with a script (JSON)
  vrmdot mcp                        MCP server for AI agents

  Content --variants normal chibi   --motion walk run jump wave idle bow cheer dance.vrma
          --expr name=value   --pose pose.json   --config settings.json   --no-eyes
  Size    --sizes 48 64 96 (body height in px, 12-256)   --cell 48x64 (one frame; fits the height if omitted)
  Facing  --dirs 8 (1 2 4 8 16)   --dirs down left right up (in this order)   --dirs 0 22.5 45 (degrees)
  Camera  --elev 10 (looking down, 0-80 degrees)   --framing full / bust / face
  Layout  --frames 8   --idle first / middle / none / only   --swap (swap rows and columns)
          --joined (all motions on one sheet)   --margin 0   --gap 0   --split (also save each frame as a PNG)
  GIF     --gif (also save animated GIFs, one per motion and direction)   --gif-scale 2 (1-8)   --gif-back "#ffffff" (transparent if omitted)
  Export  --json (Aseprite format)   --prefix text
  Colors  --colors 24   --palette colors.gpl (.hex and .png also work)
  Presets --preset standard / rpgmaker / side / topdown / quarter / face / your-own.json
  Other   --time (show timings)   --lang en / ja (language of messages)`,
	"--lang は ja か en で指定してください":            "--lang must be ja or en",
	"言語の設定を保存できませんでした: ":                    "Could not save the language setting: ",
	"--preset の名前がありません":                    "--preset needs a name",
	" は整数で指定してください: ":                       " must be an integer: ",
	"--variants は normal か chibi です: ":      "--variants must be normal or chibi: ",
	"--elev は数で指定してください: ":                  "--elev must be a number: ",
	"--colors は数で指定してください: ":                "--colors must be a number: ",
	"同じ名前の動きが 2 つあります: ":                    "The same motion name is used twice: ",
	"不明な指定です: ":                             "Unknown option: ",
	"色数は 6〜64 にしてください(固定色を 5 色使います)":        "The number of colors must be 6-64 (5 of them are fixed)",
	"最後には出力先のフォルダを指定してください: ":               "The last argument must be the output folder: ",
	"VRM が見つかりません: ":                        "No VRM found: ",
	"OpenGL の準備":                            "OpenGL setup",
	"シェーダー":                                 "Shaders",
	"[%d/%d] 失敗 %s: %v\n":                   "[%d/%d] Failed %s: %v\n",
	"%d 体中 %d 体完了 (%.1f 秒、1 体あたり %.2f 秒)\n": "Models: %d, done: %d (%.1f s, %.2f s per model)\n",
	"完了":              "Done",
	"処理できないモデルです: %v": "This model cannot be processed: %v",
	"--expr は 名前=値 の形で指定してください: ": "--expr must be written as name=value: ",
	"表情がありません: ":                  "No such expression: ",
	"モデルの転送":                      "Model upload",
	"起動できませんでした":                  "Could not start",

	// 読み込みと撮影
	": chibiHead は 0.2〜5、chibiBody は 0.1〜3 にしてください": ": chibiHead must be 0.2-5 and chibiBody must be 0.1-3",
	"瞳のマテリアル(名前に Iris を含む)も目のボーンも見つかりません":           "Found neither an iris material (with Iris in its name) nor eye bones",
	"画像が壊れています: %v":                                 "The image is broken: %v",
	"  画像の展開":                                       "  Image decoding",
	"必須のボーンがありません: ":                                "A required bone is missing: ",
	"  モデルの解析":                                      "  Model parsing",
	" の描画命令":                                        " draw calls",
	"  仕上げ %s %s %d":                                "  Finishing %s %s %d",
	" の読み出し":                                        " readback",
	"OpenGL エラー 0x%x":                               "OpenGL error 0x%x",
	"OpenGL 3.3 以上が必要です (":                          "OpenGL 3.3 or later is required (",
	" がありません)":                                      " is missing)",
	"描画先を作れません (0x%x)":                              "Could not create a render target (0x%x)",
	"シェーダー: ":                                       "Shader: ",
	"シェーダーを結合できません":                                 "Could not link the shaders",
	"ファイルが壊れています: %v":                               "The file is broken: %v",
	"VRM 拡張が見つかりません":                                "No VRM extension found",
	"モデルが画面に映りません":                                  "The model is not visible",
	"色を決められませんでした":                                  "Could not choose the colors",
	"動きは ":                                          "Motion must be one of ",
	" か、.vrma / .bvh ファイルで指定してください: ":               ", or a .vrma / .bvh file: ",
	"モーションファイルが壊れています: %v":                          "The motion file is broken: %v",
	".vrma か .bvh を選んでください":                         "Choose a .vrma or .bvh file",
	"VRM アニメーション (VRMC_vrm_animation) が入っていません":     "The file has no VRM animation (VRMC_vrm_animation)",
	"腰のボーンがありません":                                   "The hips bone is missing",
	"モーションが長すぎます":                                   "The motion is too long",
	"数値ではありません: ":                                   "Not a number: ",
	"BVH ファイルではありません":                               "Not a BVH file",
	"BVH の書式が違います: ":                                "Unexpected BVH format: ",
	"BVH のコマ数が足りません":                                "The BVH file has too few frames",
	"手足の関節を名前から見つけられません: ":                          "Could not find the limb joints by name: ",
	"左右の脚の位置が同じで、向きがわかりません":                         "The legs are at the same position, so the facing direction is unknown",
	"脚の長さが 0 です":                                    "The leg length is 0",
	"不明なチャンネル: ":                                    "Unknown channel: ",
	"GLB 形式 (VRM / VRMA) のファイルではありません":              "Not a GLB (VRM / VRMA) file",
	"ファイルが途中で切れています":                                "The file is truncated",
	"圧縮メッシュには対応していません: ":                            "Compressed meshes are not supported: ",
	"外部バッファを参照するファイルには対応していません":                     "Files that refer to external buffers are not supported",

	// 動きとプリセットの名前
	"歩く": "Walk", "走る": "Run", "ジャンプ": "Jump", "手を振る": "Wave", "待機 (呼吸)": "Idle (breathing)", "おじぎ": "Bow", "ばんざい": "Cheer",
	"標準 (8 方向)": "Standard (8 directions)", "RPGツクール MV / MZ": "RPG Maker MV / MZ", "横スクロール (右向き)": "Side-scroller (facing right)",
	"見下ろし (4 方向)": "Top-down (4 directions)", "クォータービュー (斜め 4 方向)": "Isometric (4 diagonals)", "顔アイコン": "Face icon",

	// 体型
	groupBalance: "Proportions", groupFigure: "Figure",
	"全体": "Overall size", "頭": "Head", "首の長さ": "Neck length", "胴の長さ": "Torso length", "肩幅": "Shoulder width", "腕の長さ": "Arm length", "手": "Hands",
	"脚の長さ": "Leg length", "足": "Feet", "胸": "Chest", "お腹": "Belly", "ウエスト": "Waist", "腰幅": "Hip width", "お尻": "Buttocks", "胴の太さ": "Torso thickness",
	"首の太さ": "Neck thickness", "腕の太さ": "Arm thickness", "太もも": "Thighs", "ふくらはぎ": "Calves",

	// 画面: 全体
	firstStatus: "The current body shape, colors and expression are used as they are",
	"エラー":       "Error", "処理中に問題が起きました: ": "Something went wrong: ",
	"画像を読めません: ": "Could not read the image: ", "画像を読めません": "Could not read the image",
	"未保存の変更": "Unsaved changes", "変更を保存しますか?": "Save your changes?",
	"VRM を開く": "Open VRM", "開けませんでした": "Could not open", "VRM を保存": "Save VRM", "保存できませんでした": "Could not save", "保存しました: ": "Saved: ",
	"画面を保存 (背景は透明)":                    "Save view (transparent background)",
	"VRM ファイルをここにドロップ":                 "Drop a VRM file here",
	"または「ファイル」→「開く」(Ctrl+O)":           "or use File > Open (Ctrl+O)",
	"左ドラッグ: 回転   右ドラッグ: 移動   ホイール: 拡大": "Left drag: rotate   Right drag: pan   Wheel: zoom",
	"丸をドラッグ: 関節を動かす   赤い四角をドラッグ: 回転 (Shift でひねり)   何もない所をドラッグ: 視点": "Drag a circle: move joint   Red square: rotate (Shift: twist)   Empty space: view",
	"ファイル": "File", "開く…": "Open…", "保存": "Save", "名前を付けて保存…": "Save as…", "画面を PNG で保存…": "Save view as PNG…",
	"表示": "View", "輪郭線": "Outlines", "床グリッド": "Floor grid", "平行投影": "Orthographic", "正面": "Front", "斜め 45°": "Diagonal 45°", "横": "Side", "後ろ": "Back", "全身を表示": "Show whole body",
	"元に戻す": "Undo", "やり直し": "Redo", "ドット絵用の陰影": "Pixel-art shading", "テクスチャのみ": "Textures only", "動きを再生": "Play motion", "揺れもの": "Physics",

	// 画面: 表情・ポーズ
	"表情": "Face", "ポーズ": "Pose", "動き": "Motion", "体型": "Body", "色・質感": "Colors", "ドット絵": "Pixel art", "情報": "Info",
	"すべて 0 に戻す": "Reset all to 0", "表情を削除…": "Delete expression…", "表情を削除しました: ": "Deleted expression: ", " (元に戻せます)": " (can be undone)",
	"モーフを直接調整": "Adjust morphs directly", "名前で絞り込み": "Filter by name", "今の顔を表情として登録 (同じ名前があれば上書き)": "Register the current face as an expression (same name: overwrite)",
	"表情の名前": "Expression name", "登録": "Register", "表情を登録しました: ": "Registered expression: ",
	"体を連動させる (足は地面に残し、届かない分は背骨と腰で補う)": "Move the whole body (feet stay, spine and hips help)",
	"X 回転": "Rotate X", "Y 回転": "Rotate Y", "Z 回転": "Rotate Z", "このボーンを戻す": "Reset this bone", "全身を戻す": "Reset whole body", "腕を下ろす": "Lower arms",
	"ポーズを開く…": "Open pose…", "ポーズを開く": "Open pose", "ポーズを保存…": "Save pose…", "ポーズを保存": "Save pose",
	"ポーズは VRM には保存されません (T ポーズで保存する決まりのため)。JSON に保存すると vrmdot --pose で使えます。": "Poses are not saved in the VRM, because the format requires a T-pose. Save a pose as JSON to use it with vrmdot --pose.",

	// 画面: 体型・動き
	"頭身": "Heads tall", "頭身##row": "Body", "2 頭身": "2 heads", "元の比率": "Original",
	"%.1f 頭身 / 身長 %.2f m。下の各部分をまとめて動かします。ちびのドット絵は「ドット絵」タブで「通常頭身」を選ぶと、この体型のまま書き出せます。": "%.1f heads tall / height %.2f m. This moves all the parts below together. To export a chibi with exactly this shape, choose Normal in the Pixel art tab.",
	"体型をすべて元に戻す": "Reset the whole body shape",
	"右の数値をクリックすると、つまみの範囲を超えて 10 まで入力できます。":                             "Click a number on the right to type a value beyond the slider, up to 10.",
	"足元の高さは自動で合わせます。保存時に頂点と骨へ書き込むので、他のソフトでも同じ体型で開けます。服や揺れものも一緒に変わります。": "The feet stay on the ground automatically. The shape is written to the vertices and bones when you save, so other software shows the same body. Clothes and physics follow it.",
	"   (ファイル、%.1f 秒)": "   (file, %.1f s)", "停止": "Stop", "再生": "Play", "一時停止": "Pause", "位置": "Position", "速さ": "Speed",
	"前後左右の移動も再現する": "Include horizontal movement", "今の瞬間をポーズにする": "Use this moment as the pose",
	"モーションファイルを開く…": "Open motion file…", "モーションを開く": "Open motion", "モーション": "Motions",
	"VRM アニメーション (.vrma) と BVH (.bvh) を読めます。画面へのドロップでも開きます。体型や頭身が違っても、骨の向きと腰の高さを合わせて再生します。": "Reads VRM Animation (.vrma) and BVH (.bvh). You can also drop files on the window. Bone directions and hip height are adapted to bodies of any proportions.",
	"ドット絵にする動きは「ドット絵」タブで選びます。": "Choose the motions to export in the Pixel art tab.",
	"モーションを開けません":              "Cannot open the motion", "先に VRM を開いてください": "Open a VRM first", "モーションを開きました: ": "Opened motion: ",

	// 画面: 色・質感
	"チェックを外すと非表示 (保存すると、そのパーツの面は削除されます)": "Uncheck to hide (the hidden faces are deleted when you save)",
	"基本色": "Base color", "陰の色": "Shade color", "輪郭線の色": "Outline color", "輪郭線 mm": "Outline mm", "透過しきい値": "Alpha cutoff", "陰の位置": "Shade position", "陰の硬さ": "Shade hardness",
	"テクスチャ": "Texture", "テクスチャなし": "No texture", "色相": "Hue", "彩度": "Saturation", "明度": "Brightness",
	"陰用テクスチャにも適用": "Also apply to the shade texture", "このマテリアルだけに適用 (共用画像は複製)": "Only this material (copies shared images)", "色調整を適用": "Apply color changes",
	"画像を差し替え…": "Replace image…", "差し替える画像": "Replacement image", "画像": "Images", "画像を書き出し…": "Export image…", "画像を書き出し": "Export image",
	"書き出せませんでした": "Could not export", "差し替えられませんでした": "Could not replace the image",

	// 画面: ドット絵
	"通常頭身": "Normal", "ちび": "Chibi", "動きのコマ数": "Motion frames", "待機コマ": "Idle frame", "左端": "First", "まん中": "Middle", "なし": "None", "待機だけ": "Idle only",
	"色数": "Colors", "パレット": "Palette", "待機コマに今のポーズを使う": "Use the current pose for the idle frame", "目のドットを描かない (目を閉じた表情用)": "Do not draw eye pixels (for closed eyes)",
	"出力先": "Save to", "フォルダ": "Folder", "出力先のフォルダ": "Output folder", "▸ 動きと塗りの調整": "▸ Fine-tune motion and shading", "▾ 動きと塗りの調整": "▾ Fine-tune motion and shading",
	"ドット絵を書き出す": "Export pixel art", "書き出し中…": "Exporting…", "出力先を開く": "Open folder", "%d 方向すべて": "All %d directions",
	"プリセット": "Preset", "自分で設定": "Custom", "ファイルから開く…": "Open from file…", "プリセットを開く": "Open preset", "ファイルに保存…": "Save to file…", "プリセットを保存": "Save preset",
	"身長 px": "Height px", "コマ px": "Frame px", "自動 (例 48x64)": "Auto (e.g. 48x64)", "向き": "Facing", "下 左 右 上": "down left right up",
	"正面だけ": "Front only", "右向きだけ": "Right only", "右・左": "Right and left", "4 方向 (下 右 上 左)": "4 directions (down right up left)",
	"4 方向 (下 左 右 上: ツクールの順)": "4 directions (down left right up: RPG Maker order)", "斜め 4 方向": "4 diagonals", "8 方向": "8 directions", "16 方向": "16 directions",
	"写す範囲": "Framing", "全身": "Full body", "上半身": "Upper body", "顔": "Face", "見下ろす角度": "Camera angle",
	"動きを 1 枚にまとめる": "All motions on one sheet", "縦横を入れ替える": "Swap rows and columns", "JSON (Aseprite 形式)": "JSON (Aseprite format)", "1 コマずつの PNG も": "Also separate PNGs",
	"動く GIF も (動きと向きごと)": "Also animated GIFs (per motion and direction)", "GIF の拡大率": "GIF scale", "GIF の背景": "GIF back", "透明": "Transparent", "色を付ける": "Color", "GIF の背景色": "GIF background",
	"外側の余白 px": "Outer margin px", "コマの間 px": "Frame gap px", "名前の頭": "Prefix", "ファイル名の頭に付ける文字 (なし)": "Text before file names (none)",
	"自動で選ぶ": "Chosen automatically", "使う色のパレット": "Palette to use", "%s (%d 色) だけを使います": "Using only %s (%d colors)",
	"歩幅 (度)": "Stride (deg)", "膝の曲げ (度)": "Knee bend (deg)", "腕の振り (度)": "Arm swing (deg)", "腕を下ろす (度)": "Arms down (deg)", "上半身のひねり": "Torso twist", "前かがみ (度)": "Lean (deg)",
	"ちび: 頭の倍率": "Chibi: head", "ちび: 体の縦": "Chibi: body", "陰の広さ": "Shade area", "陰に掛ける色": "Shade tint", "縁取りの色": "Edge color",
	"標準に戻す": "Defaults", "設定を開く…": "Open settings…", "設定を開く": "Open settings", "設定": "Settings", "設定を保存…": "Save settings…", "設定を保存": "Save settings",
	"「動きを再生」と「ドット絵用の陰影」で確認できます。保存した設定は vrmdot --config で使えます。": "Check the result with Play motion and Pixel-art shading. Saved settings can be used with vrmdot --config.",
	"頭身・動き・出力先を指定してください":                                       "Choose a body, a motion and an output folder", "失敗しました": "Failed", "失敗しました: ": "Failed: ", "完了 (%.1f 秒): %s": "Done (%.1f s): %s", "シートを読めません: ": "Could not read the sheet: ",

	// 画面: 情報
	"モデル情報": "Model", "ライセンス (表示のみ)": "License (read only)", "データ": "Data",
	"VRM %s / 三角形 %d / 頂点 %d\nノード %d / マテリアル %d / 画像 %d": "VRM %s / %d triangles / %d vertices\n%d nodes / %d materials / %d images",
	"タイトル": "Title", "作者": "Author", "作者 (, 区切り)": "Authors (, separated)", "バージョン": "Version", "連絡先": "Contact", "参照": "Reference", "著作権表示": "Copyright",

	// シートの指定
	"プリセットは ": "The preset must be one of ", " か、.json ファイルで指定してください: ": ", or a .json file: ",
	"写す範囲は full, bust, face から選んでください: %s":                                     "Framing must be full, bust or face: %s",
	"待機コマは first, middle, none, only から選んでください: %s":                            "The idle frame must be first, middle, none or only: %s",
	"コマ数は 2〜32 にしてください: %d":                                                    "The number of frames must be 2-32: %d",
	"カメラの角度は 0〜80 にしてください: %g":                                                 "The camera angle must be 0-80: %g",
	"余白とすき間は 0〜64 にしてください":                                                     "The margin and gap must be 0-64",
	"ファイル名に使えない文字があります: %s":                                                    "This contains characters not allowed in file names: %s",
	"向きは 1〜%d 個にしてください":                                                        "Choose 1 to %d directions",
	"向きは 0 以上 360 未満にしてください: %g":                                               "Directions must be at least 0 and less than 360: %g",
	"同じ向きが 2 つあります: %s":                                                        "The same direction is used twice: %s",
	"コマの大きさは 16〜%d にしてください: %dx%d":                                             "The frame size must be 16-%d: %dx%d",
	"身長を指定してください":                                                              "Enter a height",
	"身長は 12〜256 にしてください: %d":                                                   "The height must be 12-256: %d",
	"身長 %d が高さ %d のコマに入りません (およそ %d まで)":                                       "Height %d does not fit in a frame %d px high (about %d at most)",
	"シートが大き過ぎます (%d x %d)。身長・コマ数・向き・動きを減らしてください":                               "The sheet is too large (%d x %d). Reduce the height, frames, directions or motions",
	"身長は 12〜256 の整数にしてください: ":                                                  "The height must be an integer from 12 to 256: ",
	"コマの大きさは 48x64 のように、16〜%d で指定してください: %s":                                   "Write the frame size like 48x64, using 16-%d: %s",
	"向きは 1 2 4 8 16 か、down left right up downright などの名前、0〜359 の角度で指定してください: ": "Directions must be 1 2 4 8 16, names such as down left right up downright, or angles from 0 to 359: ",
	"GIMP のパレットではありません":                                                        "Not a GIMP palette",
	"色を読めません: ":                                                                "Could not read the color: ",
	"パレットは .gpl / .hex / .png で指定してください":                                       "The palette must be a .gpl, .hex or .png file",
	"パレットは 2〜256 色にしてください":                                                     "The palette must have 2-256 colors",
	"GIF の拡大率は 1〜8 にしてください: %d":                                                "The GIF scale must be 1-8: %d",
	"GIF の背景の%w": "GIF background: %w",
	"GIF が大き過ぎます (%d x %d)。拡大率を %d 以下にしてください": "The GIF is too large (%d x %d). Use a scale of %d or less",

	// 台本
	scriptUsage: `Edit a VRM with a script (JSON commands)

  vrmdot script [input.vrm] script.json [output.vrm]   Run in order. Stops at the first error without writing output.vrm
  vrmdot script [input.vrm] - [output.vrm]             Read one command per line from standard input and answer with one line each
  vrmdot mcp                                           MCP server for AI agents (standard input/output)

A script is an array of {"op": command, ...} objects, or just the objects one after another. Example:
  [{"op": "body.heads", "heads": 5}, {"op": "material.set", "material": "HAIR", "color": "#ffc0d0"},
   {"op": "render", "path": "check.png", "az": [0, 90]}, {"op": "sprite", "out": "sheets", "preview": "check.gif"}]

`,
	scriptRules: `Coordinates are in meters. The origin is at the feet, +X = the character's right, +Y = the character's front, +Z = up. Angles are in degrees, colors are "#rrggbb".
material is a number or a name. Part of a name is enough; every matching material is affected.
Poses and unregistered facial expressions are not saved in the VRM (body shape, vertices, colors and so on are).`,
	"doc open": `{path, discard?} — Open a VRM. Use discard: true to throw away unsaved changes`,
	"doc save": `{path, overwrite?} — Save as a VRM. An existing file needs overwrite: true`,
	"doc undo": `{steps?} — Undo changes. Commands run together count as one step`,
	"doc render": `{path?, overwrite?, az?: [0, 90], elev?, focus?, height?, target?, size?: [width, height], style?, outline?, perspective?, background?} — Draw the current state to a PNG.
    az is the viewing direction (0 = front, 90 = profile facing the right of the picture, 180 = back). Several values are placed side by side (up to 8). focus is all (default) / bust / face / a bone name.
    height is the visible height (m), target is the center [x, y, z]. style is mtoon (default) / texture / sprite. background is a color or none (transparent)`,
	"doc info":         `{} — Model summary`,
	"doc list":         `{what, filter?} — List things. what is bones / materials / expressions / morphs / body / motions / nodes / meta. filter is part of a name`,
	"doc mesh.measure": `{select} — Count the selected vertices and get their extent. select is the same as in mesh.edit`,
	"doc json.get":     `{path?} — Read the glTF / VRM JSON. path is separated by /, like "extensions/VRM/secondaryAnimation". Large values return only their keys`,
	"doc body.set":     `{values: {"Head": 1.2, "Chest": 0.3}} — Change the body shape. See body in list for the names and ranges`,
	"doc body.heads":   `{heads} — Change how many heads tall the body is (1.8-8.5). Scales head, torso and limbs together`,
	"doc body.reset":   `{} — Reset the body shape`,
	"doc mesh.edit": `{select, move?: [x,y,z], scale?: [x,y,z], axis?: [x,y,z], deg?, center?: [x,y,z], inflate?, smooth?, mirror?} — Move vertices directly.
    select picks vertices matching all of {material?, bone?, sphere?: {center, radius, hard?}, box?: {min, max}}. The bone head includes the eyes and jaw. sphere is strongest at its center (hard: true makes it uniform).
    Positions are those of the current pose as seen in render. Applied in order: scale, rotation by axis and deg (around center; the middle of the selection if omitted), move, inflate (m outward), smooth (1-50 passes). mirror: true also edits the other side symmetrically`,
	"doc material.set":      `{material, color?, shade?, line?, lineWidth?, cutoff?, shift?, toony?, visible?} — Colors and shading. shade is the shadow color, line the outline color, lineWidth is in m. visible: false hides it (the faces are removed when saved)`,
	"doc texture.adjust":    `{material, hue?: -180 to 180, sat?: factor, val?: factor, shade?} — Change hue, saturation and brightness of the texture. shade: false leaves the shade texture alone`,
	"doc texture.replace":   `{material, path, shade?} — Replace the texture with a PNG / JPEG`,
	"doc texture.export":    `{material, path, overwrite?} — Export the texture as a PNG. Repaint it and put it back with texture.replace`,
	"doc face.set":          `{expressions?: {"Joy": 1}, morphs?: {name: 0 to 1}, reset?} — Change the face. reset: true first sets everything to 0. See expressions / morphs in list for the names`,
	"doc expression.save":   `{name} — Register the current face as an expression (same name: overwrite). It is saved in the VRM`,
	"doc expression.delete": `{name} — Delete an expression`,
	"doc pose.rotate":       `{bone, euler: [x,y,z]} or {bone, axis: [x,y,z], deg} — The first sets the angle from the T-pose (bone coordinates); the second rotates the current pose around a world axis`,
	"doc pose.move":         `{bone, to: [x,y,z] or by: [x,y,z], whole?} — Grab a joint and move it (elbows and knees bend). whole: false keeps the spine and hips still`,
	"doc pose.motion":       `{motion, time?: 0 to 1} — Use one moment of a motion as the pose. motion is stand (standing with arms down) / one of motions in list / a .vrma or .bvh file`,
	"doc pose.load":         `{path} — Load a pose JSON`,
	"doc pose.save":         `{path, overwrite?} — Save the pose as JSON (also works with vrmdot --pose)`,
	"doc pose.reset":        `{} — Return to the T-pose`,
	"doc meta.set":          `{values: {"title": "…"}} — Change the title, author and so on. See editable in list meta for the names`,
	"doc json.set":          `{path, value} — Rewrite the glTF / VRM JSON directly (for things no other command covers, such as physics stiffness). End path with - to append to an array; use null as value to delete a key`,
	"doc sprite": `{out?, preview?, preset?, motions?, variants?, sizes?, dirs?, frames?, gif?, overwrite?, …} — Make pixel-art sprite sheets from the current model. The model and pose do not change. The current expression, body shape and colors are used.
    out is the output folder. If omitted nothing is written and only pictures are returned (with MCP). preview is the path of a .gif for checking: all directions (across) and body types (down) in one picture, playing the motions one after another. Use it when a person should check the motion.
    preset is standard (8 directions) / rpgmaker / side (side-scroller) / topdown / quarter (isometric) / face, or a .json file. Other options override it.
    motions are names from motions in list or .vrma / .bvh files (default ["walk"]). variants are normal (current proportions) / chibi (default both). sizes are body heights in px [48, 64, 96]. cell is one frame's [width, height].
    dirs is the number of directions (1 2 4 8 16) or an ordered array ["down", "left", 22.5]. elev is how far the camera looks down in degrees. framing is full / bust / face. frames is 2-32 frames per motion. idle places the idle frame: first / middle / none / only. pose: true uses the current pose for the idle frame.
    colors is 6-64, palette is a .gpl / .hex / .png file. eyes: false draws no eye pixels. joined: true puts all motions on one sheet, swap exchanges rows and columns. margin and gap are in px. prefix goes before file names.
    gif: true also writes a GIF per motion and direction, json: true an Aseprite-format JSON, split: true a PNG per frame. gifScale is the GIF scale 1-8, gifBack its background color (gif is transparent if omitted)`,
	"引数が正しくありません: %w":                    "Invalid arguments: %w",
	"op がありません: %q (使えるもの: %s)":          "Unknown op: %q (available: %s)",
	"%d 番目の %s: %w (モデルへの変更はすべて取り消しました)": "command %d, %s: %w (all changes to the model were undone)",
	"命令": "command",
	"このツールでは使えない命令です":                   "This command is not available in this tool",
	"処理できませんでした: %v":                    "Could not process this: %v",
	"先に open で VRM を開いてください":            "Open a VRM with open first",
	"結果を表せません: %w":                      "The result cannot be represented: %w",
	"ライセンスの項目は変更できません":                  "License fields cannot be changed",
	"nodes/%d の children が正しくありません: %d": "nodes/%d has invalid children: %d",
	"nodes の親子関係が循環しています":               "The nodes form a cycle",
	"[x, y, z] の 3 つの数で指定してください: %s":    "Use three numbers [x, y, z]: %s",
	"数が大きすぎます (%g まで): %s":              "The number is too large (max %g): %s",
	"%s は %g〜%g にしてください: %g":            "%s must be %g to %g: %g",
	"色は \"#rrggbb\" で指定してください: ":        "Write colors as \"#rrggbb\": ",
	"path は %s のファイルにしてください: %q":        "path must be a %s file: %q", " か ": " or ",
	"すでにあるファイルです。上書きするなら overwrite を true にしてください: ":    "The file already exists. Set overwrite to true to replace it: ",
	"ボーンがありません: %q (あるもの: %s)":                          "No such bone: %q (available: %s)",
	"material の番号は 0〜%d です: %d":                         "material numbers are 0-%d: %d",
	"material を番号か名前で指定してください":                          "Give material as a number or a name",
	"材質がありません: %q (あるもの: %s)":                           "No such material: %q (available: %s)",
	"未保存の変更があります。save するか、捨てるなら discard を true にしてください": "There are unsaved changes. Use save, or set discard to true to throw them away",
	"取り消せるのは %d 回までです":                                  "Only %d steps can be undone",
	"大きいので項目名だけです。path で絞ってください":                        "Too large, so only the keys are shown. Use a longer path",
	"大きいので件数だけです。path に番号を付けてください":                      "Too large, so only the length is shown. Add an index to path",
	"体型の項目がありません: ":                                     "No such body setting: ", " (list の body で確認できます)": " (see body in list)",
	"材質を 1 つに絞ってください: %s": "Choose a single material: %s", "テクスチャのない材質です": "The material has no texture",
	"表情がありません: %q (あるもの: %s)": "No such expression: %q (available: %s)", "モーフがありません: ": "No such morph: ", " (list の morphs で確認できます)": " (see morphs in list)",
	"name がありません": "name is missing", "顔が無表情のままです。先に face.set で顔を作ってください": "The face is neutral. Make a face with face.set first",
	"euler か、axis (0 以外) と deg の組のどちらかを指定してください": "Give either euler, or both axis (not zero) and deg",
	"to か by のどちらかを指定してください":                     "Give either to or by",
	"変更できない項目です: ":                               "This field cannot be changed: ", "変更できない場所です: %q": "This location cannot be changed: %q", "value がありません": "value is missing",
	"参照先がありません: ": "The reference points to nothing: ", "JSON にありません: ": "Not found in the JSON: ", "配列の要素は、番号がずれるので消せません": "Array elements cannot be deleted, because the indices would shift",
	" (画像ではありません)": " (not an image)",
	"what は bones materials expressions morphs body motions nodes meta のどれかです: %q": "what must be one of bones materials expressions morphs body motions nodes meta: %q",
	"MToon ではないので ": "Not an MToon material, so it has no ", " を変えられません: ": ": ",
	"size は [幅, 高さ] で、16 以上、高さ 2048 以下、並べた幅の合計 4096 以下にしてください。az は 8 つまでです": "size must be [width, height], at least 16, height up to 2048, and total width up to 4096. az can have up to 8 values",
	"style は mtoon / texture / sprite です: ":              "style must be mtoon / texture / sprite: ",
	"JSON として読めません: %w":                                  "Not valid JSON: %w",
	"出力は入力と別のファイルにしてください: ":                              "The output must be a different file from the input: ",
	"失敗した命令があるので保存しませんでした: ":                             "Some commands failed, so this was not saved: ",
	"%s の %d 番目: %w":                                     "%s, command %d: %w",
	"select に material・bone・sphere・box のどれかを指定してください":    "select needs at least one of material, bone, sphere, box",
	"box には min と max が必要です":                             "box needs min and max",
	"sphere には center と 0 より大きい radius が必要です":            "sphere needs center and a radius greater than 0",
	"選んだ範囲に頂点がありません (list や render で位置を確かめてください)":        "The selection contains no vertices (check positions with list or render)",
	"回転には axis と deg の両方が必要です":                           "Rotation needs both axis and deg",
	"axis は 0 以外の向きにしてください":                              "axis must not be zero",
	"move・scale・axis と deg・inflate・smooth のどれかを指定してください": "Give at least one of move, scale, axis and deg, inflate, smooth",
	"smooth は 1〜50 にしてください":                              "smooth must be 1-50",
	"scale は 0 より大きくしてください":                              "scale must be greater than 0",
	"動いた頂点がありません":                                        "No vertices moved",
	"gif・json・split には、書き出すフォルダ out が必要です":               "gif, json and split need an output folder (out)",
	"cell は [幅, 高さ] で指定してください: ":                         "Write cell as [width, height]: ",
	"sizes は [48, 64] のように指定してください: ":                    "Write sizes like [48, 64]: ",
	"colors は 6〜64 にしてください: %d":                          "colors must be 6-64: %d",
	"variants は normal と chibi から 1 つずつ選んでください: ":        "variants can have normal and chibi, once each: ",
	"out にはフォルダを指定してください: ":                              "out must be a folder: ",
	"すでにあります。上書きするなら overwrite を true にしてください: ":         "Already exists. Set overwrite to true to replace it: ",
	"shown は、画像で返したシートの番号 (sheets の 0 から)。見やすいように拡大して背景色を付けてあり、書き出したファイルの背景は透明": "shown lists the sheets returned as pictures (index into sheets, from 0). They are enlarged on a plain background for viewing; the written files are transparent",
	"。cropped は、大き過ぎるので左上だけを返したシート":                     ". cropped lists sheets that were too large, so only the top left is shown",
	"確認用の GIF が大き過ぎます (%d x %d)。sizes か dirs を減らしてください": "The preview GIF is too large (%d x %d). Reduce sizes or dirs",

	// MCP
	"。返り値はモデルの概要":                                        ". Returns a summary of the model",
	"開いている VRM を調べる。commands は {\"op\": 命令, ...} の配列。\n": "Inspect the open VRM. commands is an array of {\"op\": command, ...}.\n",
	"\n\n命令:\n": "\n\nCommands:\n",
	"開いている VRM を編集する。commands は {\"op\": 命令, ...} の配列で、順に実行する。1 つでも失敗するとモデルへの変更をすべて取り消す。ファイルには vrm_save まで書かない。編集したら vrm_render で確かめること。\n": "Edit the open VRM. commands is an array of {\"op\": command, ...}, run in order. If any fails, all changes to the model are undone. The file is not written until vrm_save. Check the result with vrm_render after editing.\n",
	"。path を省略すると画像を返すだけ":         ". Without path it only returns the picture",
	"1 2 4 8 16 のどれか、または名前か角度の配列": "One of 1 2 4 8 16, or an array of names or angles",
	"commands がありません":             "commands is missing",
	"VRM (3D アバター) を編集する。vrm_open → vrm_inspect で名前や位置を調べる → vrm_edit → vrm_render で見て確かめる → vrm_save (別名で) の順に使う。ゲーム用のドット絵は vrm_sprite で作る (保存していない変更も反映される)。": "Edit VRM (3D avatar) files. Use vrm_open, then vrm_inspect to find names and positions, vrm_edit, vrm_render to look at the result, and vrm_save (under a new name). Make pixel art for games with vrm_sprite (unsaved changes are included).",
}
