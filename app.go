package main

// 編集・閲覧ソフト本体: 状態、履歴、ファイル、3D 画面

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"time"
)

type app struct {
	u *ui
	w *window
	r *renderer
	m *model

	savePath   string
	dirty      bool
	undos      []*snapshot
	redos      []*snapshot
	lastKey    string
	lastAt     time.Time
	message    string
	messageEnd time.Time

	view          view
	ortho         bool
	style         int
	outline, grid bool
	walking       bool    // 動きを再生中
	walkTime      float64 // 0..1
	paused        bool
	speed         float64
	motions       []*motion
	motion        int
	walkPose      [3]any // 再生前の姿勢
	springs       *springs
	lastFrame     time.Time
	drag          string
	dragFrom      [2]float64
	dragLast      [2]float64
	grab          *grab // つかんでいる関節
	fixed         bool  // 関節を動かしても、体のほかの部分を連動させない
	screen        rect  // 3D 画面

	tab      int
	panelW   float64
	bones    []string
	bone     string
	euler    *vec3
	filter   string
	newName  string
	morphs   []morphRow
	mat      int
	hsv      [3]float64
	alsoDark bool
	only     bool
	thumb    thumbnail
	verts    int
	opts     map[string]bool
	colors   float64
	spec     sheetSpec
	out      string
	detail   bool
	sheets   []sheet
	sheet    int
	dir      int
	status   string
	busy     bool
}

type morphRow struct {
	id   partID
	name string
}

func newApp(w *window) (*app, error) {
	r, err := newRenderer()
	if err != nil {
		return nil, err
	}
	u, err := newUI()
	if err != nil {
		return nil, err
	}
	a := &app{u: u, w: w, r: r, outline: true, grid: true, speed: 1, motions: slices.Clone(motions), spec: standard(), panelW: 460, alsoDark: true, only: true, colors: 24, dir: allDirs, hsv: [3]float64{0, 1, 1},
		opts:   map[string]bool{"normal": true, "chibi": true, "motion walk": true},
		status: T(firstStatus)}
	w.paint, w.drop = a.safeFrame, a.open
	a.home()
	return a, nil
}

// 想定外のエラーで黙って落ちないようにする
func (a *app) guard(f func()) {
	defer func() {
		if e := recover(); e != nil {
			a.u.active, a.u.focus, a.drag, a.grab = "", "", "", nil
			a.stopWalk()
			a.w.later(func() { messageBox(T("エラー"), fmt.Sprint(T("処理中に問題が起きました: "), e), 0x10) })
		}
	}()
	f()
}

func (a *app) safeFrame() { a.guard(a.frame) }

// ダイアログを開く処理など。今のフレームが終わってから実行する
func (a *app) later(f func()) { a.w.later(func() { a.guard(f) }) }

func (a *app) fail(title string, err error) { messageBox(title, err.Error(), 0x10) }

func (a *app) say(s string) { a.message, a.messageEnd = s, time.Now().Add(5*time.Second) }

// ---- 履歴 ----

func (a *app) snapshot() *snapshot {
	s := a.m.snapshot()
	if a.walking { // 再生中の姿勢は履歴に入れない
		s.t, s.q, s.s = a.walkPose[0].([]vec3), a.walkPose[1].([]quat), a.walkPose[2].([]vec3)
	}
	return s
}

// 変更の直前に呼ぶ。同じ key の連続操作 (スライダー) は 1 回にまとめる
func (a *app) edit(key string) {
	now := time.Now()
	if key == "" || key != a.lastKey || now.Sub(a.lastAt) > time.Second {
		if a.undos = append(a.undos, a.snapshot()); len(a.undos) > 50 {
			a.undos = slices.Delete(a.undos, 0, 1)
		}
	}
	a.lastKey, a.lastAt, a.redos = key, now, nil
	a.setDirty(true)
}

func (a *app) travel(from, to *[]*snapshot) {
	n := len(*from)
	if n == 0 || a.m == nil {
		return
	}
	a.stopWalk()
	*to = append(*to, a.snapshot())
	a.m.restore((*from)[n-1])
	*from = (*from)[:n-1]
	a.lastKey = ""
	a.setDirty(true)
	a.restartSprings()
	a.changed()
}

func (a *app) undo() { a.travel(&a.undos, &a.redos) }
func (a *app) redo() { a.travel(&a.redos, &a.undos) }

func (a *app) setDirty(on bool) {
	a.dirty = on
	a.setTitle()
}

func (a *app) setTitle() {
	s := "VRMViewer"
	if a.m != nil {
		p := a.savePath
		if p == "" {
			p = a.m.path
		}
		s = filepath.Base(p) + " - " + s
	}
	if a.dirty {
		s = "* " + s
	}
	a.w.title(s)
}

// 材質や画像が変わったあとに呼ぶ
func (a *app) changed() {
	a.mat = max(0, min(a.mat, len(a.m.materials)-1))
	a.thumb.stale = true
	if err := a.r.syncTextures(true); err != nil {
		a.say(T("画像を読めません: ") + err.Error())
	}
}

// ---- 動き ----

func (a *app) startWalk() {
	m := a.m
	a.walkPose = [3]any{slices.Clone(m.t), slices.Clone(m.q), slices.Clone(m.s)}
	a.walking, a.walkTime, a.paused = true, 0, false
}

func (a *app) stopWalk() {
	if a.walking {
		a.walking, a.m.overlay = false, nil
		a.putPose(a.walkPose)
		a.restartSprings()
	}
}

func (a *app) putPose(p [3]any) {
	copy(a.m.t, p[0].([]vec3))
	copy(a.m.q, p[1].([]quat))
	copy(a.m.s, p[2].([]vec3))
	a.m.dirty = true
}

func (a *app) toggleSprings() {
	if a.springs != nil {
		a.springs.reset()
		a.springs = nil
	} else {
		a.springs = newSprings(a.m)
	}
}

func (a *app) restartSprings() {
	if a.springs != nil {
		a.springs = newSprings(a.m)
	}
}

func (a *app) animate(dt float64) {
	if a.walking {
		mo := a.motions[a.motion]
		if !a.paused {
			a.walkTime = math.Mod(a.walkTime+dt*a.speed/mo.seconds, 1)
		}
		setPose(a.m, 1, mo, a.walkTime, nil)
	}
	if a.springs != nil {
		a.springs.step(dt)
	}
}

// ---- ファイル ----

// 未保存の変更を捨ててよいか
func (a *app) confirm() bool {
	if !a.dirty {
		return true
	}
	switch messageBox(T("未保存の変更"), T("変更を保存しますか?"), 0x33) {
	case 6:
		return a.save()
	case 7:
		return true
	}
	return false
}

func (a *app) openDialog() {
	if f := chooseFile(false, T("VRM を開く"), "", "VRM", "*.vrm;*.glb"); f != "" {
		a.open(f)
	}
}

func appDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

func (a *app) open(path string) {
	if isMotionFile(path) {
		a.openMotion(path)
		return
	}
	if !a.confirm() {
		return
	}
	l := load(path, func(string) {})
	if l.err == nil {
		l.err = l.m.openForEdit()
	}
	if l.err != nil {
		a.fail(T("開けませんでした"), fmt.Errorf("%s\n\n%w", path, l.err))
		return
	}
	old := a.m
	if err := a.r.setModel(l.m, true); err != nil {
		if old != nil {
			a.r.setModel(old, true)
		}
		a.fail(T("開けませんでした"), fmt.Errorf("%s\n\n%w", path, err))
		return
	}
	m := l.m
	a.m, a.springs, a.walking, a.savePath, a.undos, a.redos, a.lastKey = m, nil, false, "", nil, nil, ""
	a.out = filepath.Join(appDir(), "out", strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	a.bones = nil
	for _, b := range boneNames {
		if _, ok := m.human[b]; ok {
			a.bones = append(a.bones, b)
		}
	}
	a.bone, a.mat, a.hsv, a.filter, a.newName = a.bones[0], 0, [3]float64{0, 1, 1}, "", ""
	a.morphs, a.verts = nil, 0
	seen := map[int]bool{}
	for _, g := range m.geoms {
		a.verts += len(g.pos) / 3
		if !seen[g.mesh] {
			seen[g.mesh] = true
			for i, n := range m.morphNames(g.mesh) {
				a.morphs = append(a.morphs, morphRow{partID{g.mesh, i}, n[strings.LastIndex(n, ".")+1:]})
			}
		}
	}
	a.thumb.stale = true
	clear(a.u.scroll)
	a.u.focus = ""
	a.setDirty(false)
	a.home()
	go debug.FreeOSMemory() // 展開した画像は GPU に送ったので手放す
}

// 開いた元ファイルは初回は上書きせず、別名を尋ねる
func (a *app) save() bool {
	if a.savePath == "" {
		return a.saveAs()
	}
	return a.write(a.savePath)
}

func (a *app) saveAs() bool {
	p := a.m.path
	if a.savePath != "" {
		p = a.savePath
	} else {
		p, _ = filepath.Abs(strings.TrimSuffix(p, filepath.Ext(p)) + "_edited.vrm")
	}
	f := chooseFile(true, T("VRM を保存"), p, "VRM", "*.vrm")
	return f != "" && a.write(f)
}

func (a *app) write(path string) bool {
	if err := a.m.save(path); err != nil {
		a.fail(T("保存できませんでした"), err)
		return false
	}
	a.savePath = path
	a.setDirty(false)
	a.say(T("保存しました: ") + path)
	return true
}

func (a *app) savePNG() {
	f := chooseFile(true, T("画面を保存 (背景は透明)"), "capture.png", "PNG", "*.png")
	if f == "" {
		return
	}
	w, h := int(a.screen.w), int(a.screen.h)
	k := 2
	if max(w, h)*4 > 16000 {
		k = 1
	}
	a.r.vp, a.r.light = a.camera().matrix(a.screen.w/a.screen.h), a.view.light()
	a.r.upload()
	t, err := a.r.drawView(w*k, h*k, a.style, a.outline, false)
	if err == nil {
		err = writePNG(f, &pixels{t.w, t.h, t.pixels()})
	}
	if err != nil {
		a.fail(T("保存できませんでした"), err)
	} else {
		a.say(T("保存しました: ") + f)
	}
}

func writePNG(path string, p *pixels) error {
	b, err := encodePNG(p.image())
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func readImage(path string) (*pixels, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return decodeImage(b)
}

// ---- 3D 画面 ----

func (a *app) camera() view {
	v := a.view
	if !a.ortho {
		v.fov = 25
	}
	return v
}

func (a *app) home() {
	a.view = view{elev: 5, height: 2, target: vec3{0, 0, .8}}
	if a.m != nil {
		lo, hi := math.Inf(1), math.Inf(-1)
		a.m.eachVertex("", func(v vec3) { lo, hi = math.Min(lo, v[2]), math.Max(hi, v[2]) })
		a.view.height, a.view.target = (hi-lo)*1.2, vec3{0, 0, (lo + hi) / 2}
	}
}

func (a *app) face(az float64) { a.view.az, a.view.elev = az, 5 }

func (a *app) toScreen(p vec3) [2]float64 {
	q := a.r.vp.project(p)
	return [2]float64{a.screen.x + (q[0]*.5+.5)*a.screen.w, a.screen.y + (.5-q[1]*.5)*a.screen.h}
}

func (a *app) editingBones() bool { return a.m != nil && a.tab == tabPose }

func (a *app) joints() map[string][2]float64 {
	out := map[string][2]float64{}
	for _, b := range a.bones {
		if !isFinger(b) {
			out[b] = a.toScreen(a.m.posOf(b))
		}
	}
	return out
}

// b の先にある人型ボーン。なければ -1
func (a *app) nextBone(i int) int {
	for _, c := range a.m.j.Nodes[i].Children {
		for _, n := range a.m.human {
			if n == c {
				return c
			}
		}
	}
	return -1
}

func (a *app) nodePos(i int) vec3 { return a.m.toZ.dir(a.m.world()[i].point(vec3{})) }

// 選択中のボーンの途中 = 回すためのつまみ。先端は次の関節と重なるので避ける
func (a *app) handle() [2]float64 {
	m := a.m
	i := m.human[a.bone]
	if c := a.nextBone(i); c >= 0 {
		p := a.nodePos(i)
		return a.toScreen(p.add(a.nodePos(c).sub(p).scale(.55)))
	}
	at, d, long := a.nodePos(i), vec3{}, .1
	if a.bone == "head" { // 頭のてっぺんの向き
		long = .2
		q := quat{0, 0, 0, 1}
		for p := i; p >= 0; p = m.parent[p] {
			q = m.restQ[p].mul(q)
		}
		d = m.toZ.dir(m.world()[i].dir(q.inv().dir(m.toZ.dirT(vec3{0, 0, 1}))))
	} else if p := m.parent[i]; p >= 0 {
		d = at.sub(a.nodePos(p))
	}
	if d.len() < 1e-9 {
		d = vec3{0, 0, 1}
	}
	return a.toScreen(at.add(d.unit().scale(long)))
}

func (a *app) pickJoint(x, y float64) string {
	best, name := 11*a.u.k, ""
	at := a.joints()
	for _, b := range a.bones {
		if p, ok := at[b]; ok {
			if d := math.Hypot(p[0]-x, p[1]-y); d < best {
				best, name = d, b
			}
		}
	}
	return name
}

func (a *app) selectBone(b string) {
	a.bone = b
	a.u.reveal("bones", a.boneListH(), slices.Index(a.bones, b))
}

// 左ドラッグ: 回転 / 右・中ドラッグ: 移動 / ホイール: 拡大。ポーズ編集中は関節の移動 (丸) と回転 (四角)
func (a *app) mouse() {
	u, in := a.u, &a.u.in
	p := [2]float64{in.x, in.y}
	away := func(q [2]float64) float64 { return math.Hypot(q[0]-p[0], q[1]-p[1]) }
	if u.hot(a.screen) {
		if in.wheel != 0 {
			a.view.height = clamp(a.view.height*math.Pow(.9, in.wheel), .05, 200)
		}
		if in.pressed[0] || in.pressed[1] || in.pressed[2] {
			a.drag, a.dragFrom, a.dragLast = "pan", p, p
			if in.pressed[0] {
				a.drag = "orbit"
				if a.editingBones() {
					b, h := a.pickJoint(p[0], p[1]), away(a.handle())
					if h < 11*u.k && (b == "" || h < away(a.toScreen(a.m.posOf(b)))) {
						a.drag = "press" // 動かすまでは回さない
					} else if b != "" {
						a.drag = "hold"
						a.selectBone(b)
					}
				}
			}
		}
	}
	if a.drag == "" {
		return
	}
	dx, dy := p[0]-a.dragLast[0], p[1]-a.dragLast[1]
	if a.drag == "press" && math.Hypot(p[0]-a.dragFrom[0], p[1]-a.dragFrom[1]) >= 3*u.k {
		a.drag = "bone"
		a.stopWalk()
	}
	if a.drag == "hold" && away(a.dragFrom) >= 3*u.k {
		a.drag = "joint"
		a.stopWalk()
		a.edit("")
		_, _, back := a.view.axes()
		a.grab = newGrab(a.m, a.bone, !a.fixed, back)
	}
	if dx != 0 || dy != 0 {
		switch a.drag {
		case "orbit":
			a.view.az = math.Mod(a.view.az+dx*.5/u.k+360, 360)
			a.view.elev = clamp(a.view.elev+dy*.5/u.k, -89, 89)
		case "pan":
			right, up, _ := a.view.axes()
			k := a.view.height / a.screen.h
			a.view.target = a.view.target.sub(right.scale(dx * k)).add(up.scale(dy * k))
		case "bone":
			a.turnBone(p, dx, in.shift)
		case "joint":
			a.grab.drag(a.grab.from.add(a.unproject(a.grab.from, p[0]-a.dragFrom[0], p[1]-a.dragFrom[1])))
		}
	}
	if a.drag != "press" && a.drag != "hold" {
		a.dragLast = p
	}
	if !in.down[0] && !in.down[1] && !in.down[2] {
		if a.drag == "press" { // つまみと重なった関節のクリック
			if b := a.pickJoint(p[0], p[1]); b != "" {
				a.selectBone(b)
			}
		}
		a.drag, a.grab = "", nil
	}
}

// 画面上の動き (px) を、at と同じ奥行きでの移動量にする
func (a *app) unproject(at vec3, dx, dy float64) vec3 {
	v := a.camera()
	right, up, back := v.axes()
	k := v.height / a.screen.h
	if v.fov > 0 {
		dist := v.height / 2 / math.Tan(radians(v.fov)/2)
		k *= math.Max(.05, 1-at.sub(v.target).dot(back)/dist)
	}
	return right.scale(dx * k).add(up.scale(-dy * k))
}

func (a *app) turnBone(p [2]float64, dx float64, twist bool) {
	a.edit("drag " + a.bone)
	i := a.m.human[a.bone]
	if twist {
		axis := vec3{0, 0, 1}
		if c := a.nextBone(i); c >= 0 {
			axis = a.nodePos(c).sub(a.nodePos(i))
		}
		if axis.len() > 1e-9 {
			a.m.rotate(a.bone, axis.unit(), dx/a.u.k)
		}
		return
	}
	j := a.toScreen(a.nodePos(i))
	_, _, back := a.view.axes()
	turn := math.Atan2(p[1]-j[1], p[0]-j[0]) - math.Atan2(a.dragLast[1]-j[1], a.dragLast[0]-j[0])
	a.m.rotate(a.bone, back, -turn*180/math.Pi)
}

func (a *app) drawScreen() {
	u, s := a.u, a.screen
	u.box(s, cView, 0, 0)
	if a.m == nil {
		mid := rect{s.x, s.y + s.h/2 - u.line, s.w, u.line}
		u.center(mid, T("VRM ファイルをここにドロップ"), cText)
		mid.y += u.line * 1.4
		u.center(mid, T("または「ファイル」→「開く」(Ctrl+O)"), cDim)
		return
	}
	if s.w < 2 || s.h < 2 {
		return
	}
	a.r.upload()
	t, err := a.r.drawView(int(s.w), int(s.h), a.style, a.outline, a.grid)
	if err != nil {
		u.center(s, err.Error(), cText)
		return
	}
	u.image(t, s, 0, 1, 1, 0)
	if a.editingBones() {
		a.drawBones()
	}
}

func (a *app) drawBones() {
	u, m, old := a.u, a.m, a.u.clip
	u.clip = a.screen
	defer func() { u.clip = old }()
	at := a.joints()
	name := map[int]string{}
	for b := range at {
		name[m.human[b]] = b
	}
	for _, b := range a.bones {
		p, ok := at[b]
		if !ok {
			continue
		}
		i := m.parent[m.human[b]]
		for i >= 0 && name[i] == "" {
			i = m.parent[i]
		}
		if i >= 0 {
			q := at[name[i]]
			u.segment(q[0], q[1], p[0], p[1], 1.5*u.k, 0x78C8FFAA)
		}
	}
	over := ""
	if u.hot(a.screen) && a.drag == "" {
		over = a.pickJoint(u.in.x, u.in.y)
	}
	for _, b := range a.bones {
		if p, ok := at[b]; ok {
			r, c := 4*u.k, tone(0x78C8FFFF)
			if b == over {
				r, c = 6*u.k, 0xFFFFFFFF
			}
			if b == a.bone {
				r, c = 6*u.k, 0xFFB03AFF
			}
			u.dot(p[0], p[1], r+1.2*u.k, 0x10202CFF)
			u.dot(p[0], p[1], r, c)
		}
	}
	p, h := a.toScreen(a.nodePos(m.human[a.bone])), a.handle()
	u.segment(p[0], p[1], h[0], h[1], 2*u.k, 0xFFB03AFF)
	d := 5 * u.k
	u.box(rect{h[0] - d - 1, h[1] - d - 1, 2*d + 2, 2*d + 2}, 0xFFB03AFF, 0, 0)
	u.box(rect{h[0] - d, h[1] - d, 2 * d, 2 * d}, 0xFF5A3AFF, 0, 0)
}

// ---- 1 フレーム ----

// 次のフレームまで待ってよい時間 (ミリ秒)
func (a *app) wait() uint32 {
	switch {
	case a.u.again || a.walking || a.springs != nil:
		return 0
	case a.tab == tabPixel && len(a.sheets) > 0:
		return 50
	case a.u.focus != "" || a.message != "":
		return 500
	}
	return 0xFFFFFFFF
}

func (a *app) frame() {
	u, now := a.u, time.Now()
	dt := now.Sub(a.lastFrame).Seconds()
	a.lastFrame = now
	u.setScale(a.w.scale)
	u.in = a.w.in
	u.flush = false
	u.begin(a.w.w, a.w.h)
	run := a.shortcuts()
	if a.m != nil {
		a.animate(math.Min(dt, .1))
	}

	bar := math.Round(40 * u.k)
	foot := math.Round(24 * u.k)
	split := math.Round(6 * u.k)
	pw := math.Round(clamp(a.panelW*u.k, 320*u.k, math.Max(320*u.k, u.w-240*u.k)))
	a.screen = rect{0, bar, math.Max(0, u.w-pw-split), math.Max(0, u.h-bar-foot)}
	grip := rect{a.screen.w, bar, split, a.screen.h}
	if u.in.pressed[0] && u.hot(grip) {
		u.active = "split"
	}
	if u.active == "split" && u.in.down[0] {
		a.panelW = clamp((u.w-u.in.x-split/2)/u.k, 320, math.Max(320, u.w/u.k-240))
		u.again = true
	}
	if a.m != nil && a.screen.h > 1 {
		a.r.vp, a.r.light = a.camera().matrix(a.screen.w/a.screen.h), a.view.light()
		a.mouse()
		a.r.vp, a.r.light = a.camera().matrix(a.screen.w/a.screen.h), a.view.light()
	}
	panel := rect{a.screen.w + split, bar, pw, a.screen.h}
	u.box(rect{0, 0, u.w, bar}, cPanel, 0, 0)
	u.box(rect{panel.x - split, bar, pw + split, panel.h}, cPanel, 0, 0)
	c := cLine
	if u.hot(grip) || u.active == "split" {
		c = cAccent
	}
	u.box(rect{grip.x + split/2 - 1, grip.y, 2, grip.h}, c, 0, 0)
	a.panel(panel) // 値を変える部品が先。3D 画面に同じフレームで反映される
	a.drawScreen()
	a.toolbar(rect{0, 0, u.w, bar}.inset(6 * u.k))
	a.footer(rect{0, u.h - foot, u.w, foot})
	if do := u.drawMenu(); do != nil {
		a.guard(do)
	}
	u.drawTip()
	if u.in.released[0] {
		u.active = ""
	}
	if u.focus != "" && !u.focusSeen {
		u.focus = "" // 入力欄が画面から消えた
	}
	if u.focus != "" {
		a.w.placeIME(u.caretXY[0], u.caretXY[1])
	}
	u.nextTab = false
	glBindFramebuffer.call(fbo, uintptr(a.w.fbo))
	glViewport.call(0, 0, uintptr(a.w.w), uintptr(a.w.h))
	glClearColor.call(0, 0, 0, 0)
	glClear.call(0x4000)
	u.end()
	if u.again {
		a.w.touched = true
	}
	if run != nil {
		a.later(run)
	}
	if a.w.closing {
		a.w.closing = false
		a.later(func() {
			if a.confirm() {
				a.w.quit()
			}
		})
	}
}

func (a *app) footer(r rect) {
	u := a.u
	u.box(r, cBack, 0, 0)
	s, c := T("左ドラッグ: 回転   右ドラッグ: 移動   ホイール: 拡大"), cDim
	if a.editingBones() {
		s = T("丸をドラッグ: 関節を動かす   赤い四角をドラッグ: 回転 (Shift でひねり)   何もない所をドラッグ: 視点")
	}
	if time.Now().Before(a.messageEnd) {
		s, c = a.message, cText
	} else {
		a.message = ""
	}
	u.label(rect{r.x + 10*u.k, r.y, r.w - 20*u.k, r.h}, s, c)
}

func (a *app) shortcuts() func() {
	in := &a.u.in
	typing := a.u.focus != ""
	for _, k := range in.keys {
		if in.ctrl {
			var f func()
			switch {
			case k == 'O':
				f = a.openDialog
			case a.m == nil:
			case k == 'S' && in.shift:
				f = func() { a.saveAs() }
			case k == 'S':
				f = func() { a.save() }
			case k == 'P':
				f = a.savePNG
			case k == 'Z' && in.shift || k == 'Y':
				f = a.redo
			case k == 'Z':
				f = a.undo
			}
			if f != nil && !(typing && (k == 'Z' || k == 'Y')) {
				a.u.flush = true // 入力中の文字を確定してから実行する
				return f
			}
			continue
		}
		if typing || a.m == nil {
			continue
		}
		switch k {
		case '1', '2', '3', '4':
			a.face([]float64{0, 45, 90, 180}[k-'1'])
		case '5':
			a.ortho = !a.ortho
		case 0x24:
			a.home()
		}
	}
	return nil
}

func (a *app) toolbar(r rect) {
	u, on := a.u, a.m != nil
	item := func(s string) rect {
		t, _, _ := strings.Cut(s, "##")
		q := r.cut(math.Round(u.width(t, false) + 20*u.k))
		r.cut(4 * u.k)
		return q
	}
	if q := item(T("ファイル")); u.button("m1", q, T("ファイル"), true) {
		items := []menuItem{{T("開く…"), "Ctrl+O", false, func() { a.later(a.openDialog) }}}
		if on {
			items = append(items, menuItem{T("保存"), "Ctrl+S", false, func() { a.later(func() { a.save() }) }},
				menuItem{T("名前を付けて保存…"), "Ctrl+Shift+S", false, func() { a.later(func() { a.saveAs() }) }},
				menuItem{T("画面を PNG で保存…"), "Ctrl+P", false, func() { a.later(a.savePNG) }})
		}
		u.openMenu(q, items)
	}
	if q := item(T("表示")); u.button("m2", q, T("表示"), true) {
		u.openMenu(q, []menuItem{{T("輪郭線"), "", a.outline, func() { a.outline = !a.outline }}, {T("床グリッド"), "", a.grid, func() { a.grid = !a.grid }},
			{T("平行投影"), "5", a.ortho, func() { a.ortho = !a.ortho }}, {T("正面"), "1", false, func() { a.face(0) }}, {T("斜め 45°"), "2", false, func() { a.face(45) }},
			{T("横"), "3", false, func() { a.face(90) }}, {T("後ろ"), "4", false, func() { a.face(180) }}, {T("全身を表示"), "Home", false, a.home},
			{"日本語", "", lang == "ja", func() { a.switchLang("ja") }}, {"English", "", lang == "en", func() { a.switchLang("en") }}})
	}
	r.cut(8 * u.k)
	if u.button("undo", item(T("元に戻す")), T("元に戻す"), len(a.undos) > 0) {
		a.undo()
	}
	if u.button("redo", item(T("やり直し")), T("やり直し"), len(a.redos) > 0) {
		a.redo()
	}
	r.cut(8 * u.k)
	for i, s := range []string{"MToon", T("ドット絵用の陰影"), T("テクスチャのみ")} {
		if u.toggle("style"+s, item(s), s, a.style == i, on) {
			a.style = i
		}
	}
	r.cut(8 * u.k)
	if u.toggle("walk", item(T("動きを再生")), T("動きを再生"), a.walking, on) {
		if a.walking {
			a.stopWalk()
		} else {
			a.startWalk()
		}
	}
	if u.toggle("springs", item(T("揺れもの")), T("揺れもの"), a.springs != nil, on) {
		a.toggleSprings()
	}
}

func (p *pixels) shrink(most int) *pixels {
	k := max(1, (max(p.w, p.h)+most-1)/most)
	w, h := max(1, p.w/k), max(1, p.h/k)
	out := &pixels{w, h, make([]byte, w*h*4)}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var s [4]int
			n := 0
			for j := y * k; j < min((y+1)*k, p.h); j++ {
				for i := x * k; i < min((x+1)*k, p.w); i++ {
					n++
					for c := range s {
						s[c] += int(p.rgba[(j*p.w+i)*4+c])
					}
				}
			}
			for c := range s {
				out.rgba[(y*w+x)*4+c] = byte(s[c] / n)
			}
		}
	}
	return out
}
