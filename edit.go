package main

// モデルの編集と保存。JSON (doc) を唯一の正とし、変えたら rebind で読み直す

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
)

type obj = map[string]any

func parseDoc(js []byte) (d obj, err error) {
	dec := json.NewDecoder(bytes.NewReader(js))
	dec.UseNumber() // 数値の表記をそのまま保つ
	err = dec.Decode(&d)
	return
}

func writeDoc(d obj) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(d); err != nil {
		panic(err)
	}
	return bytes.TrimSpace(b.Bytes())
}

// 入れ子の値をたどる。無ければ nil
func dig(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, _ := v.(obj)
			v = m[k]
		case int:
			a, _ := v.([]any)
			if k < 0 || k >= len(a) {
				return nil
			}
			v = a[k]
		}
	}
	return v
}

func digObj(v any, path ...any) obj { o, _ := dig(v, path...).(obj); return o }
func digList(v any, path ...any) []any {
	a, _ := dig(v, path...).([]any)
	return a
}

// 子のオブジェクトを返す。無ければ作る
func child(o obj, key string) obj {
	c, ok := o[key].(obj)
	if !ok {
		c = obj{}
		o[key] = c
	}
	return c
}

func number(v any) float64 {
	switch n := v.(type) {
	case json.Number:
		f, _ := n.Float64()
		return f
	case float64:
		return n
	case int:
		return float64(n)
	}
	return 0
}

func list(v ...float64) []any {
	a := make([]any, len(v))
	for i := range v {
		a[i] = v[i]
	}
	return a
}

func (m *model) openForEdit() (err error) {
	m.doc, err = parseDoc(m.js)
	m.images, m.raw, m.body, m.hidden = map[int]*pixels{}, map[partID]float64{}, map[string]float64{}, map[partID]bool{}
	m.floor = m.lowest()
	return
}

// 編集した doc を各所へ反映する
func (m *model) rebind() {
	m.js = writeDoc(m.doc)
	m.j = gltf{}
	if err := json.Unmarshal(m.js, &m.j); err != nil {
		panic(err)
	}
	m.readExpressions()
	m.readMaterials()
}

func (m *model) vrm() obj {
	if m.v1 {
		return digObj(m.doc, "extensions", "VRMC_vrm")
	}
	return digObj(m.doc, "extensions", "VRM")
}

// ---- 履歴 ----

type snapshot struct {
	js                 []byte
	views              [][]byte
	images             map[int]*pixels
	weights, body      map[string]float64
	raw                map[partID]float64
	hidden             map[partID]bool
	t, s, restT, restS []vec3
	q                  []quat
}

func (m *model) snapshot() *snapshot {
	return &snapshot{m.js, slices.Clone(m.views), maps.Clone(m.images), maps.Clone(m.weights), maps.Clone(m.body), maps.Clone(m.raw),
		maps.Clone(m.hidden), slices.Clone(m.t), slices.Clone(m.s), slices.Clone(m.restT), slices.Clone(m.restS), slices.Clone(m.q)}
}

func (m *model) restore(s *snapshot) {
	m.doc, _ = parseDoc(s.js)
	m.views, m.images, m.weights, m.body, m.raw, m.hidden = slices.Clone(s.views), maps.Clone(s.images), maps.Clone(s.weights),
		maps.Clone(s.body), maps.Clone(s.raw), maps.Clone(s.hidden)
	copy(m.t, s.t)
	copy(m.s, s.s)
	copy(m.q, s.q)
	copy(m.restT, s.restT)
	copy(m.restS, s.restS)
	m.dirty = true
	m.rebind()
}

// ---- 表情 ----

func (m *model) setExpression(name string, binds []bind) {
	if m.v1 {
		ex, kind := child(m.vrm(), "expressions"), "custom"
		if dig(ex, "preset", name) != nil {
			kind = "preset"
		}
		out := []any{}
		for _, b := range binds {
			for i, n := range m.j.Nodes {
				if n.Mesh != nil && *n.Mesh == b.mesh {
					out = append(out, obj{"node": i, "index": b.index, "weight": b.weight})
					break
				}
			}
		}
		e := child(child(ex, kind), name)
		e["morphTargetBinds"] = out
		e["isBinary"] = false
	} else {
		out := []any{}
		for _, b := range binds {
			out = append(out, obj{"mesh": b.mesh, "index": b.index, "weight": b.weight * 100})
		}
		master := child(m.vrm(), "blendShapeMaster")
		groups := digList(master, "blendShapeGroups")
		found := false
		for _, g := range groups {
			if g := g.(obj); g["name"] == name {
				g["binds"], g["isBinary"], found = out, false, true
				break
			}
		}
		if !found {
			groups = append(groups, obj{"name": name, "presetName": "unknown", "binds": out, "materialValues": []any{}, "isBinary": false})
		}
		master["blendShapeGroups"] = groups
	}
	m.rebind()
}

func (m *model) deleteExpression(name string) {
	if m.v1 {
		delete(digObj(m.vrm(), "expressions", "preset"), name)
		delete(digObj(m.vrm(), "expressions", "custom"), name)
	} else {
		master := child(m.vrm(), "blendShapeMaster")
		master["blendShapeGroups"] = slices.DeleteFunc(digList(master, "blendShapeGroups"), func(g any) bool { return dig(g, "name") == name })
	}
	delete(m.weights, name)
	m.rebind()
}

// 今の顔をモーフの組み合わせで表す
func (m *model) currentBinds() (out []bind) {
	seen := map[int]bool{}
	for _, g := range m.geoms {
		if seen[g.mesh] {
			continue
		}
		seen[g.mesh] = true
		for i, w := range m.morphWeights(g.mesh) {
			if w > 1e-4 {
				out = append(out, bind{g.mesh, i, math.Min(1, w)})
			}
		}
	}
	return
}

func (m *model) morphNames(mesh int) []string {
	n := len(m.targets(mesh))
	names := make([]string, n)
	x := m.j.Meshes[mesh]
	var e struct{ TargetNames []string }
	json.Unmarshal(x.Extras, &e)
	for _, p := range x.Primitives {
		if len(e.TargetNames) == 0 {
			json.Unmarshal(p.Extras, &e)
		}
	}
	for i := range names {
		names[i] = fmt.Sprintf("morph%d", i)
		if i < len(e.TargetNames) {
			names[i] = e.TargetNames[i]
		}
	}
	return names
}

// ---- 材質。色は sRGB 0..1 で受け取る ----

func (m *model) setMaterial(i int, field string, v ...float64) {
	mat := digObj(m.doc, "materials", i)
	var m0, vec, num, m1 obj
	if m.materials[i].mtoon {
		if m.v1 {
			m1 = digObj(mat, "extensions", "VRMC_materials_mtoon")
		} else {
			m0 = digObj(m.vrm(), "materialProperties", i)
			vec, num = child(m0, "vectorProperties"), child(m0, "floatProperties")
		}
	}
	lin := func() []any { return list(toLinear(v[0]), toLinear(v[1]), toLinear(v[2])) }
	switch field {
	case "color":
		a := m.materials[i].color[3]
		child(mat, "pbrMetallicRoughness")["baseColorFactor"] = append(lin(), a)
		if m0 != nil {
			vec["_Color"] = list(v[0], v[1], v[2], a)
		}
	case "shade", "line":
		k0, k1 := "_ShadeColor", "shadeColorFactor"
		if field == "line" {
			k0, k1 = "_OutlineColor", "outlineColorFactor"
		}
		if m0 != nil {
			vec[k0] = list(v[0], v[1], v[2], 1)
		} else if m1 != nil {
			m1[k1] = lin()
		}
	case "cutoff":
		mat["alphaCutoff"] = v[0]
		if m0 != nil {
			num["_Cutoff"] = v[0]
		}
	case "shift", "toony":
		k0, k1 := "_ShadeShift", "shadingShiftFactor"
		if field == "toony" {
			k0, k1 = "_ShadeToony", "shadingToonyFactor"
		}
		if m0 != nil {
			num[k0] = v[0]
		} else if m1 != nil {
			m1[k1] = v[0]
		}
	case "lineWidth": // メートル
		if m0 != nil {
			num["_OutlineWidth"] = v[0] * 100
			if v[0] > 0 && number(num["_OutlineWidthMode"]) == 0 {
				num["_OutlineWidthMode"] = 1
				child(m0, "keywordMap")["MTOON_OUTLINE_WIDTH_WORLD"] = true
			}
		} else if m1 != nil {
			m1["outlineWidthFactor"] = v[0]
			if s, _ := m1["outlineWidthMode"].(string); v[0] > 0 && (s == "" || s == "none") {
				m1["outlineWidthMode"] = "worldCoordinates"
			}
		}
	}
	m.rebind()
}

// 画像を他の材質と共用しないよう複製して付け替え、新しい画像番号を返す
func (m *model) isolate(mi, img int) int {
	shared := false
	for i, x := range m.materials {
		shared = shared || i != mi && (x.image == img || x.shadeImg == img)
	}
	if !shared {
		return img
	}
	images, textures := digList(m.doc, "images"), digList(m.doc, "textures")
	views := digList(m.doc, "bufferViews")
	src := m.j.Images[img]
	mime := src.MimeType
	if mime == "" {
		mime = "image/png"
	}
	n := len(images)
	data := m.view(src.BufferView)
	m.doc["images"] = append(images, obj{"name": fmt.Sprintf("%s_%d", m.materials[mi].name, n), "mimeType": mime, "bufferView": len(views)})
	m.doc["bufferViews"] = append(views, obj{"buffer": 0, "byteOffset": 0, "byteLength": len(data)})
	m.views = append(m.views, data)
	if p := m.images[img]; p != nil {
		m.images[n] = p
	}
	mat := digObj(m.doc, "materials", mi)
	props := digObj(m.vrm(), "materialProperties", mi, "textureProperties")
	repoint := func(ref obj, old int) int { // 同じ設定で新しい画像を指す texture を足す
		t := obj{"source": n}
		if s := dig(textures, old, "sampler"); s != nil {
			t["sampler"] = s
		}
		textures = append(textures, t)
		if ref != nil {
			ref["index"] = len(textures) - 1
		}
		return len(textures) - 1
	}
	x := m.materials[mi]
	if x.image == img {
		ref := digObj(mat, "pbrMetallicRoughness", "baseColorTexture")
		t := repoint(ref, int(number(ref["index"])))
		if props != nil && x.mtoon {
			props["_MainTex"] = t
		}
	}
	if x.shadeImg == img && x.mtoon {
		if m.v1 {
			ref := digObj(mat, "extensions", "VRMC_materials_mtoon", "shadeMultiplyTexture")
			repoint(ref, int(number(ref["index"])))
		} else {
			props["_ShadeTexture"] = repoint(nil, int(number(props["_ShadeTexture"])))
		}
	}
	m.doc["textures"] = textures
	m.rebind()
	return n
}

func (m *model) pixelsOf(img int) (*pixels, error) {
	if p := m.images[img]; p != nil {
		return p, nil
	}
	if ch := m.decoding[img]; ch != nil {
		delete(m.decoding, img)
		d := <-ch
		return d.p, d.err
	}
	return decodeImage(m.view(m.j.Images[img].BufferView))
}

// 色相 (度)・彩度・明度を変えた新しい画像を返す
func (p *pixels) adjust(hue, sat, val float64) *pixels {
	out := &pixels{p.w, p.h, make([]byte, len(p.rgba))}
	shift := float32(math.Mod(hue/60+12, 6))
	s32, v32 := float32(sat), float32(val)
	var wg sync.WaitGroup
	const rows = 128
	for y := 0; y < p.h; y += rows {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := y * p.w * 4; i < min(y+rows, p.h)*p.w*4; i += 4 {
				r, g, b := float32(p.rgba[i]), float32(p.rgba[i+1]), float32(p.rgba[i+2])
				hi, lo := max(r, g, b), min(r, g, b)
				d, h := hi-lo, float32(0)
				if d > 0 {
					switch hi {
					case r:
						h = (g - b) / d
					case g:
						h = (b-r)/d + 2
					default:
						h = (r-g)/d + 4
					}
				}
				if h += shift; h < 0 {
					h += 6
				} else if h >= 6 {
					h -= 6
				}
				s := float32(0)
				if hi > 0 {
					s = min(1, d/hi*s32)
				}
				v := min(255, hi*v32)
				ch := func(n float32) byte { // n = 5, 3, 1 -> R, G, B
					k := n + h
					if k >= 6 {
						k -= 6
					}
					return byte(v - v*s*max(0, min(k, 4-k, 1)) + .5)
				}
				out.rgba[i], out.rgba[i+1], out.rgba[i+2], out.rgba[i+3] = ch(5), ch(3), ch(1), p.rgba[i+3]
			}
		}()
	}
	wg.Wait()
	return out
}

// ---- 体型 ----

var bodyParts = []struct {
	name  string
	bones []string
}{{"全身", []string{"hips"}}, {"頭", []string{"head"}}, {"腕", []string{"leftUpperArm", "rightUpperArm"}},
	{"手", []string{"leftHand", "rightHand"}}, {"脚", []string{"leftUpperLeg", "rightUpperLeg"}}, {"足", []string{"leftFoot", "rightFoot"}}}

func (m *model) lowest() float64 {
	z := math.Inf(1)
	m.eachVertex("", func(v vec3) { z = math.Min(z, v[2]) })
	return z
}

// 部位を拡大縮小し、足元の高さを保つ。ポーズは維持する
func (m *model) setBody(part string, scale float64) {
	keep := m.getPose()
	m.body[part] = scale
	for _, p := range bodyParts {
		k, ok := m.body[p.name]
		if !ok {
			k = 1
		}
		for _, b := range p.bones {
			if i, ok := m.human[b]; ok {
				m.restS[i] = m.baseS[i].scale(k)
			}
		}
	}
	h := m.human["hips"]
	m.restT[h] = m.baseT[h]
	m.reset()
	m.move("hips", vec3{0, 0, m.floor - m.lowest()})
	m.restT[h] = m.t[h]
	m.applyPose(keep)
}

// ---- ポーズの保存と読み込み ----

func (m *model) relQ(i int) quat { return m.restQ[i].inv().mul(m.q[i]) }
func (m *model) setRelQ(i int, q quat) {
	m.q[i] = m.restQ[i].mul(q.unit()).unit()
	m.dirty = true
}

func (m *model) getPose() *pose {
	p := &pose{Bones: map[string]quat{}, Expressions: map[string]float64{}}
	for k, i := range m.human {
		if q := m.relQ(i); math.Abs(math.Abs(q[3])-1) > 1e-9 {
			p.Bones[k] = q
		}
	}
	h := m.human["hips"]
	p.Hips = m.t[h].add(m.restT[h].scale(-1))
	for k, v := range m.weights {
		if v != 0 {
			p.Expressions[k] = v
		}
	}
	return p
}

// 骨だけを変える (表情は変えない)
func (m *model) applyPose(p *pose) {
	m.reset()
	for k, q := range p.Bones {
		if i, ok := m.human[k]; ok {
			m.setRelQ(i, q)
		}
	}
	h := m.human["hips"]
	m.t[h] = m.t[h].add(p.Hips)
	m.dirty = true
}

// ---- 保存 ----

// 保存用の複製
type writer struct {
	doc   obj
	views [][]byte
}

func (w *writer) addView(b []byte) int {
	w.doc["bufferViews"] = append(digList(w.doc, "bufferViews"), obj{"buffer": 0})
	w.views = append(w.views, b)
	return len(w.views) - 1
}

// accessor の中身を float32 の新しいデータに差し替える
func (w *writer) put(index, width int, data []float32) {
	b := make([]byte, len(data)*4)
	for i, v := range data {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(v))
	}
	all := digList(w.doc, "accessors")
	a := all[index].(obj)
	shared := a["sparse"] != nil || a["bufferView"] == nil
	for i, x := range all {
		shared = shared || i != index && dig(x, "bufferView") == a["bufferView"]
	}
	if shared {
		a["bufferView"] = w.addView(b)
	} else {
		v := int(number(a["bufferView"]))
		w.views[v] = b
		delete(digObj(w.doc, "bufferViews", v), "byteStride")
	}
	delete(a, "sparse")
	delete(a, "byteOffset")
	delete(a, "normalized")
	a["componentType"] = 5126
	if a["min"] != nil || a["max"] != nil {
		lo, hi := make([]float64, width), make([]float64, width)
		for k := range lo {
			lo[k], hi[k] = math.Inf(1), math.Inf(-1)
		}
		for i, v := range data {
			lo[i%width], hi[i%width] = math.Min(lo[i%width], float64(v)), math.Max(hi[i%width], float64(v))
		}
		a["min"], a["max"] = list(lo...), list(hi...)
	}
}

// 編集結果を VRM として保存する。ポーズは含めず、体型は頂点へ焼き込む
func (m *model) save(path string) error {
	doc, err := parseDoc(m.js)
	if err != nil {
		return err
	}
	w := &writer{doc, slices.Clone(m.views)}
	for _, k := range m.body {
		if math.Abs(k-1) > 1e-6 {
			m.bake(w)
			break
		}
	}
	for id, on := range m.hidden { // 面を潰れた三角形 1 枚にする。番号がずれないので表情などの参照は保たれる
		if on {
			acc := digList(doc, "accessors")
			doc["accessors"] = append(acc, obj{"bufferView": w.addView(make([]byte, 12)), "componentType": 5125, "count": 3, "type": "SCALAR"})
			digObj(doc, "meshes", id[0], "primitives", id[1])["indices"] = len(acc)
		}
	}
	var wg sync.WaitGroup
	errs := make([]error, len(m.j.Images))
	for i, p := range m.images {
		if i < len(errs) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				w.views[m.j.Images[i].BufferView], errs[i] = encodePNG(p.image())
			}()
			digObj(doc, "images", i)["mimeType"] = "image/png"
		}
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return w.write(path)
}

func (w *writer) write(path string) error {
	at := 0
	for i, v := range digList(w.doc, "bufferViews") {
		o := v.(obj)
		o["buffer"], o["byteOffset"], o["byteLength"] = 0, at, len(w.views[i])
		at += (len(w.views[i]) + 3) &^ 3
	}
	w.doc["buffers"] = []any{obj{"byteLength": at}}
	js := writeDoc(w.doc)
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	out := make([]byte, 0, 28+len(js)+at)
	u := binary.LittleEndian.AppendUint32
	out = u(u(append(out, "glTF"...), 2), uint32(28+len(js)+at))
	out = append(u(u(out, uint32(len(js))), 0x4E4F534A), js...)
	out = u(u(out, uint32(at)), 0x004E4942)
	for _, v := range w.views {
		out = append(out, v...)
		for ; len(out)%4 != 0; out = append(out, 0) {
		}
	}
	// 途中で失敗しても元のファイルを壊さないよう、別名に書いてから置き換える
	if err := os.WriteFile(path+".tmp", out, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// ボーンの倍率を 1 に戻し、見た目が同じになるよう頂点と骨の位置へ移す
func (m *model) bake(w *writer) {
	n := len(m.parent)
	was, now, rot, size := make([]mat4, n), make([]mat4, n), make([]mat4, n), make([]float64, n)
	for _, i := range m.order {
		was[i], rot[i] = trs(m.restT[i], m.restQ[i], m.restS[i]), trs(vec3{}, m.restQ[i], vec3{1, 1, 1})
		d, p := vec3{}, m.parent[i]
		if p >= 0 {
			was[i], rot[i] = was[p].mul(was[i]), rot[p].mul(rot[i])
			d = was[p].point(vec3{}).scale(-1)
		}
		at := was[i].point(vec3{})
		now[i] = rot[i]
		now[i][0][3], now[i][1][3], now[i][2][3] = at[0], at[1], at[2]
		if d = at.add(d); p >= 0 {
			d = rot[p].dirT(d)
		}
		o := digObj(w.doc, "nodes", i)
		o["translation"], o["rotation"] = list(d[:]...), list(m.restQ[i][:]...)
		delete(o, "scale")
		delete(o, "matrix")
		size[i] = math.Cbrt(math.Abs(was[i].det()))
	}
	vecs := func(data []float32, mats []mat4, f func(a *mat4, v vec3) vec3) []float32 {
		out := make([]float32, len(data))
		for i := range mats {
			v := f(&mats[i], vec3{float64(data[i*3]), float64(data[i*3+1]), float64(data[i*3+2])})
			for k := range v {
				out[i*3+k] = float32(v[k])
			}
		}
		return out
	}
	for gi := range m.geoms {
		g := &m.geoms[gi]
		var jm []mat4
		if g.skin < 0 {
			jm = []mat4{now[g.node].inv().mul(was[g.node])}
		} else {
			for k, b := range m.j.Skins[g.skin].Joints {
				jm = append(jm, was[b].mul(m.ibm[g.skin][k]))
			}
		}
		mats := make([]mat4, len(g.pos)/3)
		for i := range mats {
			for k := i * 4; k < i*4+4; k++ {
				if x := float64(g.weights[k]); x != 0 {
					for r := 0; r < 4; r++ {
						for c := 0; c < 4; c++ {
							mats[i][r][c] += x * jm[int(g.joints[k])][r][c]
						}
					}
				}
			}
		}
		dir := func(a *mat4, v vec3) vec3 { return a.dir(v) }
		// 法線の差分は倍率を除いて回転だけ反映する
		dirN := func(a *mat4, v vec3) vec3 { return a.dir(v).scale(1 / math.Max(math.Cbrt(math.Abs(a.det())), 1e-9)) }
		var p struct {
			attrs   map[string]int
			targets []map[string]int
		}
		for _, q := range m.prims {
			if q.geom == gi {
				x := m.j.Meshes[q.id[0]].Primitives[q.id[1]]
				p.attrs, p.targets = x.Attributes, x.Targets
				break
			}
		}
		w.put(p.attrs["POSITION"], 3, vecs(g.pos, mats, func(a *mat4, v vec3) vec3 { return a.point(v) }))
		if a, ok := p.attrs["NORMAL"]; ok {
			w.put(a, 3, vecs(g.nrm, mats, func(a *mat4, v vec3) vec3 {
				if v = a.dir(v); v.dot(v) < 1e-18 {
					return v
				}
				return v.unit()
			}))
		}
		for _, t := range p.targets {
			if a, ok := t["POSITION"]; ok {
				w.put(a, 3, vecs(m.read(a), mats, dir))
			}
			if a, ok := t["NORMAL"]; ok {
				w.put(a, 3, vecs(m.read(a), mats, dirN))
			}
		}
	}
	for _, s := range m.j.Skins {
		if s.InverseBindMatrices != nil {
			var f []float32
			for _, b := range s.Joints {
				a := now[b].inv().f32()
				f = append(f, a[:]...)
			}
			w.put(*s.InverseBindMatrices, 16, f)
		}
	}
	m.scaleSprings(w.doc, size)
}

// 揺れものの当たり判定なども体型に合わせる
func (m *model) scaleSprings(doc obj, size []float64) {
	mul := func(o obj, key string, k float64) {
		switch v := o[key].(type) {
		case nil:
		case obj:
			for a, b := range v {
				v[a] = number(b) * k
			}
		case []any:
			for i := range v {
				v[i] = number(v[i]) * k
			}
		default:
			o[key] = number(v) * k
		}
	}
	at := func(v any) float64 {
		if i := int(number(v)); v != nil && i >= 0 && i < len(size) {
			return size[i]
		}
		return 1
	}
	head := size[m.human["head"]]
	if m.v1 {
		sb := digObj(doc, "extensions", "VRMC_springBone")
		for _, c := range digList(sb, "colliders") {
			for _, shape := range digObj(c, "shape") {
				if o, ok := shape.(obj); ok {
					for _, key := range []string{"offset", "tail", "radius"} {
						mul(o, key, at(dig(c, "node")))
					}
				}
			}
		}
		for _, s := range digList(sb, "springs") {
			for _, j := range digList(s, "joints") {
				mul(j.(obj), "hitRadius", at(dig(j, "node")))
			}
		}
		if o := digObj(doc, "extensions", "VRMC_vrm", "lookAt"); o != nil {
			mul(o, "offsetFromHeadBone", head)
		}
		return
	}
	v := digObj(doc, "extensions", "VRM")
	for _, g := range digList(v, "secondaryAnimation", "colliderGroups") {
		for _, c := range digList(g, "colliders") {
			mul(c.(obj), "offset", at(dig(g, "node")))
			mul(c.(obj), "radius", at(dig(g, "node")))
		}
	}
	for _, g := range digList(v, "secondaryAnimation", "boneGroups") {
		if b := digList(g, "bones"); len(b) > 0 {
			mul(g.(obj), "hitRadius", at(b[0]))
		}
	}
	if o := digObj(v, "firstPerson"); o != nil {
		mul(o, "firstPersonBoneOffset", head)
	}
}

// ---- 情報 ----

type metaField struct{ key, label, value string }

func (m *model) meta() (edit, license []metaField) {
	meta := child(m.vrm(), "meta")
	names := []metaField{{"title", "タイトル", ""}, {"author", "作者", ""}, {"version", "バージョン", ""}, {"contactInformation", "連絡先", ""}, {"reference", "参照", ""}}
	if m.v1 {
		names = []metaField{{"name", "タイトル", ""}, {"authors", "作者 (, 区切り)", ""}, {"version", "バージョン", ""}, {"contactInformation", "連絡先", ""}, {"copyrightInformation", "著作権表示", ""}}
	}
	text := func(v any) string {
		if a, ok := v.([]any); ok {
			s := ""
			for i, x := range a {
				if i > 0 {
					s += ", "
				}
				s += fmt.Sprint(x)
			}
			return s
		}
		if v == nil {
			return ""
		}
		return fmt.Sprint(v)
	}
	used := map[string]bool{"texture": true, "thumbnailImage": true}
	for _, f := range names {
		f.value, used[f.key] = text(meta[f.key]), true
		edit = append(edit, f)
	}
	for k, v := range meta {
		if !used[k] {
			license = append(license, metaField{k, k, text(v)})
		}
	}
	sort.Slice(license, func(i, j int) bool { return license[i].key < license[j].key })
	return
}

func (m *model) setMeta(key, text string) {
	var v any = text
	if key == "authors" {
		a := []any{}
		for _, s := range strings.Split(text, ",") {
			if s = strings.TrimSpace(s); s != "" {
				a = append(a, s)
			}
		}
		v = a
	}
	child(m.vrm(), "meta")[key] = v
	m.js = writeDoc(m.doc)
}
