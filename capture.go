package main

// モデルを 8 方向 × (待機 1 + 歩き 8) で撮影する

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
		return errors.New(path + ": chibiHead は 0.2〜5、chibiBody は 0.1〜3 にしてください")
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
				return out, errors.New("瞳のマテリアル(名前に Iris を含む)も目のボーンも見つかりません")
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
				d.err = fmt.Errorf("画像が壊れています: %v", e)
			}
			ch <- d
		}()
		d.p, d.err = decodeImage(data)
		lap("  画像の展開")
	}()
}

// モデルを解析し、使うテクスチャの展開を裏で始める
func load(path string, lap func(string)) (l loaded) {
	defer func() {
		if e := recover(); e != nil {
			l.err = fmt.Errorf("処理できないモデルです: %v", e)
		}
	}()
	if l.m, l.err = loadModel(path); l.err != nil {
		return
	}
	for _, n := range []string{"hips", "head"} {
		if _, ok := l.m.human[n]; !ok {
			return loaded{nil, errors.New("必須のボーンがありません: " + n)}
		}
	}
	for _, x := range l.m.materials {
		l.m.prefetch(x.image, lap)
	}
	lap("  モデルの解析")
	return
}

// 撮影する。減色などの仕上げは裏で続くので、返した関数で完了を待つ。
// r には m を設定しておくこと。m のポーズは変わったまま残る
func capture(r *renderer, m *model, a options, custom *pose, lap func(string)) (wait func() ([]string, error), err error) {
	defer func() { m.overlay = nil }()
	heads, _ := m.proportion()
	a.bigHead = heads < 4
	a.tint, a.line = [3]float64{1, 1, 1}, cfg.Line
	for _, x := range m.materials {
		if strings.Contains(x.name, "Iris") {
			for i := range a.tint {
				a.tint[i] = toSRGB(x.color[i])
			}
			break
		}
	}
	if err := os.MkdirAll(a.out, 0o755); err != nil {
		return nil, err
	}
	ir, err := iris(m)
	if err != nil {
		return nil, err
	}
	headZ, top0 := m.posOf("head")[2], math.Inf(-1)
	m.eachVertex("", func(v vec3) { top0 = math.Max(top0, v[2]) })

	type result struct {
		path string
		err  error
	}
	results := make([]result, len(a.variants)*len(a.motions)*len(a.sizes))
	wg := new(sync.WaitGroup)
	at := 0
	for _, v := range a.variants {
		head := 1.
		if v == "chibi" {
			head = cfg.ChibiHead
		}
		top := headZ + (top0-headZ)*head
		colors := map[int]*sharedPalette{} // 同じ大きさのシートは、どの動きでも同じ色を使う
		for _, H := range a.sizes {
			colors[H] = &sharedPalette{ready: make(chan bool)}
		}
		for mi, mo := range a.motions {
			err := func() error {
				temp := new(group)
				defer recordTo(temp)()
				defer temp.release()
				span, middle := top/fill, 0.
				middle = top*.5 + span*.03
				if mo != walk { // 跳んだり腕を上げたりしても切れないよう、上を広めに写す
					low := middle - span/2
					span *= 1.3
					middle = low + span/2
				}
				var sh shape
				atlases := make([]*atlas, len(a.sizes))
				for i, H := range a.sizes {
					var err error
					if atlases[i], err = newAtlas(cellOf[H], a.frames+1); err != nil {
						return err
					}
				}
				for f := 0; f <= a.frames; f++ {
					setPose(m, head, mo, float64(f-1)/float64(a.frames), custom) // f=0 は負 = 待機
					r.upload()
					w := m.worldOf("head")
					for d := 0; d < 8; d++ {
						cam := view{az: float64(d * 45), elev: 10, height: span, target: vec3{0, 0, middle}}
						r.vp, r.light = cam.matrix(1), cam.light()
						r.draw()
						var eyes [2][2]float64
						for i := range ir {
							p := r.vp.point(w.point(ir[i]))
							eyes[i] = [2]float64{p[0]*.5 + .5, .5 - p[1]*.5}
						}
						if f == 0 && d == 0 {
							var err error
							if sh, err = newShape(v, r.readFrame(), eyes); err != nil {
								return err
							}
						}
						for i, H := range a.sizes {
							xs, ys, marks := sh.place(eyes, H)
							if f+d > 0 {
								xs = nil // 横方向は全コマ共通
							}
							atlases[i].marks[f][d] = marks
							r.put(atlases[i], f, d, xs, ys)
						}
					}
				}
				lap(v + " " + mo.name + " の描画命令")
				for i, H := range a.sizes {
					data, slot := atlases[i].read(), at
					at++
					wg.Add(1)
					go func() {
						defer wg.Done()
						p, err := build(v, H, mo, data, atlases[i].marks, a, colors[H], mi == 0)
						results[slot] = result{p, err}
						lap(fmt.Sprintf("  仕上げ %s %s %d", v, mo.name, H))
					}()
				}
				lap(v + " " + mo.name + " の読み出し")
				return nil
			}()
			if err != nil {
				return nil, err
			}
		}
	}
	if e := glGetError.call(); e != 0 {
		return nil, fmt.Errorf("OpenGL エラー 0x%x", e)
	}
	return func() (paths []string, err error) {
		wg.Wait()
		for _, x := range results {
			if x.err != nil {
				return nil, x.err
			}
			paths = append(paths, x.path)
		}
		return
	}, nil
}
