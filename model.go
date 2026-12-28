package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
)

// ---- glTF / VRM の JSON (使う項目だけ) ----

type texRef struct {
	Index      *int
	Extensions struct {
		T *struct{ Offset, Scale *[2]float64 } `json:"KHR_texture_transform"`
	}
}
type accessor struct {
	BufferView    *int
	ByteOffset    int
	ComponentType int
	Count         int
	Type          string
	Normalized    bool
	Sparse        *struct {
		Count   int
		Indices struct{ BufferView, ByteOffset, ComponentType int }
		Values  struct{ BufferView, ByteOffset int }
	}
}
type gltf struct {
	ExtensionsRequired []string
	Buffers            []struct{ Uri string }
	BufferViews        []struct{ ByteOffset, ByteLength, ByteStride int }
	Accessors          []accessor
	Nodes              []struct {
		Name                         string
		Children                     []int
		Translation, Scale, Rotation []float64
		Matrix                       []float64
		Mesh, Skin                   *int
	}
	Meshes []struct {
		Extras     json.RawMessage
		Primitives []struct {
			Extras     json.RawMessage
			Attributes map[string]int
			Indices    *int
			Material   *int
			Mode       *int
			Targets    []map[string]int
		}
	}
	Skins []struct {
		InverseBindMatrices *int
		Joints              []int
	}
	Materials []struct {
		Name                 string
		AlphaMode            string
		AlphaCutoff          *float64
		DoubleSided          bool
		EmissiveFactor       []float64
		EmissiveTexture      *texRef
		PbrMetallicRoughness struct {
			BaseColorFactor  []float64
			BaseColorTexture *texRef
		}
		Extensions struct {
			Emissive *struct{ EmissiveStrength *float64 } `json:"KHR_materials_emissive_strength"`
			MToon    *struct {
				RenderQueueOffsetNumber                                    int
				ShadeColorFactor, OutlineColorFactor                       []float64
				ShadingShiftFactor, ShadingToonyFactor, OutlineWidthFactor *float64
				OutlineWidthMode                                           string
				ShadeMultiplyTexture                                       *texRef
			} `json:"VRMC_materials_mtoon"`
		}
	}
	Textures []struct{ Source *int }
	Images   []struct {
		BufferView int
		MimeType   string
	}
	Extensions struct {
		VRM *struct {
			Humanoid struct {
				HumanBones []struct {
					Bone string
					Node int
				}
			}
			BlendShapeMaster struct {
				BlendShapeGroups []struct {
					Name     string
					IsBinary bool
					Binds    []struct {
						Mesh, Index int
						Weight      float64
					}
				}
			}
			MaterialProperties []struct {
				Shader            string
				RenderQueue       *int
				VectorProperties  map[string][]float64
				FloatProperties   map[string]float64
				TextureProperties map[string]int
			}
		}
		VRMC *struct {
			Humanoid struct {
				HumanBones map[string]struct{ Node int }
			}
			Expressions map[string]map[string]struct {
				IsBinary         bool
				MorphTargetBinds []struct {
					Node, Index int
					Weight      float64
				}
			}
		} `json:"VRMC_vrm"`
	}
}

type bind struct {
	mesh, index int
	weight      float64
}
type expression struct {
	binary bool
	binds  []bind
}
type material struct {
	name                       string
	color                      [4]float64 // 色はすべてリニア
	shade, emissive, line      [3]float64
	uv                         [4]float64
	cutoff, shift, toony       float64
	lo, hi                     float64 // 法線・光がこの範囲で陰から明に変わる
	lineWidth                  float64 // メートル
	queue                      int
	image, shadeImg, emitImg   int // -1 = なし
	mtoon, blend, mask, double bool
}
type geometry struct {
	mesh, node, skin int
	pos, nrm, uv     []float32
	joints, weights  []float32
}
type prim struct {
	geom, material int
	id             partID
	indices        []uint32
}

// どのメッシュの何番目の部品か / どのメッシュの何番目のモーフか
type partID [2]int
type model struct {
	path         string
	js           []byte
	j            gltf
	views        [][]byte
	doc          map[string]any  // 編集・保存用の JSON 全体 (知らない項目も保つ)。openForEdit で用意する
	images       map[int]*pixels // 差し替えた画像。PNG への圧縮は保存時に行う
	raw          map[partID]float64
	body         map[string]float64
	hidden       map[partID]bool
	floor        float64
	exprNames    []string
	decoding     map[int]chan decoded
	baseT, baseS []vec3 // ファイルに書かれている値 (体型の変更前)
	v1           bool
	human        map[string]int
	names        map[string]int
	parent       []int
	order        []int
	restT, restS []vec3
	restQ        []quat
	t, s         []vec3
	q            []quat
	w            []mat4
	dirty        bool
	geoms        []geometry
	prims        []prim
	ibm          [][]mat4
	materials    []material
	expr         map[string]expression
	weights      map[string]float64
	toZ          mat4
}

func loadModel(path string) (m *model, err error) {
	defer func() { // 壊れたファイルの範囲外参照もエラーとして返す
		if e := recover(); e != nil {
			m, err = nil, fmt.Errorf("ファイルが壊れています: %v", e)
		}
	}()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 20 || string(data[:4]) != "glTF" || binary.LittleEndian.Uint32(data[4:]) != 2 {
		return nil, errors.New("GLB/VRM ファイルではありません")
	}
	m = &model{path: path, decoding: map[int]chan decoded{}, human: map[string]int{}, names: map[string]int{}, expr: map[string]expression{}, weights: map[string]float64{}}
	var js, blob []byte
	for at := 12; at+8 <= len(data); {
		n, kind := int(binary.LittleEndian.Uint32(data[at:])), binary.LittleEndian.Uint32(data[at+4:])
		if at+8+n > len(data) {
			return nil, errors.New("ファイルが途中で切れています")
		}
		if kind == 0x4E4F534A {
			js = data[at+8 : at+8+n]
		} else if kind == 0x004E4942 {
			blob = data[at+8 : at+8+n]
		}
		at += 8 + n
	}
	m.js = js
	if err := json.Unmarshal(js, &m.j); err != nil {
		return nil, err
	}
	for _, e := range m.j.ExtensionsRequired {
		if e == "KHR_draco_mesh_compression" || e == "EXT_meshopt_compression" {
			return nil, errors.New("圧縮メッシュには対応していません: " + e)
		}
	}
	if len(m.j.Buffers) > 1 || len(m.j.Buffers) == 1 && m.j.Buffers[0].Uri != "" {
		return nil, errors.New("外部バッファを参照するファイルには対応していません")
	}
	m.v1 = m.j.Extensions.VRMC != nil
	if !m.v1 && m.j.Extensions.VRM == nil {
		return nil, errors.New("VRM 拡張が見つかりません")
	}
	for _, v := range m.j.BufferViews {
		m.views = append(m.views, blob[v.ByteOffset:v.ByteOffset+v.ByteLength:v.ByteOffset+v.ByteLength])
	}
	m.readNodes()
	m.readExpressions()
	m.readMaterials()
	m.readMeshes()
	return m, nil
}

func (m *model) readNodes() {
	n := len(m.j.Nodes)
	m.parent = make([]int, n)
	for i := range m.parent {
		m.parent[i] = -1
	}
	for i, x := range m.j.Nodes {
		for _, c := range x.Children {
			m.parent[c] = i
		}
		if _, ok := m.names[x.Name]; !ok {
			m.names[x.Name] = i
		}
		t, q, s := vec3{}, quat{0, 0, 0, 1}, vec3{1, 1, 1}
		if len(x.Matrix) == 16 {
			var a mat4
			for k, v := range x.Matrix {
				a[k%4][k/4] = v
			}
			t = vec3{a[0][3], a[1][3], a[2][3]}
			q, s = decompose(a)
		} else {
			copy(t[:], x.Translation)
			copy(q[:], x.Rotation)
			copy(s[:], x.Scale)
			q = q.unit()
		}
		m.restT, m.restQ, m.restS = append(m.restT, t), append(m.restQ, q), append(m.restS, s)
	}
	m.baseT, m.baseS = append(m.baseT, m.restT...), append(m.baseS, m.restS...)
	var walk func(int)
	walk = func(i int) {
		m.order = append(m.order, i)
		for _, c := range m.j.Nodes[i].Children {
			walk(c)
		}
	}
	for i, p := range m.parent {
		if p < 0 {
			walk(i)
		}
	}
	m.t, m.q, m.s, m.w = make([]vec3, n), make([]quat, n), make([]vec3, n), make([]mat4, n)
	c := mat4{{1}, {0, 0, -1}, {0, 1}, {0, 0, 0, 1}}
	if v := m.j.Extensions.VRMC; v != nil {
		m.toZ = mat4{{-1}, {0, -1}, {0, 0, 1}, {0, 0, 0, 1}}.mul(c)
		for k, b := range v.Humanoid.HumanBones {
			m.human[k] = b.Node
		}
	} else {
		v := m.j.Extensions.VRM
		m.toZ = c
		for _, b := range v.Humanoid.HumanBones {
			if b.Node >= 0 {
				m.human[b.Bone] = b.Node
			}
		}
	}
	m.reset()
}

func (m *model) readExpressions() {
	m.expr, m.exprNames = map[string]expression{}, nil
	if v := m.j.Extensions.VRMC; v != nil {
		for _, kind := range []string{"custom", "preset"} {
			for name, e := range v.Expressions[kind] {
				x := expression{binary: e.IsBinary}
				for _, b := range e.MorphTargetBinds {
					if g := m.j.Nodes[b.Node].Mesh; g != nil {
						x.binds = append(x.binds, bind{*g, b.Index, b.Weight})
					}
				}
				m.expr[name] = x
			}
		}
		for name := range m.expr {
			m.exprNames = append(m.exprNames, name)
		}
		sort.Strings(m.exprNames)
	} else {
		v := m.j.Extensions.VRM
		for _, g := range v.BlendShapeMaster.BlendShapeGroups {
			x := expression{binary: g.IsBinary}
			for _, b := range g.Binds {
				x.binds = append(x.binds, bind{b.Mesh, b.Index, b.Weight / 100})
			}
			if _, ok := m.expr[g.Name]; !ok {
				m.exprNames = append(m.exprNames, g.Name)
			}
			m.expr[g.Name] = x
		}
	}
}

func decompose(a mat4) (quat, vec3) {
	var s vec3
	for c := 0; c < 3; c++ {
		s[c] = math.Sqrt(a[0][c]*a[0][c] + a[1][c]*a[1][c] + a[2][c]*a[2][c])
		for r := 0; r < 3; r++ {
			a[r][c] /= s[c]
		}
	}
	// 4 通りの式のうち桁落ちしないものを選ぶ
	w := 1 + a[0][0] + a[1][1] + a[2][2]
	x := 1 + a[0][0] - a[1][1] - a[2][2]
	y := 1 - a[0][0] + a[1][1] - a[2][2]
	z := 1 - a[0][0] - a[1][1] + a[2][2]
	switch math.Max(math.Max(w, x), math.Max(y, z)) {
	case w:
		return quat{a[2][1] - a[1][2], a[0][2] - a[2][0], a[1][0] - a[0][1], w}.unit(), s
	case x:
		return quat{x, a[1][0] + a[0][1], a[0][2] + a[2][0], a[2][1] - a[1][2]}.unit(), s
	case y:
		return quat{a[1][0] + a[0][1], y, a[2][1] + a[1][2], a[0][2] - a[2][0]}.unit(), s
	}
	return quat{a[0][2] + a[2][0], a[2][1] + a[1][2], z, a[1][0] - a[0][1]}.unit(), s
}

// texture 番号 -> 画像番号
func (m *model) imageOf(t int) int {
	if t >= 0 && t < len(m.j.Textures) && m.j.Textures[t].Source != nil {
		return *m.j.Textures[t].Source
	}
	return -1
}

func (m *model) refImage(t *texRef) int {
	if t == nil || t.Index == nil {
		return -1
	}
	return m.imageOf(*t.Index)
}

func or[T any](p *T, v T) T {
	if p != nil {
		return *p
	}
	return v
}

// MToon の 0.x / 1.0 の差はここで吸収する
func (m *model) readMaterials() {
	m.materials = nil
	for i, x := range m.j.Materials {
		a := material{name: x.Name, color: [4]float64{1, 1, 1, 1}, uv: [4]float64{0, 0, 1, 1}, cutoff: or(x.AlphaCutoff, .5),
			lo: -.5, hi: .5, double: x.DoubleSided, blend: x.AlphaMode == "BLEND", mask: x.AlphaMode == "MASK",
			image: m.refImage(x.PbrMetallicRoughness.BaseColorTexture), emitImg: m.refImage(x.EmissiveTexture)}
		copy(a.color[:], x.PbrMetallicRoughness.BaseColorFactor)
		copy(a.emissive[:], x.EmissiveFactor)
		if e := x.Extensions.Emissive; e != nil {
			for k := range a.emissive {
				a.emissive[k] *= or(e.EmissiveStrength, 1)
			}
		}
		if t := x.PbrMetallicRoughness.BaseColorTexture; t != nil && t.Extensions.T != nil {
			if e := t.Extensions.T; e.Offset != nil {
				copy(a.uv[:2], e.Offset[:])
			}
			if e := t.Extensions.T; e.Scale != nil {
				copy(a.uv[2:], e.Scale[:])
			}
		}
		a.shadeImg = a.image
		if v := m.j.Extensions.VRM; !m.v1 && i < len(v.MaterialProperties) && v.MaterialProperties[i].Shader == "VRM/MToon" {
			p := v.MaterialProperties[i]
			vec := func(k string) [4]float64 { // sRGB で保存されている
				c := [4]float64{1, 1, 1, 1}
				if k == "_OutlineColor" {
					c = [4]float64{0, 0, 0, 1}
				}
				copy(c[:], p.VectorProperties[k])
				return [4]float64{toLinear(c[0]), toLinear(c[1]), toLinear(c[2]), c[3]}
			}
			num := func(k string, d float64) float64 {
				if f, ok := p.FloatProperties[k]; ok {
					return f
				}
				return d
			}
			a.mtoon, a.queue, a.color = true, or(p.RenderQueue, 2000), vec("_Color")
			sc, lc := vec("_ShadeColor"), vec("_OutlineColor")
			copy(a.shade[:], sc[:3])
			copy(a.line[:], lc[:3])
			a.shift, a.toony = num("_ShadeShift", 0), num("_ShadeToony", .9)
			a.lo, a.hi = a.shift, 1+(a.shift-1)*a.toony
			if num("_OutlineWidthMode", 0) != 0 {
				a.lineWidth = num("_OutlineWidth", 0) * .01
			}
			a.shadeImg = -1
			if t, ok := p.TextureProperties["_ShadeTexture"]; ok {
				a.shadeImg = m.imageOf(t)
			}
		} else if t := x.Extensions.MToon; t != nil {
			a.mtoon, a.queue = true, t.RenderQueueOffsetNumber
			a.shade = [3]float64{1, 1, 1}
			copy(a.shade[:], t.ShadeColorFactor)
			copy(a.line[:], t.OutlineColorFactor)
			a.shift, a.toony = or(t.ShadingShiftFactor, 0), or(t.ShadingToonyFactor, .9)
			a.lo, a.hi = -1+a.toony-a.shift, 1-a.toony-a.shift
			if t.OutlineWidthMode != "" && t.OutlineWidthMode != "none" {
				a.lineWidth = or(t.OutlineWidthFactor, 0)
			}
			a.shadeImg = m.refImage(t.ShadeMultiplyTexture)
		} else {
			copy(a.shade[:], a.color[:3])
		}
		m.materials = append(m.materials, a)
	}
}

func (m *model) view(i int) []byte { return m.views[i] }

var width = map[string]int{"SCALAR": 1, "VEC2": 2, "VEC3": 3, "VEC4": 4, "MAT4": 16}
var bytesOf = map[int]int{5120: 1, 5121: 1, 5122: 2, 5123: 2, 5125: 4, 5126: 4}

func (m *model) scan(view, offset, ctype, w, n int, norm bool, put func(i int, v float64)) {
	b, size := m.view(view), bytesOf[ctype]
	stride := m.j.BufferViews[view].ByteStride
	if stride == 0 {
		stride = size * w
	}
	for i := 0; i < n; i++ {
		for k := 0; k < w; k++ {
			p, v, top := b[offset+i*stride+k*size:], 0., 1.
			switch ctype {
			case 5120:
				v, top = float64(int8(p[0])), 127
			case 5121:
				v, top = float64(p[0]), 255
			case 5122:
				v, top = float64(int16(binary.LittleEndian.Uint16(p))), 32767
			case 5123:
				v, top = float64(binary.LittleEndian.Uint16(p)), 65535
			case 5125:
				v, top = float64(binary.LittleEndian.Uint32(p)), math.MaxUint32
			case 5126:
				v = float64(math.Float32frombits(binary.LittleEndian.Uint32(p)))
			}
			if norm {
				v = math.Max(v/top, -1)
			}
			put(i*w+k, v)
		}
	}
}

func (m *model) read(i int) []float32 {
	a := m.j.Accessors[i]
	w, norm := width[a.Type], a.Normalized && a.ComponentType != 5126
	out := make([]float32, a.Count*w)
	if a.BufferView != nil {
		m.scan(*a.BufferView, a.ByteOffset, a.ComponentType, w, a.Count, norm, func(i int, v float64) { out[i] = float32(v) })
	}
	if s := a.Sparse; s != nil {
		at := make([]int, s.Count)
		m.scan(s.Indices.BufferView, s.Indices.ByteOffset, s.Indices.ComponentType, 1, s.Count, false, func(i int, v float64) { at[i] = int(v) })
		m.scan(s.Values.BufferView, s.Values.ByteOffset, a.ComponentType, w, s.Count, norm, func(i int, v float64) { out[at[i/w]*w+i%w] = float32(v) })
	}
	return out
}

func (m *model) readMeshes() {
	seen := map[string]int{}
	for ni, node := range m.j.Nodes {
		if node.Mesh == nil {
			continue
		}
		for pi, p := range m.j.Meshes[*node.Mesh].Primitives {
			if p.Mode != nil && *p.Mode != 4 {
				continue
			}
			key := fmt.Sprint(ni, p.Attributes, p.Targets)
			gi, ok := seen[key]
			if !ok {
				g := geometry{mesh: *node.Mesh, node: ni, skin: -1, pos: m.read(p.Attributes["POSITION"])}
				n := len(g.pos) / 3
				if a, ok := p.Attributes["NORMAL"]; ok {
					g.nrm = m.read(a)
				} else {
					g.nrm = make([]float32, n*3)
					for i := 1; i < n*3; i += 3 {
						g.nrm[i] = 1
					}
				}
				if a, ok := p.Attributes["TEXCOORD_0"]; ok {
					g.uv = m.read(a)
				} else {
					g.uv = make([]float32, n*2)
				}
				if a, ok := p.Attributes["JOINTS_0"]; ok && node.Skin != nil {
					g.skin, g.joints, g.weights = *node.Skin, m.read(a), m.read(p.Attributes["WEIGHTS_0"])
					for i := 0; i < n*4; i += 4 {
						s := max(g.weights[i]+g.weights[i+1]+g.weights[i+2]+g.weights[i+3], 1e-8)
						for k := 0; k < 4; k++ {
							g.weights[i+k] /= s
						}
					}
				} else {
					g.joints, g.weights = make([]float32, n*4), make([]float32, n*4)
					for i := 0; i < n*4; i += 4 {
						g.weights[i] = 1
					}
				}
				gi = len(m.geoms)
				seen[key] = gi
				m.geoms = append(m.geoms, g)
			}
			q := prim{geom: gi, material: -1, id: partID{*node.Mesh, pi}}
			if p.Material != nil {
				q.material = *p.Material
			}
			if p.Indices != nil {
				a := m.j.Accessors[*p.Indices]
				q.indices = make([]uint32, a.Count)
				m.scan(*a.BufferView, a.ByteOffset, a.ComponentType, 1, a.Count, false, func(i int, v float64) { q.indices[i] = uint32(v) })
			} else {
				for i := range len(m.geoms[gi].pos) / 3 {
					q.indices = append(q.indices, uint32(i))
				}
			}
			m.prims = append(m.prims, q)
		}
	}
	for _, s := range m.j.Skins {
		b := make([]mat4, len(s.Joints))
		for i := range b {
			b[i] = ident
		}
		if s.InverseBindMatrices != nil {
			for k, v := range m.read(*s.InverseBindMatrices) {
				b[k/16][k%4][k%16/4] = float64(v)
			}
		}
		m.ibm = append(m.ibm, b)
	}
}

// メッシュのモーフごとの定義
func (m *model) targets(mesh int) []map[string]int {
	for _, p := range m.j.Meshes[mesh].Primitives {
		if len(p.Targets) > 0 {
			return p.Targets
		}
	}
	return nil
}

// 表情と直接調整を合わせたモーフの重み
func (m *model) morphWeights(mesh int) []float64 {
	sum := make([]float64, len(m.targets(mesh)))
	add := func(i int, v float64) {
		if i >= 0 && i < len(sum) {
			sum[i] += v
		}
	}
	for _, name := range m.exprNames { // 足す順番を固定して結果を毎回同じにする
		v, e := m.weights[name], m.expr[name]
		if e.binary {
			v = math.Floor(v + .5)
		}
		for _, b := range e.binds {
			if v != 0 && b.mesh == mesh {
				add(b.index, v*b.weight)
			}
		}
	}
	for id, v := range m.raw {
		if id[0] == mesh {
			add(id[1], v)
		}
	}
	return sum
}

// 表情を反映した頂点
func (m *model) morphed(g *geometry) (pos, nrm []float32) {
	pos, nrm = append([]float32(nil), g.pos...), append([]float32(nil), g.nrm...)
	targets := m.targets(g.mesh)
	for i, v := range m.morphWeights(g.mesh) {
		if w := float32(v); w > 1e-5 || w < -1e-5 {
			for key, dst := range map[string][]float32{"POSITION": pos, "NORMAL": nrm} {
				if a, ok := targets[i][key]; ok {
					for k, d := range m.read(a) {
						dst[k] += w * d
					}
				}
			}
		}
	}
	return
}

// ---- ポーズ。向きと位置の引数は Z-up (+Y が正面) ----

func (m *model) reset() {
	copy(m.t, m.restT)
	copy(m.q, m.restQ)
	copy(m.s, m.restS)
	m.dirty = true
}

func (m *model) bone(name string) (int, bool) {
	if i, ok := m.human[name]; ok {
		return i, true
	}
	i, ok := m.names[name]
	return i, ok
}

func (m *model) world() []mat4 {
	if m.dirty {
		for _, i := range m.order {
			m.w[i] = trs(m.t[i], m.q[i], m.s[i])
			if p := m.parent[i]; p >= 0 {
				m.w[i] = m.w[p].mul(m.w[i])
			}
		}
		m.dirty = false
	}
	return m.w
}

func (m *model) worldOf(name string) mat4 { i, _ := m.bone(name); return m.toZ.mul(m.world()[i]) }
func (m *model) posOf(name string) vec3   { return m.worldOf(name).point(vec3{}) }

// ワールド軸まわりに回す。親から順に呼ぶこと。無いボーンは無視する
func (m *model) rotate(name string, axis vec3, deg float64) {
	i, ok := m.bone(name)
	if !ok {
		return
	}
	pq := quat{0, 0, 0, 1}
	for p := m.parent[i]; p >= 0; p = m.parent[p] {
		pq = m.q[p].mul(pq)
	}
	r := axisAngle(m.toZ.dirT(axis), radians(deg))
	m.q[i] = pq.inv().mul(r.mul(pq)).mul(m.q[i]).unit()
	m.dirty = true
}

func (m *model) move(name string, v vec3) {
	i, _ := m.bone(name)
	v = m.toZ.dirT(v)
	if p := m.parent[i]; p >= 0 {
		v = m.world()[p].inv().dir(v)
	}
	m.t[i] = m.t[i].add(v)
	m.dirty = true
}

func (m *model) jointMatrices(g *geometry) []mat4 {
	w := m.world()
	if g.skin < 0 {
		return []mat4{w[g.node]}
	}
	out := make([]mat4, len(m.ibm[g.skin]))
	for k, n := range m.j.Skins[g.skin].Joints {
		out[k] = w[n].mul(m.ibm[g.skin][k])
	}
	return out
}

// 現在のポーズの頂点 (Z-up) を順に渡す。part を含む名前のマテリアルだけ
func (m *model) eachVertex(part string, f func(vec3)) {
	for gi := range m.geoms {
		g := &m.geoms[gi]
		used := make([]bool, len(g.pos)/3)
		any := false
		for _, p := range m.prims {
			if p.geom == gi && (part == "" || p.material >= 0 && strings.Contains(m.materials[p.material].name, part)) {
				any = true
				for _, i := range p.indices {
					used[i] = true
				}
			}
		}
		if !any {
			continue
		}
		pos, _ := m.morphed(g)
		jm := m.jointMatrices(g)
		for i, ok := range used {
			if !ok {
				continue
			}
			v, out := vec3{float64(pos[i*3]), float64(pos[i*3+1]), float64(pos[i*3+2])}, vec3{}
			for k := i * 4; k < i*4+4; k++ {
				if w := float64(g.weights[k]); w != 0 {
					out = out.add(jm[int(g.joints[k])].point(v).scale(w))
				}
			}
			f(m.toZ.dir(out))
		}
	}
}
