package main

// 右側のタブ

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

const (
	tabFace = iota
	tabPose
	tabMotion
	tabBody
	tabMaterial
	tabPixel
	tabInfo
)

var boneNames = func() []string {
	b := strings.Fields("hips spine chest upperChest neck head leftEye rightEye jaw " +
		"leftShoulder leftUpperArm leftLowerArm leftHand rightShoulder rightUpperArm rightLowerArm rightHand " +
		"leftUpperLeg leftLowerLeg leftFoot leftToes rightUpperLeg rightLowerLeg rightFoot rightToes")
	for _, s := range []string{"left", "right"} {
		for _, f := range []string{"Thumb", "Index", "Middle", "Ring", "Little"} {
			for _, p := range []string{"Metacarpal", "Proximal", "Intermediate", "Distal"} {
				b = append(b, s+f+p)
			}
		}
	}
	return b
}()

func isFinger(b string) bool { return slices.Index(boneNames, b) >= 25 }

var japanese = map[string]string{"hips": "腰", "spine": "背骨", "chest": "胸", "upperChest": "上胸", "neck": "首", "head": "頭", "jaw": "あご",
	"Eye": "目", "Shoulder": "肩", "UpperArm": "上腕", "LowerArm": "前腕", "Hand": "手", "UpperLeg": "太もも",
	"LowerLeg": "すね", "Foot": "足", "Toes": "つま先", "Thumb": "親指", "Index": "人差し指", "Middle": "中指",
	"Ring": "薬指", "Little": "小指", "Metacarpal": " 付け根", "Proximal": " 1", "Intermediate": " 2", "Distal": " 3"}
var capitals = regexp.MustCompile("[a-z][A-Z]")
var word = regexp.MustCompile("[A-Z][a-z]+(?:Arm|Leg)?")

func boneLabel(b string) string {
	if lang != "ja" { // leftUpperArm -> Left upper arm
		return capitals.ReplaceAllStringFunc(strings.ToUpper(b[:1])+b[1:], func(s string) string { return s[:1] + " " + strings.ToLower(s[1:]) })
	}
	if s, ok := japanese[b]; ok {
		return s
	}
	s, rest := "左", strings.TrimPrefix(b, "left")
	if rest == b {
		s, rest = "右", strings.TrimPrefix(b, "right")
	}
	for _, w := range word.FindAllString(rest, -1) {
		s += japanese[w]
	}
	return s
}

func (a *app) panel(r rect) {
	u := a.u
	old := u.clip
	u.clip = r
	defer func() { u.clip = old }()
	names := []string{T("表情"), T("ポーズ"), T("動き"), T("体型"), T("色・質感"), T("ドット絵"), T("情報")}
	tabs := rect{r.x, r.y + 6*u.k, r.w - 8*u.k, math.Round(28 * u.k)}
	for i, q := range tabs.cols(len(names), 2*u.k) {
		c := cDim
		if a.m == nil {
			c = cOff
		} else if a.tab == i {
			c = cText
			u.box(rect{q.x, q.y + q.h - 3*u.k, q.w, 3 * u.k}, cAccent, 0, 0)
		} else if u.hot(q) {
			c = cText
		}
		u.center(q, names[i], c)
		if u.click("tab"+names[i], q) && a.m != nil {
			a.tab, u.again = i, true
		}
	}
	if a.m == nil {
		return
	}
	top := tabs.h + 14*u.k
	u.at = rect{r.x + 4*u.k, r.y + top, r.w - 12*u.k, r.h - top - 8*u.k}
	body := u.at
	[]func(rect){a.facePanel, a.posePanel, a.motionPanel, a.bodyPanel, a.materialPanel, a.pixelPanel, a.infoPanel}[a.tab](body)
}

// 下端に固定する部分の高さを除いた範囲
func above(r rect, h float64) rect { r.h -= h; return r }

// ---- 表情 ----

func (a *app) facePanel(r rect) {
	u, m := a.u, a.m
	foot := math.Round(64 * u.k)
	end := u.scrollArea("face", above(r, foot))
	u.heading(T("表情"))
	for _, n := range m.exprNames {
		if v, ok := u.slider("expr "+n, n, m.weights[n], 0, 1, 2, true); ok {
			a.edit("expr " + n)
			m.weights[n] = v
		}
	}
	c := u.row(28).cols(2, 6*u.k)
	if u.button("clear face", c[0], T("すべて 0 に戻す"), true) {
		a.edit("")
		clear(m.weights)
		clear(m.raw)
	}
	if u.button("delete face", c[1], T("表情を削除…"), len(m.exprNames) > 0) {
		var items []menuItem
		for _, n := range m.exprNames {
			items = append(items, menuItem{n, "", false, func() {
				a.edit("")
				m.deleteExpression(n)
				a.say(T("表情を削除しました: ") + n + T(" (元に戻せます)"))
			}})
		}
		u.openMenu(c[1], items)
	}
	u.heading(T("モーフを直接調整"))
	a.filter, _ = u.edit("filter", u.row(26), a.filter, T("名前で絞り込み"), true)
	want := strings.ToLower(a.filter)
	for i, x := range a.morphs {
		if !strings.Contains(strings.ToLower(x.name), want) {
			continue
		}
		if v, ok := u.slider("morph "+strconv.Itoa(i), x.name, m.raw[x.id], 0, 1, 2, true); ok {
			a.edit(fmt.Sprint("morph ", x.id))
			m.raw[x.id] = v
		}
	}
	end()
	u.at = rect{r.x, r.y + r.h - foot + 8*u.k, r.w, foot}
	u.label(u.row(20), T("今の顔を表情として登録 (同じ名前があれば上書き)"), cDim)
	q := u.row(28)
	b := rect{q.x + q.w - 80*u.k, q.y, 80 * u.k, q.h}
	q.w -= 86 * u.k
	a.newName, _ = u.edit("new name", q, a.newName, T("表情の名前"), true)
	if u.button("register", b, T("登録"), strings.TrimSpace(a.newName) != "") {
		a.register(strings.TrimSpace(a.newName))
	}
}

func (a *app) register(name string) {
	a.edit("")
	a.m.setExpression(name, a.m.currentBinds())
	clear(a.m.raw)
	clear(a.m.weights)
	a.m.weights[name] = 1
	a.newName = ""
	a.say(T("表情を登録しました: ") + name)
}

// ---- ポーズ ----

func (a *app) boneListH() float64 { return math.Max(80*a.u.k, a.screen.h-358*a.u.k) - 6*a.u.k }

func (a *app) posePanel(r rect) {
	u, m := a.u, a.m
	q := u.row(0)
	q.h = a.boneListH() + 6*u.k
	u.at.y += q.h + 4*u.k
	if i := u.list("bones", q, len(a.bones), slices.Index(a.bones, a.bone), func(i int, r rect) { u.label(r, boneLabel(a.bones[i]), cText) }); i >= 0 {
		a.bone = a.bones[i]
	}
	link := !a.fixed
	if u.check("link", u.row(24), T("体を連動させる (足は地面に残し、届かない分は背骨と腰で補う)"), &link) {
		a.fixed = !link
	}
	node := m.human[a.bone]
	e := m.relQ(node).euler()
	if a.euler != nil { // 角度の組は一意でないので、入力した組のままなら保つ
		p, q := eulerQ(*a.euler), m.relQ(node)
		if math.Abs(p[0]*q[0]+p[1]*q[1]+p[2]*q[2]+p[3]*q[3]) > 1-1e-9 {
			e = *a.euler
		}
	}
	for i, n := range []string{T("X 回転"), T("Y 回転"), T("Z 回転")} {
		v := e[i]
		if math.Abs(v) < .05 {
			v = 0
		}
		if v, ok := u.slider("rot"+n, n, v, -180, 180, 1, true); ok {
			a.stopWalk()
			a.edit("pose " + a.bone)
			e[i] = v
			a.euler = &e
			m.setRelQ(node, eulerQ(e))
		}
	}
	c := u.row(28).cols(3, 6*u.k)
	if u.button("bone zero", c[0], T("このボーンを戻す"), true) {
		a.stopWalk()
		a.edit("")
		m.setRelQ(node, quat{0, 0, 0, 1})
	}
	if u.button("pose zero", c[1], T("全身を戻す"), true) {
		a.stopWalk()
		a.edit("")
		m.reset()
		a.restartSprings()
	}
	if u.button("arms", c[2], T("腕を下ろす"), true) {
		a.stopWalk()
		a.edit("")
		for i, b := range []string{"rightUpperArm", "leftUpperArm"} {
			if n, ok := m.human[b]; ok {
				m.setRelQ(n, quat{0, 0, 0, 1})
				m.rotate(b, vec3{0, 1, 0}, cfg.ArmDown*float64(1-2*i))
			}
		}
	}
	c = u.row(28).cols(2, 6*u.k)
	if u.button("pose open", c[0], T("ポーズを開く…"), true) {
		a.later(func() {
			if f := chooseFile(false, T("ポーズを開く"), "", T("ポーズ"), "*.json"); f != "" {
				a.openPose(f)
			}
		})
	}
	if u.button("pose save", c[1], T("ポーズを保存…"), true) {
		a.later(func() {
			a.stopWalk()
			if f := chooseFile(true, T("ポーズを保存"), "pose.json", T("ポーズ"), "*.json"); f != "" {
				if err := saveJSON(f, m.getPose()); err != nil {
					a.fail(T("保存できませんでした"), err)
				} else {
					a.say(T("保存しました: ") + f)
				}
			}
		})
	}
	u.para(T("ポーズは VRM には保存されません (T ポーズで保存する決まりのため)。JSON に保存すると vrmdot --pose で使えます。"), cDim)
}

func (a *app) openPose(path string) {
	p, err := loadPose(path)
	if err != nil {
		a.fail(T("開けませんでした"), err)
		return
	}
	a.stopWalk()
	a.edit("")
	a.m.applyPose(p)
	clear(a.m.weights)
	for k, v := range p.Expressions {
		if _, ok := a.m.expr[k]; ok {
			a.m.weights[k] = v
		}
	}
	a.restartSprings()
}

// ---- 体型 ----

func (a *app) bodyPanel(r rect) {
	u, m := a.u, a.m
	defer u.scrollArea("body", r)()
	change := func(key string, v map[string]float64) {
		a.stopWalk()
		a.edit(key)
		m.setBodies(v)
		a.restartSprings()
	}
	heads, height := m.proportion()
	u.heading(T("頭身"))
	if v, ok := u.slider("heads", T("頭身"), heads, 1.8, 8.5, 1, true); ok {
		change("body heads", m.balanceFor(v))
	}
	c := u.row(28).cols(5, 4*u.k)
	for i, p := range []struct {
		name  string
		heads float64
	}{{T("2 頭身"), 2}, {"2.5", 2.5}, {"3", 3}, {"4.5", 4.5}, {T("元の比率"), 0}} {
		if u.button("heads "+p.name, c[i], p.name, true) {
			if p.heads == 0 {
				change("", balance(0))
			} else {
				change("", m.balanceFor(p.heads))
			}
		}
	}
	u.para(fmt.Sprintf(T("%.1f 頭身 / 身長 %.2f m。下の各部分をまとめて動かします。ちびのドット絵は「ドット絵」タブで「通常頭身」を選ぶと、この体型のまま書き出せます。"), heads, height), cDim)
	for _, g := range []string{groupBalance, groupFigure} {
		u.heading(T(g))
		for _, p := range bodyParams {
			if p.group != g {
				continue
			}
			if v, ok := u.wideSlider("body "+p.name, T(p.name), m.bodyValue(p.name), p.lo, p.hi, p.least(), 10, 2, true); ok {
				change("body "+p.name, map[string]float64{p.name: v})
			}
		}
	}
	u.gap(4)
	if u.button("body zero", u.row(28), T("体型をすべて元に戻す"), true) {
		v := map[string]float64{}
		for _, p := range bodyParams {
			v[p.name] = p.plain
		}
		change("", v)
	}
	u.gap(4)
	u.para(T("右の数値をクリックすると、つまみの範囲を超えて 10 まで入力できます。"), cDim)
	u.para(T("足元の高さは自動で合わせます。保存時に頂点と骨へ書き込むので、他のソフトでも同じ体型で開けます。服や揺れものも一緒に変わります。"), cDim)
}

// ---- 動き ----

func (a *app) motionPanel(r rect) {
	u := a.u
	q := u.row(230)
	if i := u.list("motions", q, len(a.motions), a.motion, func(i int, r rect) {
		s := T(a.motions[i].name)
		if a.motions[i].clip != nil {
			s += fmt.Sprintf(T("   (ファイル、%.1f 秒)"), a.motions[i].seconds)
		}
		u.label(r, s, cText)
	}); i >= 0 {
		a.motion = i
		a.stopWalk()
		a.startWalk()
	}
	mo := a.motions[a.motion]
	c := u.row(30).cols(2, 6*u.k)
	if u.toggle("play", c[0], map[bool]string{true: T("停止"), false: T("再生")}[a.walking], a.walking, true) {
		if a.walking {
			a.stopWalk()
		} else {
			a.startWalk()
		}
	}
	if u.toggle("pause", c[1], T("一時停止"), a.walking && a.paused, a.walking) {
		a.paused = !a.paused
	}
	if v, ok := u.slider("seek", T("位置"), a.walkTime, 0, 1, 2, true); ok {
		if !a.walking {
			a.startWalk()
		}
		a.walkTime, a.paused = v, true
	}
	if v, ok := u.slider("speed", T("速さ"), a.speed, .1, 3, 2, true); ok {
		a.speed = v
	}
	if mo.clip != nil {
		u.check("travel", u.row(24), T("前後左右の移動も再現する"), &mo.travel)
	}
	if u.button("motion pose", u.row(28), T("今の瞬間をポーズにする"), a.walking) {
		p, q := a.m.getPose(), a.m.overlay
		a.stopWalk()
		a.edit("")
		a.m.applyPose(p)
		for k, v := range q {
			a.m.weights[k] = v
		}
		a.restartSprings()
	}
	if u.button("motion open", u.row(28), T("モーションファイルを開く…"), true) {
		a.later(func() {
			if f := chooseFile(false, T("モーションを開く"), "", T("モーション"), "*.vrma;*.bvh"); f != "" {
				a.openMotion(f)
			}
		})
	}
	u.para(T("VRM アニメーション (.vrma) と BVH (.bvh) を読めます。画面へのドロップでも開きます。体型や頭身が違っても、骨の向きと腰の高さを合わせて再生します。"), cDim)
	u.para(T("ドット絵にする動きは「ドット絵」タブで選びます。"), cDim)
}

func (a *app) openMotion(path string) {
	if a.m == nil {
		messageBox(T("モーションを開けません"), T("先に VRM を開いてください"), 0x10)
		return
	}
	mo, err := loadMotion(path)
	if err != nil {
		a.fail(T("開けませんでした"), fmt.Errorf("%s\n\n%w", path, err))
		return
	}
	for n, id := 2, mo.id; slices.ContainsFunc(a.motions, func(x *motion) bool { return x.id == mo.id }); n++ {
		mo.id = fmt.Sprintf("%s_%d", id, n)
	}
	mo.name = mo.id
	a.stopWalk()
	a.motions = append(a.motions, mo)
	a.motion, a.tab = len(a.motions)-1, tabMotion
	a.u.reveal("motions", 220*a.u.k, a.motion)
	a.startWalk()
	a.say(T("モーションを開きました: ") + mo.name)
}

// ---- 色・質感 ----

type thumbnail struct {
	stale bool
	small *pixels
	shown [3]float64
	tex   texture
	objs  group
}

func (a *app) parts(mat int) (ids []partID) {
	for _, p := range a.m.prims {
		if p.material == mat {
			ids = append(ids, p.id)
		}
	}
	return
}

func srgb3(c []float64) [3]float64 { return [3]float64{toSRGB(c[0]), toSRGB(c[1]), toSRGB(c[2])} }

func (a *app) colorRow(name string, c [3]float64, set func([3]float64)) {
	u := a.u
	r := u.row(26)
	u.label(r.cut(120*u.k), name, cText)
	r.x += 6 * u.k
	r.w -= 6 * u.k
	v := rgbColor(c)
	u.box(r, v, 4*u.k, 0)
	u.box(r, cLine, 4*u.k, 1)
	t := tone(0xFFFFFFFF)
	if .3*c[0]+.59*c[1]+.11*c[2] > .5 {
		t = 0x000000FF
	}
	u.center(r, fmt.Sprintf("#%06x", uint32(v>>8)), t)
	if u.click("color "+name, r) {
		a.later(func() {
			if n, ok := chooseColor(c); ok && rgbColor(n) != rgbColor(c) {
				set(n)
			}
		})
	}
}

func (a *app) materialPanel(r rect) {
	u, m := a.u, a.m
	u.para(T("チェックを外すと非表示 (保存すると、そのパーツの面は削除されます)"), cDim)
	q := u.row(190)
	hit := u.list("mats", q, len(m.materials), a.mat, func(i int, r rect) {
		ids := a.parts(i)
		shown := len(ids) == 0 || slices.ContainsFunc(ids, func(p partID) bool { return !m.hidden[p] })
		c := cText
		if !shown {
			c = cOff
		}
		if u.check("show"+strconv.Itoa(i), r.cut(22*u.k), "", &shown) {
			a.edit("")
			for _, p := range ids {
				if shown {
					delete(m.hidden, p)
				} else {
					m.hidden[p] = true
				}
			}
		}
		u.label(r, strings.ReplaceAll(m.materials[i].name, " (Instance)", ""), c)
	})
	if hit >= 0 {
		a.mat, a.hsv, a.thumb.stale = hit, [3]float64{0, 1, 1}, true
	}
	if a.mat >= len(m.materials) {
		return
	}
	rest := rect{u.at.x, u.at.y, u.at.w, r.y + r.h - u.at.y}
	defer u.scrollArea("material", rest)()
	i, x := a.mat, m.materials[a.mat]
	set := func(field string, v ...float64) {
		a.edit(fmt.Sprint("mat ", i, field))
		m.setMaterial(i, field, v...)
	}
	color := func(field string) func([3]float64) { return func(c [3]float64) { set(field, c[:]...) } }
	a.colorRow(T("基本色"), srgb3(x.color[:]), color("color"))
	if x.mtoon {
		a.colorRow(T("陰の色"), srgb3(x.shade[:]), color("shade"))
		a.colorRow(T("輪郭線の色"), srgb3(x.line[:]), color("line"))
	}
	for _, s := range []struct {
		name, field  string
		v, lo, hi, k float64
	}{{T("輪郭線 mm"), "lineWidth", x.lineWidth, 0, 5, .001}, {T("透過しきい値"), "cutoff", x.cutoff, 0, 1, 1},
		{T("陰の位置"), "shift", x.shift, -1, 1, 1}, {T("陰の硬さ"), "toony", x.toony, 0, 1, 1}} {
		if v, ok := u.slider(s.field, s.name, s.v/s.k, s.lo, s.hi, 2, s.field == "cutoff" || x.mtoon); ok {
			set(s.field, v*s.k)
		}
	}
	u.heading(T("テクスチャ"))
	if x.image < 0 {
		u.para(T("テクスチャなし"), cDim)
		return
	}
	a.drawThumb(u.row(170), x.image)
	for k, n := range []string{T("色相"), T("彩度"), T("明度")} {
		lo, hi, digits := 0., 3., 2
		if k == 0 {
			lo, hi, digits = -180, 180, 0
		}
		if v, ok := u.slider("hsv"+n, n, a.hsv[k], lo, hi, digits, true); ok {
			a.hsv[k] = v
		}
	}
	u.check("both", u.row(22), T("陰用テクスチャにも適用"), &a.alsoDark)
	u.check("only", u.row(22), T("このマテリアルだけに適用 (共用画像は複製)"), &a.only)
	if u.button("apply", u.row(28), T("色調整を適用"), a.hsv != [3]float64{0, 1, 1}) {
		a.applyHSV()
	}
	c := u.row(28).cols(2, 6*u.k)
	if u.button("replace", c[0], T("画像を差し替え…"), true) {
		a.later(func() {
			if f := chooseFile(false, T("差し替える画像"), "", T("画像"), "*.png;*.jpg;*.jpeg"); f != "" {
				a.replaceImage(f)
			}
		})
	}
	if u.button("export", c[1], T("画像を書き出し…"), true) {
		a.later(func() {
			f := chooseFile(true, T("画像を書き出し"), x.name+".png", "PNG", "*.png")
			if f == "" {
				return
			}
			p, err := m.pixelsOf(x.image)
			if err == nil {
				err = writePNG(f, p)
			}
			if err != nil {
				a.fail(T("書き出せませんでした"), err)
			} else {
				a.say(T("保存しました: ") + f)
			}
		})
	}
}

func (a *app) drawThumb(r rect, img int) {
	u, t := a.u, &a.thumb
	if t.stale {
		t.stale, t.small, t.shown = false, nil, [3]float64{-999}
		if p, err := a.m.pixelsOf(img); err == nil {
			t.small = p.shrink(256)
		}
	}
	if t.small == nil {
		u.center(r, T("画像を読めません"), cDim)
		return
	}
	if t.shown != a.hsv {
		t.shown = a.hsv
		t.objs.release()
		back := recordTo(&t.objs)
		p := t.small.adjust(a.hsv[0], a.hsv[1], a.hsv[2])
		t.tex = newTexture(p.w, p.h, rgba8, rgbaFmt, ubyteT, linearF, unsafe.Pointer(&p.rgba[0]))
		back()
	}
	k := math.Min(r.w/float64(t.tex.w), r.h/float64(t.tex.h))
	w, h := float64(t.tex.w)*k, float64(t.tex.h)*k
	q := rect{r.x + (r.w-w)/2, r.y + (r.h-h)/2, w, h}
	u.box(q, 0x5A6E5AFF, 0, 0)
	u.image(t.tex, q, 0, 0, 1, 1)
}

// 編集対象の画像番号。基本テクスチャが先頭
func (a *app) targets() []int {
	x := a.m.materials[a.mat]
	out := []int{x.image}
	if a.alsoDark && x.mtoon && x.shadeImg >= 0 && x.shadeImg != x.image {
		// 1x1 などのダミー画像や共用の白画像には触らない
		if p, err := a.m.pixelsOf(x.shadeImg); err == nil && min(p.w, p.h) > 8 {
			out = append(out, x.shadeImg)
		}
	}
	return out
}

func (a *app) changeImages(f func(*pixels) *pixels) error {
	m := a.m
	images := a.targets()
	var made []*pixels
	for _, i := range images {
		p, err := m.pixelsOf(i)
		if err != nil {
			return err
		}
		made = append(made, f(p))
	}
	a.edit("")
	for k, i := range images {
		if a.only {
			i = m.isolate(a.mat, i)
		}
		m.images[i] = made[k]
	}
	a.hsv = [3]float64{0, 1, 1}
	a.changed()
	return nil
}

func (a *app) applyHSV() {
	h := a.hsv
	if err := a.changeImages(func(p *pixels) *pixels { return p.adjust(h[0], h[1], h[2]) }); err != nil {
		a.say(T("画像を読めません: ") + err.Error())
	}
}

func (a *app) replaceImage(path string) {
	p, err := readImage(path)
	if err == nil {
		err = a.changeImages(func(*pixels) *pixels { return p })
	}
	if err != nil {
		a.fail(T("差し替えられませんでした"), err)
	}
}

// ---- ドット絵 ----

type sheet struct {
	name    string
	seconds float64 // 1 周の長さ
	tex     texture
	objs    *group // 同じ画像を使う動きのうち、最初の 1 つだけが持つ
	grid    grid
	part    int // 1 枚の中で何番目の動きか
}

const allDirs = 99

func (a *app) pixelPanel(r rect) {
	u := a.u
	defer u.scrollArea("pixel", r)()
	line := func(name string) rect {
		q := u.row(26)
		u.label(q.cut(64*u.k), name, cText)
		return q
	}
	option := func(q rect, key, name string) {
		v := a.opts[key]
		if u.check("opt"+key, q, name, &v) {
			a.opts[key] = v
		}
	}
	c := line(T("頭身##row")).cols(2, 6*u.k)
	option(c[0], "normal", T("通常頭身"))
	option(c[1], "chibi", T("ちび"))
	a.sheetPanel(line)
	u.label(u.row(20), T("動き"), cDim)
	for i := 0; i < len(a.motions); i += 3 {
		c := u.row(24).cols(3, 6*u.k)
		for k, mo := range a.motions[i:min(i+3, len(a.motions))] {
			option(c[k], "motion "+mo.id, T(mo.name))
		}
	}
	if v, ok := u.wideSlider("frames", T("動きのコマ数"), float64(a.spec.Frames), 2, 16, 2, 32, 0, a.spec.Idle != "only"); ok {
		a.spec.Frames = int(v)
	}
	a.choose(line(T("待機コマ")), "idle", &a.spec.Idle, [][2]string{{"first", T("左端")}, {"middle", T("まん中")}, {"none", T("なし")}, {"only", T("待機だけ")}})
	a.arrangePanel(line)
	a.colors, _ = u.slider("colors", T("色数"), a.colors, 6, 64, 0, a.spec.Palette == "")
	a.paletteRow(line(T("パレット")))
	option(u.row(24), "pose", T("待機コマに今のポーズを使う"))
	option(u.row(24), "noeyes", T("目のドットを描かない (目を閉じた表情用)"))
	q := line(T("出力先"))
	b := rect{q.x + q.w - 34*u.k, q.y, 34 * u.k, q.h}
	q.w -= 40 * u.k
	a.out, _ = u.edit("out", q, a.out, T("フォルダ"), true)
	if u.button("browse", b, "…", true) {
		a.later(func() {
			if d := chooseFolder(T("出力先のフォルダ")); d != "" {
				a.out = d
			}
		})
	}
	s := T("▸ 動きと塗りの調整")
	if a.detail {
		s = T("▾ 動きと塗りの調整")
	}
	if q := u.row(24); u.click("detail", q) {
		a.detail = !a.detail
		u.again = true
	} else {
		c := cDim
		if u.hot(q) {
			c = cText
		}
		u.label(q, s, c)
	}
	if a.detail {
		a.settingsPanel()
	}
	u.gap(4)
	c = u.row(34).cols(2, 6*u.k)
	if u.toggle("shoot", c[0], T("ドット絵を書き出す"), !a.busy, !a.busy) {
		a.busy, a.status, u.again = true, T("書き出し中…"), true
		a.w.later(func() { a.w.frame(); a.guard(a.shoot); a.busy = false })
	}
	if u.button("explore", c[1], T("出力先を開く"), isDir(a.out)) {
		openInExplorer(a.out)
	}
	u.para(a.status, cDim)
	if len(a.sheets) == 0 {
		return
	}
	c = u.row(28).cols(2, 6*u.k)
	if u.button("sheet", c[0], a.sheets[a.sheet].name+"  ▾", true) {
		var items []menuItem
		for i, s := range a.sheets {
			items = append(items, menuItem{s.name, "", i == a.sheet, func() { a.sheet = i }})
		}
		u.openMenu(c[0], items)
	}
	dirs := a.sheets[a.sheet].grid.dirs
	if a.dir >= len(dirs) {
		a.dir = allDirs
	}
	name := func(d int) string {
		if d == allDirs {
			return fmt.Sprintf(T("%d 方向すべて"), len(dirs))
		}
		return dirLabel(dirs[d])
	}
	if u.button("dir", c[1], name(a.dir)+"  ▾", true) {
		var items []menuItem
		for d := range dirs {
			items = append(items, menuItem{name(d), "", d == a.dir, func() { a.dir = d }})
		}
		items = append(items, menuItem{name(allDirs), "", a.dir == allDirs, func() { a.dir = allDirs }})
		u.openMenu(c[1], items)
	}
	a.playSheet(u.row(300))
}

// いくつかの中から 1 つを選ぶボタンの列
func (a *app) choose(q rect, id string, v *string, items [][2]string) {
	for i, c := range q.cols(len(items), 4*a.u.k) {
		if a.u.toggle(id+" "+items[i][0], c, items[i][1], *v == items[i][0], true) {
			*v = items[i][0]
			a.u.again = true
		}
	}
}

func joinInts(v []int) string { return strings.Trim(fmt.Sprint(v), "[]") }

// 大きさ・向き・カメラ
func (a *app) sheetPanel(line func(string) rect) {
	u, s := a.u, &a.spec
	q := line(T("プリセット"))
	name := T("自分で設定")
	for _, p := range presets {
		x := p.spec
		x.Palette = s.Palette
		if reflect.DeepEqual(x, *s) {
			name = T(p.name)
		}
	}
	if u.button("preset", q, name+"  ▾", true) {
		var items []menuItem
		for _, p := range presets {
			items = append(items, menuItem{T(p.name), "", T(p.name) == name, func() {
				keep := s.Palette
				*s = p.spec.clone()
				s.Palette, a.status = keep, ""
			}})
		}
		items = append(items, menuItem{T("ファイルから開く…"), "", false, func() {
			a.later(func() {
				if f := chooseFile(false, T("プリセットを開く"), "", T("プリセット"), "*.json"); f != "" {
					if x, err := findPreset(f); err != nil {
						a.fail(T("開けませんでした"), err)
					} else {
						*s = x
					}
				}
			})
		}}, menuItem{T("ファイルに保存…"), "", false, func() {
			a.later(func() {
				if f := chooseFile(true, T("プリセットを保存"), "preset.json", T("プリセット"), "*.json"); f != "" {
					if err := saveJSON(f, *s); err != nil {
						a.fail(T("保存できませんでした"), err)
					}
				}
			})
		}})
		u.openMenu(q, items)
	}
	q = line(T("身長 px"))
	half := q.cut((q.w - 70*u.k) / 2)
	if t, ok := u.edit("sizes", half, joinInts(s.Sizes), "48 64 96", false); ok {
		if v, err := parseSizes(words(t)); err != nil {
			a.status = err.Error()
		} else {
			s.Sizes, a.status = v, ""
		}
	}
	q.cut(8 * u.k)
	u.label(q.cut(62*u.k), T("コマ px"), cText)
	cell := ""
	if s.Cell[1] > 0 {
		cell = fmt.Sprintf("%dx%d", s.Cell[0], s.Cell[1])
	}
	if t, ok := u.edit("cell", q, cell, T("自動 (例 48x64)"), false); ok {
		if v, err := parseCell(t); err != nil {
			a.status = err.Error()
		} else {
			s.Cell, a.status = v, ""
		}
	}
	q = line(T("向き"))
	b := rect{q.x + q.w - 34*u.k, q.y, 34 * u.k, q.h}
	q.w -= 40 * u.k
	var labels []string
	for _, d := range s.Dirs {
		labels = append(labels, dirLabel(d))
	}
	if n := len(s.Dirs); lang != "ja" && n >= 8 && slices.Equal(s.Dirs, evenDirs(n)) { // 英語の名前は長くて入り切らない
		labels = []string{strconv.Itoa(n)}
	}
	if t, ok := u.edit("dirs", q, strings.Join(labels, " "), T("下 左 右 上"), false); ok {
		if v, err := parseDirs(words(t)); err != nil {
			a.status = err.Error()
		} else {
			s.Dirs, a.status = v, ""
		}
	}
	if u.button("dirs menu", b, "▾", true) {
		var items []menuItem
		for _, x := range []struct {
			name string
			dirs []float64
		}{{T("正面だけ"), evenDirs(1)}, {T("右向きだけ"), []float64{90}}, {T("右・左"), evenDirs(2)}, {T("4 方向 (下 右 上 左)"), evenDirs(4)},
			{T("4 方向 (下 左 右 上: ツクールの順)"), []float64{0, 270, 90, 180}}, {T("斜め 4 方向"), []float64{45, 315, 135, 225}}, {T("8 方向"), evenDirs(8)}, {T("16 方向"), evenDirs(16)}} {
			items = append(items, menuItem{x.name, "", slices.Equal(x.dirs, s.Dirs), func() { s.Dirs = x.dirs }})
		}
		u.openMenu(b, items)
	}
	a.choose(line(T("写す範囲")), "framing", &s.Framing, [][2]string{{"full", T("全身")}, {"bust", T("上半身")}, {"face", T("顔")}})
	if v, ok := u.slider("elev", T("見下ろす角度"), s.Elev, 0, 80, 0, true); ok {
		s.Elev = v
	}
}

// シートの並べ方と、一緒に書き出すもの
func (a *app) arrangePanel(line func(string) rect) {
	u, s := a.u, &a.spec
	c := u.row(24).cols(2, 6*u.k)
	u.check("joined", c[0], T("動きを 1 枚にまとめる"), &s.Joined)
	u.check("swap", c[1], T("縦横を入れ替える"), &s.Swap)
	c = u.row(24).cols(2, 6*u.k)
	u.check("json", c[0], T("JSON (Aseprite 形式)"), &s.JSON)
	u.check("split", c[1], T("1 コマずつの PNG も"), &s.Split)
	u.check("gif", u.row(24), T("動く GIF も (動きと向きごと)"), &s.GIF)
	if s.GIF {
		if v, ok := u.slider("gifscale", T("GIF の拡大率"), float64(s.GIFScale), 1, 8, 0, true); ok {
			s.GIFScale = int(v)
		}
		back := "color"
		if s.GIFBack == "" {
			back = "none"
		}
		was := back
		a.choose(line(T("GIF の背景")), "gifback", &back, [][2]string{{"none", T("透明")}, {"color", T("色を付ける")}})
		if back != was {
			if s.GIFBack = ""; back == "color" {
				s.GIFBack = "#ffffff"
			}
		}
		if c, err := parseColor(s.GIFBack); err == nil {
			a.colorRow(T("GIF の背景色"), c, func(c [3]float64) { s.GIFBack = fmt.Sprintf("#%06x", uint32(rgbColor(c)>>8)) })
		}
	}
	for _, x := range []struct {
		id, name string
		v        *int
	}{{"margin", T("外側の余白 px"), &s.Margin}, {"gap", T("コマの間 px"), &s.Gap}} {
		if v, ok := u.wideSlider(x.id, x.name, float64(*x.v), 0, 16, 0, 64, 0, true); ok {
			*x.v = int(v)
		}
	}
	if t, ok := u.edit("prefix", line(T("名前の頭")), s.Prefix, T("ファイル名の頭に付ける文字 (なし)"), false); ok {
		s.Prefix = strings.TrimSpace(t)
	}
}

func (a *app) paletteRow(q rect) {
	u := a.u
	b := q.cut(q.w - 74*u.k)
	name := T("自動で選ぶ")
	if a.spec.Palette != "" {
		name = filepath.Base(a.spec.Palette)
	}
	u.label(b, name, cText)
	c := q.cols(2, 6*u.k)
	if u.button("palette", c[0], "…", true) {
		a.later(func() {
			if f := chooseFile(false, T("使う色のパレット"), "", T("パレット"), "*.gpl;*.hex;*.png"); f != "" {
				if p, err := loadPalette(f); err != nil {
					a.fail(T("開けませんでした"), err)
				} else {
					a.spec.Palette, a.status = f, fmt.Sprintf(T("%s (%d 色) だけを使います"), filepath.Base(f), len(p))
				}
			}
		})
	}
	if u.button("palette off", c[1], "×", a.spec.Palette != "") {
		a.spec.Palette = ""
	}
}

func isDir(p string) bool { st, err := os.Stat(p); return p != "" && err == nil && st.IsDir() }

func (a *app) settingsPanel() {
	u := a.u
	for _, x := range []struct {
		name   string
		v      *float64
		lo, hi float64
		digits int
	}{{T("歩幅 (度)"), &cfg.Stride, 0, 60, 0}, {T("膝の曲げ (度)"), &cfg.Knee, 0, 100, 0}, {T("腕の振り (度)"), &cfg.Arm, 0, 80, 0},
		{T("腕を下ろす (度)"), &cfg.ArmDown, 0, 90, 0}, {T("上半身のひねり"), &cfg.Twist, 0, 30, 0}, {T("前かがみ (度)"), &cfg.Lean, -10, 30, 0},
		{T("ちび: 頭の倍率"), &cfg.ChibiHead, 1, 3, 2}, {T("ちび: 体の縦"), &cfg.ChibiBody, .3, 1, 2}, {T("陰の広さ"), &cfg.ShadeLimit, -1, 1, 2}} {
		if v, ok := u.slider("cfg"+x.name, x.name, *x.v, x.lo, x.hi, x.digits, true); ok {
			*x.v = v
		}
	}
	a.colorRow(T("陰に掛ける色"), srgb3(cfg.Shade[:]), func(c [3]float64) { cfg.Shade = [3]float64{toLinear(c[0]), toLinear(c[1]), toLinear(c[2])} })
	l := cfg.Line
	a.colorRow(T("縁取りの色"), [3]float64{float64(l[0]) / 255, float64(l[1]) / 255, float64(l[2]) / 255}, func(c [3]float64) {
		for i := range c {
			cfg.Line[i] = uint8(math.Round(c[i] * 255))
		}
	})
	c := u.row(28).cols(3, 6*u.k)
	if u.button("cfg reset", c[0], T("標準に戻す"), cfg != defaults) {
		cfg = defaults
	}
	if u.button("cfg open", c[1], T("設定を開く…"), true) {
		a.later(func() {
			if f := chooseFile(false, T("設定を開く"), "", T("設定"), "*.json"); f != "" {
				if err := loadSettings(f); err != nil {
					a.fail(T("開けませんでした"), err)
				}
			}
		})
	}
	if u.button("cfg save", c[2], T("設定を保存…"), true) {
		a.later(func() {
			if f := chooseFile(true, T("設定を保存"), "settings.json", T("設定"), "*.json"); f != "" {
				if err := saveJSON(f, cfg); err != nil {
					a.fail(T("保存できませんでした"), err)
				}
			}
		})
	}
	u.para(T("「動きを再生」と「ドット絵用の陰影」で確認できます。保存した設定は vrmdot --config で使えます。"), cDim)
}

// 編集中の状態をそのまま撮影する
func (a *app) shoot() {
	m := a.m
	o := options{sheetSpec: a.spec.clone(), out: strings.TrimSpace(a.out), colors: int(a.colors), eyes: !a.opts["noeyes"]}
	for _, v := range []string{"normal", "chibi"} {
		if a.opts[v] {
			o.variants = append(o.variants, v)
		}
	}
	for _, x := range a.motions {
		if a.opts["motion "+x.id] {
			o.motions = append(o.motions, x)
		}
	}
	if len(o.variants) == 0 || len(o.motions) == 0 || o.out == "" {
		a.status = T("頭身・動き・出力先を指定してください")
		return
	}
	if _, err := o.check(len(o.motions)); err != nil {
		a.status = err.Error()
		return
	}
	a.stopWalk()
	begin := time.Now()
	keep := [3]any{slices.Clone(m.t), slices.Clone(m.q), slices.Clone(m.s)}
	defer func() {
		a.putPose(keep)
		a.restartSprings()
	}()
	a.status = T("失敗しました")
	var custom *pose
	if a.opts["pose"] {
		custom = m.getPose()
	}
	for _, j := range a.springJoints() {
		m.q[j] = m.restQ[j]
	}
	wait, err := capture(a.r, m, o, custom, func(string) {})
	var files []*sheetFile
	if err == nil {
		files, err = wait()
	}
	if err != nil {
		a.status = T("失敗しました: ") + err.Error()
		return
	}
	a.status = fmt.Sprintf(T("完了 (%.1f 秒): %s"), time.Since(begin).Seconds(), o.out)
	if err := a.loadSheets(files); err != nil {
		a.status = T("シートを読めません: ") + err.Error()
	}
}

func (a *app) springJoints() (out []int) {
	if a.springs != nil {
		for _, j := range a.springs.joints {
			out = append(out, j.node)
		}
	}
	return
}

func (a *app) loadSheets(files []*sheetFile) error {
	last := ""
	if a.sheet < len(a.sheets) {
		last = a.sheets[a.sheet].name
	}
	for _, s := range a.sheets {
		s.objs.release()
	}
	a.sheets, a.sheet = nil, 0
	for _, f := range files {
		p, err := readImage(f.path)
		if err != nil {
			return err
		}
		objs := new(group)
		back := recordTo(objs)
		tex := newTexture(p.w, p.h, rgba8, rgbaFmt, ubyteT, nearest, unsafe.Pointer(&p.rgba[0]))
		back()
		for k, mo := range f.motions {
			s := sheet{name: filepath.Base(f.path), seconds: mo.seconds, tex: tex, objs: objs, grid: f.grid, part: k}
			if objs = new(group); len(f.motions) > 1 {
				s.name += " · " + T(mo.name)
			}
			if s.name == last {
				a.sheet = len(a.sheets)
			}
			a.sheets = append(a.sheets, s)
		}
	}
	return nil
}

func (a *app) playSheet(r rect) {
	u, s := a.u, a.sheets[a.sheet]
	g, t := s.grid, s.tex
	u.box(r, 0x5A6E5AFF, 4*u.k, 0)
	_, now := math.Modf(float64(time.Now().UnixMilli()) / 1000 / s.seconds)
	play := g.play()
	frame := play[min(int(now*float64(len(play))), len(play)-1)]
	first, n := 0, len(g.dirs)
	if a.dir < n {
		first, n = a.dir, 1
	}
	cw, ch := float64(g.cw), float64(g.ch)
	cols, z := 1, 0. // 一番大きく見える並べ方にする
	for c := 1; c <= n; c++ {
		if k := math.Min(r.w/(float64(c)*cw), r.h/(float64((n+c-1)/c)*ch)); k > z {
			cols, z = c, k
		}
	}
	if z > 1 {
		z = math.Floor(z)
	}
	rows := (n + cols - 1) / cols
	x0, y0 := math.Round(r.x+(r.w-cw*z*float64(cols))/2), math.Round(r.y+(r.h-ch*z*float64(rows))/2)
	w, h := float64(t.w), float64(t.h)
	for k := 0; k < n; k++ {
		px, py := g.at(s.part, first+k, frame)
		x, y := float64(px), float64(py)
		u.image(t, rect{x0 + float64(k%cols)*cw*z, y0 + float64(k/cols)*ch*z, cw * z, ch * z}, x/w, y/h, (x+cw)/w, (y+ch)/h)
	}
}

// ---- 情報 ----

func (a *app) infoPanel(r rect) {
	u, m := a.u, a.m
	defer u.scrollArea("info", r)()
	edit, license := m.meta()
	u.heading(T("モデル情報"))
	for _, f := range edit {
		q := u.row(26)
		u.label(q.cut(130*u.k), f.label, cText)
		if s, ok := u.edit("meta "+f.key, q, f.value, "", false); ok && s != f.value {
			a.edit("")
			m.setMeta(f.key, s)
		}
	}
	u.heading(T("ライセンス (表示のみ)"))
	for _, f := range license {
		u.label(u.row(18), f.label, cDim)
		u.at.x += 12 * u.k
		u.at.w -= 12 * u.k
		u.para(f.value, cText)
		u.at.x -= 12 * u.k
		u.at.w += 12 * u.k
	}
	u.heading(T("データ"))
	v, tri := "0.x", 0
	if m.v1 {
		v = "1.0"
	}
	for _, p := range m.prims {
		tri += len(p.indices) / 3
	}
	u.para(fmt.Sprintf(T("VRM %s / 三角形 %d / 頂点 %d\nノード %d / マテリアル %d / 画像 %d"), v, tri, a.verts, len(m.parent), len(m.materials), len(m.j.Images)), cText)
}
