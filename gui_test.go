package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// OpenGL を使う確認は 1 つのスレッドで順に行う。
// VRMVIEWER_SHOTS にフォルダを指定すると、操作の途中の画面を PNG で残す
func TestScreen(t *testing.T) {
	if _, err := os.Stat(sample); err != nil {
		t.Skip("見本モデルがありません")
	}
	t.Parallel()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	w, err := openWindow("test", 1320, 860, true)
	if err != nil {
		t.Skip("OpenGL を使えません: ", err)
	}
	testRender(t) // t.Run は別のスレッドで動くので使わない
	testGUI(t, w)
	testEnglish(t, w)
}

// 英語に切り替えて、どのタブにも日本語や、枠に入り切らない文字がないこと
func testEnglish(t *testing.T, w *window) {
	old, f := langFile, filepath.Join(t.TempDir(), "x", "language.txt")
	langFile = func() string { return f }
	defer func() { langFile, lang = old, "ja" }()
	a, err := newApp(w)
	must(t, err)
	w.w, w.h, w.scale = 1320, 860, 1
	r := &robot{t, a, newTexture(w.w, w.h, rgba8, rgbaFmt, ubyteT, nearest, nil)}
	w.fbo, err = newFBO(r.t, false)
	must(t, err)
	a.u.seen = map[string][2]rect{}
	a.open(sample)
	a.tab = 5
	r.shot("ja_pixel") // README の写真にも使う
	r.click("m2")
	r.click("menu9")
	if b, _ := os.ReadFile(f); lang != "en" || string(b) != "en" {
		t.Fatal("切り替わらない", lang, string(b))
	}
	r.shot("en_pixel")
	a.spec.GIF, a.spec.GIFBack, a.detail, a.out = true, "#ffffff", true, t.TempDir()
	for tab := 0; tab < 7; tab++ {
		a.tab = tab
		for _, y := range []float64{0, 1e9} {
			for k := range a.u.scroll {
				a.u.scroll[k] = y
			}
			a.u.short, a.u.drawn = map[string]bool{}, map[string]bool{}
			r.shot(fmt.Sprintf("en_%d_%v", tab+1, y > 0))
			for s := range a.u.short {
				if s != a.out && !strings.Contains(s, "_") && !strings.Contains(s, "://") {
					t.Error("入り切らない: ", tab, s)
				}
			}
			for s := range a.u.drawn {
				if isJapanese(s) {
					t.Error("日本語が残っている: ", tab, s)
				}
			}
		}
	}
	a.u.short, a.u.drawn = nil, nil
}

type robot struct {
	*testing.T
	a *app
	t texture
}

func (r *robot) tick() {
	r.Helper()
	for n := 0; n < 5; n++ {
		r.a.w.frame()
		for len(r.a.w.queue) > 0 {
			f := r.a.w.queue[0]
			r.a.w.queue = r.a.w.queue[1:]
			f()
		}
		if !r.a.u.again {
			return
		}
	}
}

func (r *robot) mouse(button int, x, y float64, down bool) {
	in := &r.a.w.in
	in.x, in.y, in.down[button] = x, y, down
	if down {
		in.pressed[button] = true
	} else {
		in.released[button] = true
	}
	r.tick()
}

func (r *robot) move(x, y float64) { r.a.w.in.x, r.a.w.in.y = x, y; r.tick() }

func (r *robot) at(id string) rect {
	r.Helper()
	clear(r.a.u.seen)
	r.tick()
	q, ok := r.a.u.seen[id]
	if !ok {
		r.Fatal("部品がない: ", id)
	}
	for n := 0; n < 200 && (q[0].y < q[1].y || q[0].y+q[0].h > q[1].y+q[1].h); n++ { // 見える所までスクロールする
		r.a.w.in.x, r.a.w.in.y, r.a.w.in.wheel = q[1].x+2, q[1].y+q[1].h/2, -1
		if q[0].y < q[1].y {
			r.a.w.in.wheel = 1
		}
		r.tick()
		q = r.a.u.seen[id]
	}
	return q[0]
}

func (r *robot) click(id string) {
	r.Helper()
	q := r.at(id)
	x, y := q.x+q.w/2, q.y+q.h/2
	r.mouse(0, x, y, true)
	r.mouse(0, x, y, false)
}

// スライダーのつまみを割合 k の位置まで引く
func (r *robot) slide(id string, k float64) {
	r.Helper()
	q := r.at(id)
	r.mouse(0, q.x+q.w*.4, q.y+q.h/2, true)
	r.move(q.x+q.w*k, q.y+q.h/2)
	r.mouse(0, q.x+q.w*k, q.y+q.h/2, false)
}

func (r *robot) typing(id, s string) {
	r.Helper()
	r.click(id)
	r.a.w.in.chars = []rune(s)
	r.tick()
	r.key(0x0D, false)
}

func (r *robot) key(k int, ctrl bool) {
	r.a.w.in.keys, r.a.w.in.ctrl = []int{k}, ctrl
	r.tick()
	r.a.w.in.ctrl = false
}

func (r *robot) shot(name string) []byte {
	r.a.w.in.x, r.a.w.in.y = 0, 0
	r.tick()
	r.a.w.frame()
	b := r.t.pixels()
	if d := os.Getenv("VRMVIEWER_SHOTS"); d != "" {
		must(r.T, writePNG(filepath.Join(d, name+".png"), &pixels{r.t.w, r.t.h, b}))
	}
	return b
}

func testGUI(t *testing.T, w *window) {
	a, err := newApp(w)
	must(t, err)
	w.w, w.h, w.scale = 1320, 860, 1
	r := &robot{t, a, newTexture(w.w, w.h, rgba8, rgbaFmt, ubyteT, nearest, nil)}
	w.fbo, err = newFBO(r.t, false)
	must(t, err)
	a.u.seen = map[string][2]rect{}
	var asked []string
	answer, file := 7, ""
	oldBox, oldFile, oldColor := messageBox, chooseFile, chooseColor
	defer func() { messageBox, chooseFile, chooseColor = oldBox, oldFile, oldColor }()
	messageBox = func(title, text string, kind uintptr) int { asked = append(asked, title+": "+text); return answer }
	chooseFile = func(save bool, title, name, kind, pat string) string { return file }
	chooseColor = func([3]float64) ([3]float64, bool) { return [3]float64{1, .5, 0}, true }
	dir := t.TempDir()

	r.shot("0_empty")
	src := filepath.Join(dir, "モデル.vrm")
	b, err := os.ReadFile(sample)
	must(t, err)
	must(t, os.WriteFile(src, b, 0o644))
	w.drop(src)
	r.tick()
	m := a.m
	if m == nil || len(asked) > 0 {
		t.Fatal("開けない", asked)
	}
	first := r.shot("1_face")

	// 表情
	r.slide("expr Joy", 1)
	if m.weights["Joy"] != 1 || len(a.undos) != 1 || !a.dirty {
		t.Error("スライダー", m.weights, len(a.undos))
	}
	if slices.Equal(first, r.shot("2_joy")) {
		t.Error("画面が変わらない")
	}
	r.typing("expr Joy#", "0.5")
	if m.weights["Joy"] != .5 {
		t.Error("数値入力", m.weights)
	}
	r.typing("filter", "zzz")
	r.at("clear face")
	if _, ok := a.u.seen["morph 0"]; ok {
		t.Error("絞り込み")
	}
	a.filter = ""
	n := len(m.exprNames)
	r.typing("new name", "新しい顔")
	r.click("register")
	if len(m.exprNames) != n+1 || m.weights["新しい顔"] != 1 {
		t.Error("登録", m.exprNames, m.weights)
	}
	r.click("delete face")
	r.shot("3_menu")
	r.click("menu" + string(rune('0'+n%10)))
	r.key('Z', true)
	r.key('Z', true)
	for len(a.undos) > 0 {
		r.click("undo")
	}
	if len(m.exprNames) != n || len(m.weights) != 0 {
		t.Error("元に戻す", m.exprNames, m.weights)
	}
	r.key('Y', true)
	if m.weights["Joy"] != .5 { // 続けて動かした分は 1 回にまとまる
		t.Error("やり直し", m.weights)
	}

	// ポーズ
	r.click("tabポーズ")
	head := a.joints()["leftLowerArm"]
	r.mouse(0, head[0], head[1], true)
	r.mouse(0, head[0], head[1], false)
	if a.bone != "leftLowerArm" {
		t.Fatal("関節の選択", a.bone)
	}
	h := a.handle()
	r.mouse(0, h[0], h[1], true)
	r.move(h[0], h[1]+10)
	r.move(h[0]-10, h[1]+60)
	r.mouse(0, h[0]-10, h[1]+60, false)
	if g := a.handle(); math.Abs(g[1]-h[1]) < 20 || (g[1] > h[1]) != true {
		t.Error("ドラッグした方へ回らない", h, g)
	}
	r.slide("rotY 回転", .8)
	r.typing("rotX 回転#", "30")
	if p, q := eulerQ(*a.euler), m.relQ(m.human[a.bone]); a.euler[0] != 30 || math.Abs(a.euler[1]-108) > 1 || p.inv().mul(q).unit()[3]*p.inv().mul(q).unit()[3] < .999999 {
		t.Error("角度", a.euler)
	}
	r.shot("4_pose")
	file = filepath.Join(dir, "p.json")
	r.click("pose save")
	was := m.relQ(m.human[a.bone])
	r.click("pose zero")
	if m.relQ(m.human[a.bone]) == was {
		t.Error("全身を戻す")
	}
	r.click("pose open")
	if g := m.relQ(m.human[a.bone]); math.Abs(g[0]-was[0]) > 1e-6 {
		t.Error("ポーズを開く", g, was)
	}
	r.click("arms")
	if m.posOf("leftLowerArm")[2] > m.posOf("leftUpperArm")[2]-.15 {
		t.Error("腕を下ろす")
	}

	// 関節をつかんで動かす。カーソルに付いてきて、1 回の取り消しで戻る
	pull := func(b string, dx, dy float64) (from, to [2]float64) {
		t.Helper()
		from = a.joints()[b]
		r.mouse(0, from[0], from[1], true)
		if a.drag != "hold" || a.bone != b {
			t.Fatal("関節をつかめない", a.drag, a.bone, b)
		}
		for k := 1.; k <= 5; k++ {
			r.move(from[0]+dx*k/5, from[1]+dy*k/5)
		}
		to = a.joints()[b]
		r.mouse(0, from[0]+dx, from[1]+dy, false)
		r.shot("4_pull_" + b)
		return
	}
	for _, ortho := range []bool{false, true} {
		a.ortho = ortho
		for _, x := range []struct {
			bone   string
			dx, dy float64
		}{{"rightHand", 30, -150}, {"hips", 10, 60}, {"leftFoot", 60, -60}, {"head", 40, 20}} {
			undos, was := len(a.undos), slices.Clone(m.q)
			from, to := pull(x.bone, x.dx, x.dy)
			if d := math.Hypot(to[0]-from[0]-x.dx, to[1]-from[1]-x.dy); d > 12 {
				t.Errorf("%s がカーソルから %.0f px 離れた", x.bone, d)
			}
			if len(a.undos) != undos+1 || a.drag != "" || a.grab != nil {
				t.Error("ドラッグの終わり", len(a.undos)-undos, a.drag)
			}
			r.click("undo")
			if !slices.Equal(was, m.q) {
				t.Error("元に戻らない", x.bone)
			}
		}
	}
	a.ortho = false
	r.click("link")
	spine := m.q[m.human["spine"]]
	pull("rightHand", -200, -200)
	if !a.fixed || m.q[m.human["spine"]] != spine {
		t.Error("連動を切っても背骨が動く")
	}
	r.click("undo")
	r.click("link")

	// 歩行と揺れもの
	q := slices.Clone(m.q)
	r.click("springs")
	r.click("walk")
	for i := 0; i < 10; i++ {
		time.Sleep(10 * time.Millisecond)
		r.tick()
	}
	if slices.Equal(q, m.q) {
		t.Error("動いていない")
	}
	r.shot("5_walk")
	r.click("walk")
	r.click("springs")
	for _, i := range m.human {
		if m.q[i] != q[i] {
			t.Error("歩行後に姿勢が戻らない")
			break
		}
	}

	// 体型
	r.click("tab体型")
	r.slide("body 頭", .7)
	r.shot("6_body")
	if m.body["頭"] < 1.2 {
		t.Error("体型", m.body)
	}
	r.typing("body 腕の長さ#", "10")
	r.typing("body お腹#", "99")
	if m.body["腕の長さ"] != 10 || m.body["お腹"] != 10 {
		t.Error("範囲の外の数値", m.body)
	}
	r.shot("6_wide")
	r.click("body zero")
	r.click("heads 2.5")
	if h, _ := m.proportion(); math.Abs(h-2.5) > .02 {
		t.Error("頭身", h)
	}
	r.slide("body 胸", .8)
	r.shot("6_chibi")
	bvh := filepath.Join(dir, "踊り.bvh")
	must(t, os.WriteFile(bvh, []byte(writeBVH(m, 6, false)), 0o644))
	w.drop(bvh)
	r.tick()
	if a.tab != tabMotion || !a.walking || a.motions[a.motion].name != "踊り" {
		t.Error("モーションを開く", asked)
	}
	r.shot("6_motion")
	r.click("motions2")
	r.slide("seek", .5)
	if a.motions[a.motion].id != "jump" || !a.paused || math.Abs(a.walkTime-.5) > .02 {
		t.Error("位置", a.walkTime, a.paused)
	}
	r.click("motion pose")
	if a.walking || m.posOf("leftFoot")[2] < .1 {
		t.Error("ジャンプの瞬間がポーズにならない")
	}
	r.click("undo")
	r.click("tab体型")
	r.click("heads 元の比率")

	// 材質
	r.click("tab色・質感")
	r.click("mats6")
	if a.mat != 6 {
		t.Fatal("材質の選択")
	}
	r.click("color 基本色")
	if c := srgb3(m.materials[6].color[:]); math.Abs(c[1]-.5) > 1e-6 {
		t.Error("色", c)
	}
	r.slide("toony", .3)
	r.slide("hsv色相", .8)
	images := len(m.j.Images)
	r.click("apply")
	if len(m.images) == 0 || len(m.j.Images) < images {
		t.Error("色調整", len(m.images))
	}
	r.shot("7_material")
	r.click("show0")
	if len(m.hidden) == 0 || a.mat != 6 {
		t.Error("非表示", m.hidden, a.mat)
	}
	r.click("show0")
	if len(m.hidden) != 0 {
		t.Error("再表示")
	}
	file = filepath.Join(dir, "tex.png")
	r.click("export")
	r.click("replace")
	if _, err := os.Stat(file); err != nil || len(asked) > 0 {
		t.Error("書き出し・差し替え", err, asked)
	}

	// ドット絵。同じ状態をコマンドと同じ関数で撮ったものと一致すること
	r.click("tabドット絵")
	a.out = filepath.Join(dir, "sheets")
	q = slices.Clone(m.q)
	r.click("optmotion jump")
	r.click("optmotion 踊り")
	r.slide("frames", 0)
	r.click("shoot")
	if len(a.sheets) != 18 || a.sheets[3].tex.w != a.sheets[3].tex.h/8*3 || a.sheets[3].name != "normal_48px_jump_sheet.png" {
		t.Error("動きごとのシート", len(a.sheets))
	}
	r.click("optmotion jump")
	r.click("optmotion 踊り")
	r.slide("frames", 6./14)
	r.click("shoot")
	if len(a.sheets) != 6 || !strings.HasPrefix(a.status, "完了") {
		t.Fatal("書き出し", a.status)
	}
	if !slices.Equal(q, m.q) {
		t.Error("書き出し後に姿勢が戻らない")
	}
	r.click("detail")
	r.shot("8_pixel")
	r.click("sheet")
	r.click("menu2")
	r.click("detail")
	r.click("dir")
	r.click("menu0")
	if a.sheet != 2 || a.dir != 0 {
		t.Error("シートの選択", a.sheet, a.dir)
	}
	a.dir = 8
	a.u.scroll["pixel"] = 1e9
	r.shot("9_sheet")

	// シートの指定
	r.click("preset")
	r.click("menu1")
	if a.spec.Prefix != "$" || a.spec.Cell != [2]int{48, 48} || len(a.spec.Dirs) != 4 {
		t.Error("プリセット", a.spec)
	}
	r.shot("9_preset")
	r.click("shoot")
	if len(a.sheets) != 2 || a.sheets[0].name != "$normal_42px_sheet.png" || a.sheets[0].tex.w != 144 || a.sheets[0].tex.h != 192 {
		t.Error("ツクール用", a.status, len(a.sheets))
	}
	r.typing("sizes", "40、300")
	if a.spec.Sizes[0] != 42 || a.status == "" {
		t.Error("おかしな身長", a.spec.Sizes, a.status)
	}
	r.typing("sizes", "40")
	r.typing("cell", "56x60")
	r.typing("dirs", "右 左 22.5")
	r.click("idle first")
	r.click("framing bust")
	r.click("framing full")
	r.click("joined")
	r.click("swap")
	r.click("json")
	r.click("gif")
	r.typing("gifscale#", "3")
	r.click("gifback color")
	r.click("color GIF の背景色")
	r.shot("9_gif")
	r.typing("gap#", "2")
	r.typing("elev#", "20")
	r.typing("prefix", "")
	file = filepath.Join(dir, "pal.hex")
	must(t, os.WriteFile(file, []byte("000000\n804020\nffffff\n"), 0o644))
	r.click("palette")
	file = filepath.Join(dir, "preset.json")
	r.click("preset")
	r.click("menu7")
	want := a.spec.clone()
	r.click("preset")
	r.click("menu0")
	if a.spec.Palette == "" || a.spec.Elev != 10 {
		t.Error("標準に戻す", a.spec)
	}
	r.click("preset")
	r.click("menu6")
	if !reflect.DeepEqual(a.spec, want) || !slices.Equal(want.Dirs, []float64{90, 270, 22.5}) || want.Cell != [2]int{56, 60} || want.Gap != 2 || want.Elev != 20 || !want.Joined || !want.JSON ||
		!want.GIF || want.GIFScale != 3 || want.GIFBack != "#ff8000" {
		t.Error("プリセットの保存と読み込み", a.spec, want, asked)
	}
	r.click("optmotion jump")
	r.click("shoot")
	if len(a.sheets) != 4 || a.sheets[1].part != 1 || a.sheets[0].tex != a.sheets[1].tex || len(asked) > 0 {
		t.Error("1 枚にまとめたシート", a.status, len(a.sheets), asked)
	}
	if g, _ := filepath.Glob(filepath.Join(a.out, "*_all_gif", "*.gif")); len(g) != 12 {
		t.Error("GIF", g)
	}
	a.sheet = 1
	r.shot("9_custom")
	a.u.scroll["pixel"] = 1e9
	r.shot("9_custom_sheet")
	r.click("palette off")
	if a.spec.Palette != "" {
		t.Error("パレットを外す")
	}

	// 情報
	r.click("tab情報")
	r.typing("meta title", "題名")
	r.shot("10_info")

	// 保存して開き直す
	file = filepath.Join(dir, "out.vrm")
	r.key('S', true)
	if a.dirty || a.savePath != file {
		t.Fatal("保存", asked)
	}
	before, title := vertices(m), dig(m.vrm(), "meta", "title")
	a.open(file)
	m = a.m
	if e, _ := m.meta(); e[0].value != title || e[0].value != "題名" {
		t.Error("題名", e[0])
	}
	if len(before) != len(vertices(m)) {
		t.Error("頂点の数")
	}
	file = filepath.Join(dir, "view.png")
	r.key('P', true)
	if p, err := readImage(file); err != nil || p.rgba[3] != 0 {
		t.Error("画面の保存", err)
	}

	// 未保存の確認
	r.click("tab表情")
	r.slide("expr Joy", 1)
	answer = 2
	a.open(src)
	if a.m != m || len(asked) != 1 {
		t.Error("キャンセルしたのに開いた", asked)
	}
	answer, asked = 7, nil
	a.open(filepath.Join(dir, "p.json"))
	if a.m != m || len(asked) != 2 {
		t.Error("壊れたファイル", asked)
	}
	r.key('5', false)
	r.click("styleドット絵用の陰影")
	r.key('2', false)
	r.shot("11_sprite")
	w.scale = 1.75
	r.shot("12_scaled")
	if e := glGetError.call(); e != 0 {
		t.Errorf("OpenGL エラー 0x%x", e)
	}
}
