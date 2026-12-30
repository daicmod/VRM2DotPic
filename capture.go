package main

// モデルを、指定した向き × コマで撮影する

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
)

const px = 960  // 撮影する画像の一辺
const fill = .8 // 画像の80%をキャラの身長にあてる

// 動きと塗りの設定。GUI の「ドット絵」タブと --config で変えられる
type settings struct {
	Stride     float64    `json:"stride"`     // 太ももを振る角度
	Knee       float64    `json:"knee"`       // 膝を曲げる角度
	Arm        float64    `json:"arm"`        // 腕を振る角度
	ArmDown    float64    `json:"armDown"`    // T ポーズから腕を下ろす角度
	Twist      float64    `json:"twist"`      // 上半身のひねり
	Lean       float64    `json:"lean"`       // 前かがみ
	ChibiHead  float64    `json:"chibiHead"`  // ちびの頭の倍率
	ChibiBody  float64    `json:"chibiBody"`  // ちびの首から下の縦縮小率
	Shade      [3]float64 `json:"shade"`      // 陰に掛ける色 (リニア)
	ShadeLimit float64    `json:"shadeLimit"` // 法線・光がこれ以下なら陰
	Line       [3]uint8   `json:"line"`       // 縁取りの色
}

var defaults = settings{26, 48, 26, 74, 6, 3, 2, .62, [3]float64{.50, .40, .58}, -.05, [3]uint8{43, 24, 34}}
var cfg = defaults

func loadSettings(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	c := defaults
	if err := json.Unmarshal(b, &c); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if c.ChibiHead < .2 || c.ChibiHead > 5 || c.ChibiBody < .1 || c.ChibiBody > 3 {
		return errors.New(path + T(": chibiHead は 0.2〜5、chibiBody は 0.1〜3 にしてください"))
	}
	cfg = c
	return nil
}

func saveJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

type pose struct {
	Bones       map[string]quat    `json:"bones"`
	Hips        vec3               `json:"hips"`
	Expressions map[string]float64 `json:"expressions"`
}

func loadPose(path string) (*pose, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	p := &pose{}
	if err := json.Unmarshal(b, p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}

// 左右の瞳の中心を、頭ボーンのローカル座標で返す
func iris(m *model) (out [2]vec3, err error) {
	m.reset()
	lo, hi := [2]vec3{{9, 9, 9}, {9, 9, 9}}, [2]vec3{{-9, -9, -9}, {-9, -9, -9}}
	found := false
	m.eachVertex("Iris", func(v vec3) {
		s := b2i(v[0] <= 0)
		found = true
		for i := range v {
			lo[s][i], hi[s][i] = math.Min(lo[s][i], v[i]), math.Max(hi[s][i], v[i])
		}
	})
	c := [2]vec3{lo[0].add(hi[0]).scale(.5), lo[1].add(hi[1]).scale(.5)}
	if !found {
		for i, n := range []string{"rightEye", "leftEye"} {
			if _, ok := m.bone(n); !ok {
				return out, errors.New(T("瞳のマテリアル(名前に Iris を含む)も目のボーンも見つかりません"))
			}
			c[i] = m.posOf(n)
		}
	}
	inv := m.worldOf("head").inv()
	return [2]vec3{inv.point(c[0]), inv.point(c[1])}, nil
}

type view struct {
	az, elev, height float64 // height は画面の縦に入る長さ
	target           vec3
	fov              float64 // 0 なら平行投影
}

func (v view) axes() (right, up, back vec3) {
	a, e := radians(v.az), radians(v.elev)
	back = vec3{math.Sin(a) * math.Cos(e), math.Cos(a) * math.Cos(e), math.Sin(e)}
	right = vec3{-math.Cos(a), math.Sin(a), 0}
	return right, cross(back, right), back
}

// 光はカメラから 40 度ずらす
func (v view) light() vec3 { s := radians(v.az + 40); return vec3{math.Sin(s), math.Cos(s), .9} }

// Z-up 座標 -> クリップ空間
func (v view) matrix(aspect float64) mat4 {
	right, up, back := v.axes()
	h, dist := v.height/2, 10.
	if v.fov > 0 {
		dist = h / math.Tan(radians(v.fov)/2)
	}
	eye := v.target.add(back.scale(dist))
	row := func(a vec3, k, w float64) [4]float64 {
		return [4]float64{a[0] * k, a[1] * k, a[2] * k, -a.dot(eye)*k + w}
	}
	if v.fov > 0 {
		n, f := math.Max(dist*.05, .01), dist+math.Max(20, v.height*8)
		return mat4{row(right, dist/h/aspect, 0), row(up, dist/h, 0), row(back, -(f+n)/(f-n), -2*f*n/(f-n)), row(back, -1, 0)}
	}
	n, f := -math.Max(10, v.height*4), math.Max(30, v.height*12) // 巨大な体型でも切れないように
	return mat4{row(right, 1/h/aspect, 0), row(up, 1/h, 0), row(back, -2/(f-n), -(f+n)/(f-n)), {0, 0, 0, 1}}
}

type decoded struct {
	p   *pixels
	err error
}
type loaded struct {
	m   *model
	err error
}

// 画像の展開を裏で始める。結果は pixelsOf で受け取る
func (m *model) prefetch(img int, lap func(string)) {
	if img < 0 || m.decoding[img] != nil || m.images[img] != nil {
		return
	}
	ch := make(chan decoded, 1)
	m.decoding[img] = ch
	data := m.view(m.j.Images[img].BufferView)
	go func() {
		var d decoded
		defer func() {
			if e := recover(); e != nil {
				d.err = fmt.Errorf(T("画像が壊れています: %v"), e)
			}
			ch <- d
		}()
		d.p, d.err = decodeImage(data)
		lap(T("  画像の展開"))
	}()
}

// モデルを解析し、使うテクスチャの展開を裏で始める
func load(path string, lap func(string)) (l loaded) {
	defer func() {
		if e := recover(); e != nil {
			l.err = fmt.Errorf(T("処理できないモデルです: %v"), e)
		}
	}()
	if l.m, l.err = loadModel(path); l.err != nil {
		return
	}
	for _, n := range []string{"hips", "head"} {
		if _, ok := l.m.human[n]; !ok {
			return loaded{nil, errors.New(T("必須のボーンがありません: ") + n)}
		}
	}
	for _, x := range l.m.materials {
		l.m.prefetch(x.image, lap)
	}
	lap(T("  モデルの解析"))
	return
}

// 撮影する。減色などの仕上げは裏で続くので、返した関数で完了を待つ。
// r には m を設定しておくこと。m のポーズは変わったまま残る
func capture(r *renderer, m *model, a options, custom *pose, lap func(string)) (wait func() ([]*sheetFile, error), err error) {
	defer func() { m.overlay = nil }()
	if a.fixed, err = a.check(len(a.motions)); err != nil {
		return nil, err
	}
	heads, _ := m.proportion()
	a.bigHead, a.zoom = heads < 4, 1
	a.tint, a.line = [3]float64{1, 1, 1}, cfg.Line
	for _, x := range m.materials {
		if strings.Contains(x.name, "Iris") {
			for i := range a.tint {
				a.tint[i] = toSRGB(x.color[i])
			}
			break
		}
	}
	if a.out != "" {
		if err := os.MkdirAll(a.out, 0o755); err != nil {
			return nil, err
		}
	}
	ir, err := iris(m)
	if err != nil {
		return nil, err
	}
	highest := func() (z float64) {
		z = math.Inf(-1)
		m.eachVertex("", func(v vec3) { z = math.Max(z, v[2]) })
		return
	}
	headZ, top0 := m.posOf("head")[2], highest()

	var files []*sheetFile
	var fixed [][3]float32
	for _, c := range a.fixed {
		fixed = append(fixed, c.lab())
	}
	errs := make([]error, len(a.variants)*len(a.motions)*len(a.Sizes))
	wg := new(sync.WaitGroup)
	at, steps := 0, a.steps()
	for _, v := range a.variants {
		head := 1.
		if v == "chibi" {
			head = cfg.ChibiHead
		}
		top, low, wide := headZ+(top0-headZ)*head, 0., 1/fill
		a.zoom = 1
		if a.framed() { // 待機の姿勢から、写す範囲の下端を決める
			setPose(m, head, walk, -1, custom)
			tall := highest()
			hips, neck := m.posOf("hips")[2], m.posOf("head")[2]
			if low = hips + (neck-hips)*.4; a.Framing == "face" {
				low = neck - (neck-hips)*.12
			}
			top = math.Max(tall, low+.05)
			a.zoom = top / (top - low)
			for _, H := range a.Sizes { // 横長のコマでも端まで写す
				cw, _ := a.cellFor(H)
				wide = math.Max(wide, float64(cw)/float64(H)*1.05)
			}
		}
		colors := map[int]*sharedPalette{} // 同じ大きさのシートは、どの動きでも同じ色を使う
		sheets := map[int]*sheetFile{}
		for _, H := range a.Sizes {
			c := &sharedPalette{ready: make(chan bool), colors: fixed}
			if fixed != nil {
				c.once.Do(func() { close(c.ready) })
			}
			colors[H] = c
		}
		for mi, mo := range a.motions {
			err := func() error {
				temp := new(group)
				defer recordTo(temp)()
				defer temp.release()
				span := (top - low) * wide
				if !a.framed() {
					span = top / fill
				}
				middle := low + (top-low)*.5 + span*.03
				if mo != walk { // 跳んだり腕を上げたりしても切れないよう、上を広めに写す
					low := middle - span/2
					span *= 1.3
					middle = low + span/2
				}
				var sh shape
				atlases := make([]*atlas, len(a.Sizes))
				for i, H := range a.Sizes {
					cw, ch := a.cellFor(H)
					var err error
					if atlases[i], err = newAtlas(cw, ch, len(steps), len(a.Dirs)); err != nil {
						return err
					}
				}
				look := func(az float64) (eyes [2][2]float64) {
					cam := view{az: az, elev: a.Elev, height: span, target: vec3{0, 0, middle}}
					r.vp, r.light = cam.matrix(1), cam.light()
					r.draw()
					w := m.worldOf("head")
					for i := range ir {
						p := r.vp.point(w.point(ir[i]))
						eyes[i] = [2]float64{p[0]*.5 + .5, .5 - p[1]*.5}
					}
					return
				}
				// 正面の待機姿勢で寸法を測る
				setPose(m, head, mo, -1, custom)
				r.upload()
				front := look(0)
				var err error
				if sh, err = newShape(v, r.readFrame(), front); err != nil {
					return err
				}
				level := func(z float64) float64 { return (.5 - r.vp.point(vec3{0, 0, z})[1]*.5) * px }
				if a.framed() {
					sh.cut(level(low))
				}
				ground := level(0)
				for i, H := range a.Sizes {
					if !a.Joined || mi == 0 {
						list := []*motion{mo}
						if a.Joined {
							list = a.motions
						}
						sheets[H] = newSheetFile(&a, v, H, list)
						files = append(files, sheets[H])
						g := atlases[i].ch - a.base(H, atlases[i].ch)
						sheets[H].pivot = [2]int{atlases[i].cw / 2, g}
						if !a.framed() {
							sheets[H].pivot[1] = g - int(math.Round((sh.g-ground)*sh.b*float64(H)/sh.total))
						}
					}
				}
				for f, step := range steps {
					if t := -1.; f > 0 || step >= 0 {
						if step >= 0 {
							t = a.time(step)
						}
						setPose(m, head, mo, t, custom)
						r.upload()
					}
					for d, az := range a.Dirs {
						eyes := front // 測ったときの絵をそのまま使える
						if f+d > 0 || step >= 0 || az != 0 {
							eyes = look(az)
						}
						for i, H := range a.Sizes {
							cw, ch := atlases[i].cw, atlases[i].ch
							xs, ys, marks := sh.place(eyes, H, cw, ch, a.base(H, ch))
							if f+d > 0 {
								xs = nil // 横方向は全コマ共通
							}
							atlases[i].marks[f][d] = marks
							r.put(atlases[i], f, d, xs, ys)
						}
					}
				}
				lap(v + " " + T(mo.name) + T(" の描画命令"))
				for i, H := range a.Sizes {
					data, slot, file, part, o := atlases[i].read(), at, sheets[H], 0, a
					if a.Joined {
						part = mi
					}
					at++
					wg.Add(1)
					go func() {
						defer wg.Done()
						err := build(v, H, file, part, data, atlases[i].marks, o, colors[H], mi == 0)
						if err != nil {
							file.failed.Store(true)
						}
						if file.left.Add(-1) == 0 && !file.failed.Load() {
							err = file.save(&o)
						}
						errs[slot] = err
						lap(fmt.Sprintf(T("  仕上げ %s %s %d"), v, T(mo.name), H))
					}()
				}
				lap(v + " " + T(mo.name) + T(" の読み出し"))
				return nil
			}()
			if err != nil {
				return nil, err
			}
		}
	}
	if e := glGetError.call(); e != 0 {
		return nil, fmt.Errorf(T("OpenGL エラー 0x%x"), e)
	}
	return func() ([]*sheetFile, error) {
		wg.Wait()
		return files, errors.Join(errs...)
	}, nil
}
