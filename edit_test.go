package main

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const sample = "8590256991748008892.vrm"

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func open(t *testing.T, path string) *model {
	t.Helper()
	m, err := loadModel(path)
	must(t, err)
	must(t, m.openForEdit())
	return m
}

func resave(t *testing.T, m *model) *model {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.vrm")
	must(t, m.save(p))
	return open(t, p)
}

// 0.x の見本を 1.0 形式に書き換える
func toV1(t *testing.T, dst string) {
	t.Helper()
	m := open(t, sample)
	ext := m.doc["extensions"].(obj)
	v := ext["VRM"]
	delete(ext, "VRM")
	human, preset := obj{}, obj{}
	for _, b := range digList(v, "humanoid", "humanBones") {
		human[dig(b, "bone").(string)] = obj{"node": dig(b, "node")}
	}
	face := slices.IndexFunc(digList(m.doc, "nodes"), func(n any) bool { x := dig(n, "mesh"); return x != nil && number(x) == 0 })
	for _, g := range digList(v, "blendShapeMaster", "blendShapeGroups") {
		binds := []any{}
		for _, b := range digList(g, "binds") {
			binds = append(binds, obj{"node": face, "index": dig(b, "index"), "weight": number(dig(b, "weight")) / 100})
		}
		preset[dig(g, "name").(string)] = obj{"morphTargetBinds": binds}
	}
	ext["VRMC_vrm"] = obj{"specVersion": "1.0", "meta": obj{"name": "t", "authors": []any{"a"}, "licenseUrl": ""},
		"humanoid": obj{"humanBones": human}, "expressions": obj{"preset": preset}}
	joints := []any{}
	for _, n := range []int{10, 11} {
		joints = append(joints, obj{"node": n, "hitRadius": .01, "stiffness": 1, "gravityPower": 1, "dragForce": .4})
	}
	ext["VRMC_springBone"] = obj{"specVersion": "1.0", "springs": []any{obj{"joints": joints}}}
	for _, x := range digList(m.doc, "materials") {
		child(x.(obj), "extensions")["VRMC_materials_mtoon"] = obj{"specVersion": "1.0", "shadeColorFactor": list(1, 1, 1)}
	}
	digObj(m.doc, "nodes", int(number(dig(m.doc, "scenes", 0, "nodes", 0))))["rotation"] = list(0, 1, 0, 0) // 1.0 は +Z が正面
	must(t, (&writer{m.doc, m.views}).write(dst))
}

// VRM 0.x と 1.0 の両方で試す
func both(t *testing.T, f func(t *testing.T, path string)) {
	if _, err := os.Stat(sample); err != nil {
		t.Skip("見本モデルがありません")
	}
	t.Parallel()
	t.Run("v0", func(t *testing.T) { t.Parallel(); f(t, sample) })
	t.Run("v1", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "v1.vrm")
		toV1(t, p)
		f(t, p)
	})
}

func vertices(m *model) (v []vec3) { m.eachVertex("", func(p vec3) { v = append(v, p) }); return }
func apart(a, b []vec3) (d float64) {
	if len(a) != len(b) {
		return math.Inf(1)
	}
	for i := range a {
		d = math.Max(d, a[i].sub(b[i]).len())
	}
	return
}

func testPose() *pose {
	return &pose{Bones: map[string]quat{"leftUpperArm": eulerQ(vec3{10, 20, 60}), "head": eulerQ(vec3{5, 30, 0}), "rightLowerLeg": eulerQ(vec3{-40})}, Hips: vec3{0, -.1, 0}}
}

func TestEuler(t *testing.T) {
	for _, e := range []vec3{{10, 20, 30}, {-170, 45, 90}, {0, 90, 0}, {180, 0, 0}} {
		q := eulerQ(e)
		r := eulerQ(q.euler())
		s, _ := decompose(trs(vec3{}, q, vec3{2, 2, 2}))
		for _, v := range []vec3{{1}, {0, 1}, {0, 0, 1}} {
			if q.dir(v).sub(r.dir(v)).len() > 1e-6 || q.dir(v).sub(s.dir(v)).len() > 1e-6 {
				t.Errorf("%v -> %v", e, q.euler())
			}
		}
	}
}

func TestSaveKeepsEverything(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		a := open(t, path)
		b := resave(t, a)
		for _, k := range []string{"buffers", "bufferViews"} {
			delete(a.doc, k)
			delete(b.doc, k)
		}
		if !reflect.DeepEqual(a.doc, b.doc) || !reflect.DeepEqual(a.views, b.views) {
			t.Error("無編集で保存した内容が変わった")
		}
	})
}

func TestBodyIsBakedOnSave(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		a := open(t, path)
		floor := a.lowest()
		a.setBody("頭", 1.5)
		a.setBody("脚の長さ", .7)
		a.setBody("手", 1.3)
		a.setBodies(map[string]float64{"胸": .7, "お腹": .5, "お尻": -.5, "ウエスト": .8, "腰幅": 1.2, "肩幅": 1.2, "腕の太さ": 1.4, "首の長さ": .7})
		if d := a.lowest() - floor; math.Abs(d) > 1e-6 {
			t.Error("足元がずれた", d)
		}
		b := resave(t, a)
		for _, s := range b.restS {
			if s.sub(vec3{1, 1, 1}).len() > 1e-9 {
				t.Fatal("倍率が残っている")
			}
		}
		if d := apart(vertices(a), vertices(b)); d > 1e-4 {
			t.Error("形が変わった", d)
		}
		a.weights["Joy"], b.weights["Joy"] = 1, 1
		if d := apart(vertices(a), vertices(b)); d > 1e-4 {
			t.Error("表情の形が変わった", d)
		}
		a.applyPose(testPose())
		b.applyPose(testPose())
		if d := apart(vertices(a), vertices(b)); d > 1e-4 {
			t.Error("ポーズを付けると形が変わる", d)
		}
	})
}

func TestBodyParams(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		m := open(t, path)
		plain := vertices(m)
		for _, p := range bodyParams {
			for _, v := range []float64{p.lo, p.hi, p.least(), 10} {
				m.setBody(p.name, v)
				x := vertices(m)
				if d := apart(plain, x); !(d > .003 && d < 40) {
					t.Error(p.name, v, "変化がおかしい", d)
				}
				if d := m.lowest() - m.floor; math.Abs(d) > 1e-6 {
					t.Error(p.name, v, "足元がずれた", d)
				}
				for _, g := range m.geoms {
					for i := 0; i < len(g.nrm); i += 3 {
						if l := g.nrm[i]*g.nrm[i] + g.nrm[i+1]*g.nrm[i+1] + g.nrm[i+2]*g.nrm[i+2]; !(l > .9 && l < 1.1 || l == 0) {
							t.Fatal(p.name, v, "法線", l)
						}
					}
				}
			}
			m.setBody(p.name, p.plain)
			if d := apart(plain, vertices(m)); d != 0 {
				t.Error(p.name, "元に戻らない", d)
			}
		}
		if h, _ := m.proportion(); h < 5.5 || h > 7.5 {
			t.Error("見本の頭身", h)
		}
		for _, want := range []float64{2, 3, 5, 8} {
			m.setBodies(m.balanceFor(want))
			if h, _ := m.proportion(); math.Abs(h-want) > .02 {
				t.Error("頭身", want, h)
			}
		}
	})
}

func TestPoseFile(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		m := open(t, path)
		m.applyPose(testPose())
		v, f := vertices(m), filepath.Join(t.TempDir(), "p.json")
		must(t, saveJSON(f, m.getPose()))
		m.reset()
		if apart(v, vertices(m)) < .1 {
			t.Error("ポーズが付いていない")
		}
		p, err := loadPose(f)
		must(t, err)
		m.applyPose(p)
		if d := apart(v, vertices(m)); d > 1e-6 {
			t.Error(d)
		}
	})
}

func TestUndo(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		m := open(t, path)
		v, s, doc := vertices(m), m.snapshot(), string(writeDoc(m.doc))
		m.setBody("頭", 2)
		m.weights["Joy"] = 1
		m.setMaterial(0, "color", 1, 0, 0)
		m.images[m.isolate(6, m.materials[6].image)] = &pixels{1, 1, make([]byte, 4)}
		m.restore(s)
		if apart(v, vertices(m)) != 0 || string(writeDoc(m.doc)) != doc || len(m.images) != 0 || len(m.views) != len(s.views) {
			t.Error("元に戻っていない")
		}
	})
}

func TestExpressions(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		m := open(t, path)
		m.setExpression("New", []bind{{0, 3, .5}, {0, 7, 1}})
		b := resave(t, m)
		b.weights["New"] = 1
		sum := 0.
		w := b.morphWeights(0)
		for _, x := range w {
			sum += x
		}
		if w[3] != .5 || w[7] != 1 || sum != 1.5 {
			t.Error(w)
		}
		if got := b.currentBinds(); !slices.Equal(got, []bind{{0, 3, .5}, {0, 7, 1}}) {
			t.Error(got)
		}
		n := len(b.exprNames)
		b.deleteExpression("New")
		if len(b.exprNames) != n-1 || slices.Contains(b.exprNames, "New") {
			t.Error("消えていない")
		}
	})
}

func TestMaterials(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		m := open(t, path)
		for k, v := range map[string][]float64{"color": {.2, .4, .6}, "shade": {.1, .2, .3}, "line": {.5, 0, 0}, "lineWidth": {.002}, "cutoff": {.3}, "shift": {.1}, "toony": {.8}} {
			m.setMaterial(6, k, v...)
		}
		x := resave(t, m).materials[6]
		got := []float64{toSRGB(x.color[0]), toSRGB(x.color[1]), toSRGB(x.color[2]), toSRGB(x.shade[0]), toSRGB(x.shade[1]), toSRGB(x.shade[2]), toSRGB(x.line[0]), x.lineWidth, x.cutoff, x.shift, x.toony}
		for i, w := range []float64{.2, .4, .6, .1, .2, .3, .5, .002, .3, .1, .8} {
			if math.Abs(got[i]-w) > 1e-6 {
				t.Error(i, got[i], w)
			}
		}
	})
}

func TestIsolateSharedImage(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		m := open(t, path)
		old, before := m.materials[6].image, slices.Clone(m.materials)
		orig := m.view(m.j.Images[old].BufferView)
		n := m.isolate(6, old)
		m.images[n] = &pixels{1, 1, []byte{255, 0, 0, 255}}
		b := resave(t, m)
		p, err := b.pixelsOf(b.materials[6].image)
		must(t, err)
		if p.w != 1 || p.rgba[0] != 255 || p.rgba[1] != 0 {
			t.Error("差し替わっていない")
		}
		shared := false
		for i, x := range before {
			if i != 6 {
				shared = shared || x.image == old
				if b.materials[i].image != x.image || b.materials[i].shadeImg != x.shadeImg {
					t.Error("他の材質まで変わった", i)
				}
			}
		}
		if shared && string(b.view(b.j.Images[old].BufferView)) != string(orig) {
			t.Error("共用画像が変わった")
		}
	})
}

func TestAdjust(t *testing.T) {
	p := &pixels{4, 1, []byte{200, 40, 40, 255, 10, 120, 230, 128, 77, 77, 77, 0, 255, 255, 0, 9}}
	if !slices.Equal(p.adjust(0, 1, 1).rgba, p.rgba) {
		t.Error("無調整で変わった")
	}
	if g := p.adjust(120, 1, 1).rgba; !slices.Equal(g[:4], []byte{40, 200, 40, 255}) || g[8] != 77 {
		t.Error(g)
	}
	if g := p.adjust(-120, 0, .5).rgba; !slices.Equal(g[:4], []byte{100, 100, 100, 255}) {
		t.Error(g)
	}
}

func TestSprings(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		m := open(t, path)
		s := newSprings(m)
		if len(s.joints) == 0 {
			t.Fatal("揺れものがない")
		}
		moved := false
		for k := 0; k < 60; k++ {
			m.setRelQ(m.human["head"], eulerQ(vec3{0, 40 * math.Sin(float64(k)/5)}))
			s.step(1. / 60)
		}
		for _, j := range s.joints {
			q := m.q[j.node]
			if n := q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3]; !(math.Abs(n-1) < 1e-6) {
				t.Fatal("発散した")
			}
			moved = moved || math.Abs(m.relQ(j.node)[3]) < .9999
		}
		if !moved {
			t.Error("揺れていない")
		}
		s.reset()
		for _, j := range s.joints {
			if m.q[j.node] != m.restQ[j.node] {
				t.Error("戻っていない")
			}
		}
	})
}

func TestMeta(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		m := open(t, path)
		a, _ := m.meta()
		m.setMeta(a[0].key, "名前<&>")
		m.setMeta(a[1].key, "甲, 乙")
		b, lic := resave(t, m).meta()
		if b[0].value != "名前<&>" || b[1].value != "甲, 乙" || len(lic) == 0 {
			t.Error(b)
		}
	})
}

func TestBadFiles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.vrm")
	for _, s := range []string{"", "hello world, this is not glb", "glTF\x02\x00\x00\x00" + strings.Repeat("\xff", 20)} {
		os.WriteFile(p, []byte(s), 0o644)
		if _, err := loadModel(p); err == nil {
			t.Errorf("エラーになるべき: %q", s)
		}
	}
}

func TestSettingsFile(t *testing.T) {
	old := cfg
	defer func() { cfg = old }()
	p := filepath.Join(t.TempDir(), "c.json")
	must(t, os.WriteFile(p, []byte(`{"stride": 40, "line": [1,2,3]}`), 0o644))
	must(t, loadSettings(p))
	want := defaults
	want.Stride, want.Line = 40, [3]uint8{1, 2, 3}
	if cfg != want {
		t.Error(cfg)
	}
	b, _ := json.Marshal(settings{})
	os.WriteFile(p, b, 0o644)
	if loadSettings(p) == nil {
		t.Error("0 倍の頭はエラーになるべき")
	}
}

func TestFeetStayOnGround(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		m := open(t, path)
		f, toe := m.posOf("leftFoot")[2], m.posOf("leftToes")[2]
		for _, ph := range []float64{-1, 0, .16, .4, .64} {
			setPose(m, 1, walk, ph, nil)
			low := math.Inf(1)
			for _, s := range []string{"left", "right"} {
				low = math.Min(low, math.Min(m.posOf(s + "Foot")[2]-f, m.posOf(s + "Toes")[2]-toe))
			}
			if math.Abs(low) > 1e-6 {
				t.Error(ph, low)
			}
		}
	})
}

// OpenGL を使う確認は 1 つのスレッドにまとめる
func testRender(t *testing.T) {
	if _, err := os.Stat(sample); err != nil {
		t.Skip("見本モデルがありません")
	}
	r, err := newRenderer()
	must(t, err)
	v1 := filepath.Join(t.TempDir(), "v1.vrm")
	toV1(t, v1)
	cam := view{az: 45, elev: 10, height: 2.2, target: vec3{0, 0, .8}}
	shot := func(m *model, style int) []byte {
		t.Helper()
		if r.m != m {
			must(t, r.setModel(m, true))
		}
		r.upload()
		r.vp, r.light = cam.matrix(200./300), cam.light()
		x, err := r.drawView(200, 300, style, true, false)
		must(t, err)
		if e := glGetError.call(); e != 0 {
			t.Fatalf("OpenGL エラー 0x%x", e)
		}
		return x.pixels()
	}
	stat := func(b []byte) (cover, spread float64) {
		n, s, q := 0., 0., 0.
		for i := 0; i < len(b); i += 4 {
			if b[i+3] > 127 {
				v := float64(b[i])
				n, s, q = n+1, s+v, q+v*v
			}
		}
		return n / float64(len(b)/4), math.Sqrt(q/n - s/n*s/n)
	}
	gap := func(a, b []byte) (d int) {
		for i := range a {
			d = max(d, int(a[i])-int(b[i]), int(b[i])-int(a[i]))
		}
		return
	}
	a, b := open(t, sample), open(t, v1)
	for _, m := range []*model{a, b} {
		if m.posOf("leftHand")[0] > -.3 || m.posOf("rightHand")[0] < .3 {
			t.Error("向きが違う")
		}
		for style := 0; style < 3; style++ {
			if c, s := stat(shot(m, style)); c < .05 || c > .6 || s < 20 {
				t.Error("絵がおかしい", style, c, s)
			}
		}
		setPose(m, 2, walk, .16, nil)
	}
	if d := gap(shot(a, styleSprite), shot(b, styleSprite)); d > 2 {
		t.Error("0.x と 1.0 で絵が違う", d)
	}
	cam = view{height: .4, target: vec3{0, 0, a.posOf("head")[2] + .05}}
	a.reset()
	x := shot(a, styleMToon)
	a.weights["Joy"] = 1
	y := shot(a, styleMToon)
	if gap(x, y) < 50 {
		t.Error("表情が変わらない")
	}
	delete(a.weights, "Joy")
	for _, p := range a.prims {
		if p.material == 6 {
			a.hidden[p.id] = true
		}
	}
	z := shot(a, styleMToon)
	if c, _ := stat(z); c >= first(stat(x)) {
		t.Error("非表示にならない")
	}
	if d := gap(z, shot(resave(t, a), styleMToon)); d > 2 {
		t.Error("保存すると非表示が戻る", d)
	}
	testSheets(t, r)
}

func first(a, _ float64) float64 { return a }
