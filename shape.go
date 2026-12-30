package main

// 体型の変更。T ポーズの頂点と骨の位置を作り直す (骨に倍率は残さない)

import (
	"math"
	"runtime"
	"strings"
	"sync"
)

type bodyParam struct {
	group, name   string
	lo, hi, plain float64 // plain は変更なしの値
}

// 台本で使う名前。日本語でも英語でもよい
func (p bodyParam) called(s string) bool { return s == p.name || strings.EqualFold(s, english[p.name]) }

// 数値で入力できる下限 (上限はどれも 10)
func (p bodyParam) least() float64 {
	if p.plain == 0 {
		return p.lo // これ以上へこませると体の裏側へ抜ける
	}
	return .1
}

const (
	groupBalance = "頭身・バランス"
	groupFigure  = "体つき"
)

// 倍率は 1、ふくらみは 0 が元のまま
var bodyParams = []bodyParam{
	{groupBalance, "全体", .3, 2, 1}, {groupBalance, "頭", .5, 3, 1}, {groupBalance, "首の長さ", .2, 2, 1}, {groupBalance, "胴の長さ", .3, 1.6, 1},
	{groupBalance, "肩幅", .5, 1.8, 1}, {groupBalance, "腕の長さ", .3, 1.6, 1}, {groupBalance, "手", .5, 2.5, 1},
	{groupBalance, "脚の長さ", .2, 1.8, 1}, {groupBalance, "足", .5, 2.5, 1},
	{groupFigure, "胸", -1, 1, 0}, {groupFigure, "お腹", -1, 1, 0}, {groupFigure, "ウエスト", .7, 1.5, 1}, {groupFigure, "腰幅", .7, 1.5, 1},
	{groupFigure, "お尻", -1, 1, 0}, {groupFigure, "胴の太さ", .6, 1.6, 1}, {groupFigure, "首の太さ", .5, 2, 1},
	{groupFigure, "腕の太さ", .5, 2, 1}, {groupFigure, "太もも", .5, 2, 1}, {groupFigure, "ふくらはぎ", .5, 2, 1},
}

func (m *model) bodyValue(name string) float64 {
	if v, ok := m.body[name]; ok {
		return v
	}
	for _, p := range bodyParams {
		if p.name == name {
			return p.plain
		}
	}
	panic("体型の項目がありません: " + name)
}

func (m *model) isShaped() bool { return m.size != nil }

// 部位を変え、足元の高さを保つ。ポーズは維持する
func (m *model) setBody(name string, v float64) { m.setBodies(map[string]float64{name: v}) }

func (m *model) setBodies(v map[string]float64) {
	for k, x := range v {
		m.body[k] = x
	}
	keep := m.getPose()
	m.reshape()
	m.applyPose(keep)
}

// 編集前の骨格。座標は Z-up
type rig struct {
	at    []vec3          // 骨の位置
	world []mat4          // ローカル -> Z-up
	owner []string        // その骨が従う人型ボーン。腰の外なら ""
	next  map[string]vec3 // 先のボーンへの向き
	top   float64         // 頭のてっぺん
	chin  float64
	sole  float64
	unit  float64 // 腰から首まで。ふくらみの寸法の基準
	bust  [2]vec3
}

var nextOf = map[string][]string{"Shoulder": {"UpperArm"}, "UpperArm": {"LowerArm"}, "LowerArm": {"Hand"}, "UpperLeg": {"LowerLeg"}, "LowerLeg": {"Foot"}}

func (m *model) buildRig() *rig {
	n := len(m.parent)
	r := &rig{at: make([]vec3, n), world: make([]mat4, n), owner: make([]string, n), next: map[string]vec3{}}
	bone := map[int]string{}
	for k, i := range m.human {
		bone[i] = k
	}
	for _, i := range m.order {
		r.world[i] = trs(m.baseT[i], m.restQ[i], m.baseS[i])
		if p := m.parent[i]; p >= 0 {
			r.world[i] = r.world[p].mul(r.world[i])
			r.owner[i] = r.owner[p]
		} else {
			r.world[i] = m.toZ.mul(r.world[i])
		}
		r.at[i] = r.world[i].point(vec3{})
		if b := bone[i]; b == "hips" || r.owner[i] != "" && b != "" {
			r.owner[i] = b
		}
	}
	for _, s := range []string{"left", "right"} {
		for b, c := range nextOf {
			i, ok := m.human[s+b]
			j, ok2 := m.human[s+c[0]]
			if ok && ok2 {
				if d := r.at[j].sub(r.at[i]); d.len() > 1e-6 {
					r.next[s+b] = d.unit()
				}
			}
		}
	}
	hips, head := r.at[m.human["hips"]], r.at[m.human["head"]]
	r.unit = (head[2] - hips[2]) * .85
	if i, ok := m.human["neck"]; ok {
		r.unit = r.at[i][2] - hips[2]
	}
	r.unit = math.Max(r.unit, 1e-3)
	r.top, r.chin, r.sole = math.Inf(-1), math.Inf(1), m.floor
	front := [2]float64{math.Inf(-1), math.Inf(-1)}
	for gi := range m.geoms {
		g := &m.geoms[gi]
		face := len(m.targets(g.mesh)) > 0
		m.eachRest(r, g, func(i int, v vec3, _ mat4) {
			w := 0.
			for k := i * 4; k < i*4+4; k++ {
				if r.owner[m.jointNode(g, int(g.joints[k]))] == "head" {
					w += float64(g.weights[k])
				}
			}
			if w > .9 {
				r.top = math.Max(r.top, v[2])
				if face {
					r.chin = math.Min(r.chin, v[2])
				}
			}
			// 胸の高さで一番前にある面
			if s := b2i(v[0] > hips[0]); w < .1 && math.Abs(v[2]-hips[2]-.67*r.unit) < .12*r.unit && math.Abs(v[0]-hips[0]) < .3*r.unit {
				front[s] = math.Max(front[s], v[1])
			}
		})
	}
	if math.IsInf(r.top, 0) {
		r.top = head[2] + r.unit*.6
	}
	if math.IsInf(r.chin, 0) || r.chin >= r.top || r.chin < head[2]-.3*r.unit {
		r.chin = head[2]
	}
	for s, sign := range []float64{-1, 1} {
		y := front[s]
		if math.IsInf(y, 0) {
			y = hips[1] + .3*r.unit
		}
		r.bust[s] = vec3{hips[0] + sign*.17*r.unit, y, hips[2] + .67*r.unit}
	}
	for i, x := range m.j.Nodes { // 胸の揺れ骨があれば、その位置を使う
		name := strings.ToLower(x.Name)
		if (strings.Contains(name, "bust") || strings.Contains(name, "breast")) && r.owner[i] != "" && !strings.Contains(name, "end") {
			d := r.at[i].sub(hips)
			if math.Abs(d[0]) > .04*r.unit && math.Abs(d[0]) < .4*r.unit && d[2] > .4*r.unit && d[2] < r.unit {
				s := b2i(d[0] > 0)
				r.bust[s][0], r.bust[s][2] = r.at[i][0], r.at[i][2]
			}
		}
	}
	return r
}

func (m *model) jointNode(g *geometry, joint int) int {
	if g.skin < 0 {
		return g.node
	}
	return m.j.Skins[g.skin].Joints[joint]
}

// 編集前の頂点を T ポーズ (Z-up) に置いたもの。行列も渡す
func (m *model) eachRest(r *rig, g *geometry, f func(i int, v vec3, a mat4)) {
	var jm []mat4
	if g.skin < 0 {
		jm = []mat4{r.world[g.node]}
	} else {
		for k, n := range m.j.Skins[g.skin].Joints {
			jm = append(jm, r.world[n].mul(m.baseIBM[g.skin][k]))
		}
	}
	n := len(g.basePos) / 3
	var wg sync.WaitGroup
	step := n
	if m.rig != nil { // 1 回目の測定は順に、以後の変形は並列に
		step = n/runtime.NumCPU() + 1
	}
	for from := 0; from < n; from += step {
		wg.Add(1)
		run := func() {
			defer wg.Done()
			for i := from; i < min(from+step, n); i++ {
				var a mat4
				for k := i * 4; k < i*4+4; k++ {
					if x := float64(g.weights[k]); x != 0 {
						j := &jm[int(g.joints[k])]
						for r := 0; r < 3; r++ {
							for c := 0; c < 4; c++ {
								a[r][c] += x * j[r][c]
							}
						}
					}
				}
				f(i, a.point(vec3{float64(g.basePos[i*3]), float64(g.basePos[i*3+1]), float64(g.basePos[i*3+2])}), a)
			}
		}
		if step == n {
			run()
		} else {
			go run()
		}
	}
	wg.Wait()
}

// 軸に沿って along 倍、それと直角に across 倍
func stretch(axis vec3, along, across float64) (s mat4) {
	for i := 0; i < 3; i++ {
		for k := 0; k < 3; k++ {
			s[i][k] = axis[i] * axis[k] * (along - across)
		}
		s[i][i] += across
	}
	s[3][3] = 1
	return
}

// 骨ごとの伸縮と、変更後の骨の位置
func (m *model) joints(value func(string) float64) (at []vec3, size []mat4) {
	r := m.rig
	all := value("全体")
	at, size = make([]vec3, len(m.parent)), make([]mat4, len(m.parent))
	bone := map[int]string{}
	for k, i := range m.human {
		bone[i] = k
	}
	for _, i := range m.order {
		p := m.parent[i]
		at[i], size[i] = r.at[i], ident
		if r.owner[i] == "" {
			continue
		}
		if b := bone[i]; b == "hips" {
			at[i] = vec3{r.at[i][0] * all, r.at[i][1] * all, r.sole + (r.at[i][2]-r.sole)*all}
		} else {
			at[i], size[i] = at[p].add(size[p].dir(r.at[i].sub(r.at[p]))), size[p]
		}
		wide, long := value("胴の太さ"), value("胴の長さ")
		b := bone[i]
		part := strings.TrimPrefix(strings.TrimPrefix(b, "left"), "right")
		s := size[i]
		switch part {
		case "hips":
			s = mat4{{wide * value("腰幅")}, {0, wide}, {0, 0, long}, {0, 0, 0, 1}}
		case "spine", "chest", "upperChest":
			s = mat4{{wide}, {0, wide}, {0, 0, long}, {0, 0, 0, 1}}
		case "neck":
			s = stretch(Z, value("首の長さ"), value("首の太さ"))
		case "head":
			s = stretch(Z, value("頭"), value("頭"))
		case "Hand":
			s = stretch(Z, value("手"), value("手"))
		case "Foot":
			s = stretch(Z, value("足"), value("足"))
		case "Shoulder", "UpperArm", "LowerArm", "UpperLeg", "LowerLeg":
			along, across := value("腕の長さ"), value("腕の太さ")
			switch part {
			case "Shoulder":
				along, across = value("肩幅"), 1
			case "UpperLeg":
				along, across = value("脚の長さ"), value("太もも")
			case "LowerLeg":
				along, across = value("脚の長さ"), value("ふくらはぎ")
			}
			if d, ok := r.next[b]; ok {
				s = stretch(d, along, across)
			}
		default:
			continue // 揺れ骨や指などは親に従う
		}
		for a := 0; a < 3; a++ {
			for c := 0; c < 3; c++ {
				s[a][c] *= all
			}
		}
		size[i] = s
	}
	return
}

func smooth(x float64) float64 { x = clamp(x, 0, 1); return x * x * (3 - 2*x) }

// 胴のふくらみ。chest, belly, seat は、その部分の骨に付いている割合
func (m *model) bulge(v vec3, chest, belly, seat float64) vec3 {
	r := m.rig
	hips, u := r.at[m.human["hips"]], r.unit
	out := v
	// a を中心に、c の周りをふくらませる。front は 1 = 前だけ、-1 = 後ろだけ。
	// 一度に大きく動かすと面が裏返るので、1 を超える分は範囲を広げながら少しずつ重ねる
	swell := func(a, c, radius vec3, amount, unit, front float64) {
		p := v
		for step := 0.; math.Abs(amount) > step; step++ {
			k := math.Copysign(math.Min(1, math.Abs(amount)-step), amount) * unit
			wide := 1 + .3*step
			d := p.sub(a.add(c.sub(a).scale(wide)))
			q := 0.
			for i := range d {
				q += d[i] * d[i] / radius[i] / radius[i] / wide / wide
			}
			if q < 1 {
				f := (1 - q) * (1 - q) * smooth((p[1]-a[1])*front/(.12*u))
				p = p.add(p.sub(a).scale(k * f))
			}
		}
		out = out.add(p.sub(v))
	}
	if k := m.bodyValue("胸"); k != 0 && chest > 0 {
		for _, c := range r.bust {
			a := vec3{c[0], c[1] - .3*u, c[2]}
			swell(a, vec3{c[0], c[1] - .05*u, c[2]}, vec3{.3 * u, .34 * u, .32 * u}, k, .5*smooth(chest*2), 1)
		}
	}
	if k := m.bodyValue("お腹"); k != 0 && belly > 0 {
		a := vec3{hips[0], hips[1] - .05*u, hips[2] + .2*u}
		swell(a, a.add(vec3{0, .2 * u, 0}), vec3{.65 * u, .65 * u, .5 * u}, k, .7*smooth(belly*2), 1)
	}
	if k := m.bodyValue("お尻"); k != 0 && seat > 0 {
		for _, x := range []float64{-1, 1} {
			a := vec3{hips[0] + x*.16*u, hips[1], hips[2] - .14*u}
			swell(a, a.sub(vec3{0, .2 * u, 0}), vec3{.36 * u, .42 * u, .4 * u}, k, .55*smooth(seat*2), -1)
		}
	}
	if k := m.bodyValue("ウエスト") - 1; k != 0 && belly > 0 {
		z := (v[2] - hips[2] - .3*u) / (.22 * u)
		f := k * math.Exp(-z*z) * smooth(belly*2)
		out[0] += (v[0] - hips[0]) * f
		out[1] += (v[1] - hips[1]) * f
	}
	return out
}

// 余因子行列。伸縮のある変形で法線の向きを正しく保つ
func (m mat4) cofactor() (c mat4) {
	for i := 0; i < 3; i++ {
		a, b := m[(i+1)%3], m[(i+2)%3]
		c[i] = [4]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
	}
	return
}

// m.body に合わせて、頂点・骨の位置・逆バインド行列を編集前のデータから作り直す
func (m *model) reshape() {
	m.version++
	plain := true
	for _, p := range bodyParams {
		plain = plain && math.Abs(m.bodyValue(p.name)-p.plain) < 1e-9
	}
	copy(m.restT, m.baseT)
	copy(m.restS, m.baseS)
	m.ibm = m.baseIBM
	for i := range m.geoms {
		g := &m.geoms[i]
		g.pos, g.nrm, g.warp = g.basePos, g.baseNrm, nil
	}
	m.size = nil
	m.reset()
	if plain {
		return
	}
	if m.rig == nil {
		m.rig = m.buildRig()
	}
	r, n := m.rig, len(m.parent)
	at, size := m.joints(m.bodyValue)
	bulging := m.bodyValue("胸") != 0 || m.bodyValue("お腹") != 0 || m.bodyValue("お尻") != 0 || m.bodyValue("ウエスト") != 1
	low := math.Inf(1)
	placed := make([][]vec3, len(m.geoms))
	for gi := range m.geoms {
		g := &m.geoms[gi]
		out := make([]vec3, len(g.basePos)/3)
		g.warp = make([]mat4, len(out))
		m.eachRest(r, g, func(i int, v vec3, a mat4) {
			var chest, belly, seat float64
			var s mat4
			var node [4]int
			for k := 0; k < 4; k++ {
				w := float64(g.weights[i*4+k])
				if w == 0 {
					continue
				}
				j := m.jointNode(g, int(g.joints[i*4+k]))
				node[k] = j
				for x := 0; x < 3; x++ {
					for y := 0; y < 3; y++ {
						s[x][y] += w * size[j][x][y]
					}
				}
				switch r.owner[j] {
				case "spine", "chest":
					chest, belly = chest+w, belly+w
				case "upperChest":
					chest += w
				case "hips":
					belly, seat = belly+w, seat+w
				case "leftUpperLeg", "rightUpperLeg":
					seat += w
				}
			}
			if bulging && chest+belly+seat > 0 {
				const e = 1e-4
				b := m.bulge(v, chest, belly, seat)
				if b != v {
					var bend mat4
					for c := 0; c < 3; c++ {
						q := v
						q[c] += e
						d := m.bulge(q, chest, belly, seat).sub(b)
						for x := range d {
							bend[x][c] = d[x] / e
						}
					}
					s = s.mul(bend)
					v = b
				}
			}
			for k, j := range node {
				if w := float64(g.weights[i*4+k]); w != 0 {
					out[i] = out[i].add(at[j].add(size[j].dir(v.sub(r.at[j]))).scale(w))
				}
			}
			g.warp[i] = s.mul(a)
		})
		placed[gi] = out
	}
	for gi := range m.geoms { // 実際に面になっている頂点だけで足元を測る
		for _, p := range m.prims {
			if p.geom == gi {
				for _, i := range p.indices {
					low = math.Min(low, placed[gi][i][2])
				}
			}
		}
	}
	drop := vec3{0, 0, m.floor - low}
	turn := make([]mat4, n) // 変更後の骨の行列 (倍率なし、モデル座標)
	back := m.toZ.inv()
	m.size = make([]float64, n)
	for _, i := range m.order {
		if r.owner[i] != "" {
			at[i] = at[i].add(drop)
		}
		turn[i] = trs(vec3{}, m.restQ[i], vec3{1, 1, 1})
		p := m.parent[i]
		q := back.dir(at[i])
		t := q
		if p >= 0 {
			turn[i] = turn[p].mul(turn[i])
			turn[i][0][3], turn[i][1][3], turn[i][2][3] = 0, 0, 0
			t = turn[p].dirT(q.sub(back.dir(at[p])))
		}
		m.restT[i], m.restS[i] = t, vec3{1, 1, 1}
		m.size[i] = math.Cbrt(math.Abs(size[i].mul(r.world[i]).det()))
	}
	for i := range turn {
		q := back.dir(at[i])
		turn[i][0][3], turn[i][1][3], turn[i][2][3] = q[0], q[1], q[2]
		turn[i] = turn[i].inv()
	}
	m.ibm = make([][]mat4, len(m.baseIBM))
	for si, s := range m.j.Skins {
		m.ibm[si] = make([]mat4, len(s.Joints))
		for k, j := range s.Joints {
			m.ibm[si][k] = turn[j]
		}
	}
	for gi := range m.geoms {
		g := &m.geoms[gi]
		g.pos, g.nrm = make([]float32, len(g.basePos)), make([]float32, len(g.baseNrm))
		local := back
		if g.skin < 0 {
			local = turn[g.node].mul(back)
		}
		turned := local
		turned[0][3], turned[1][3], turned[2][3] = 0, 0, 0
		for i, v := range placed[gi] {
			if g.skin >= 0 || r.owner[g.node] != "" {
				v = v.add(drop)
			}
			g.warp[i] = turned.mul(g.warp[i])
			v = local.point(v)
			nv := g.warp[i].cofactor().dir(vec3{float64(g.baseNrm[i*3]), float64(g.baseNrm[i*3+1]), float64(g.baseNrm[i*3+2])})
			if l := nv.len(); l > 1e-12 {
				nv = nv.scale(1 / l)
			}
			for k := range v {
				g.pos[i*3+k], g.nrm[i*3+k] = float32(v[k]), float32(nv[k])
			}
		}
	}
	m.reset()
}

// モーフの差分を今の体型に合わせる
func (g *geometry) warpDelta(d []float32, normal bool) []float32 {
	if g.warp == nil {
		return d
	}
	out := make([]float32, len(d))
	for i := range g.warp {
		v := vec3{float64(d[i*3]), float64(d[i*3+1]), float64(d[i*3+2])}
		if v == (vec3{}) {
			continue
		}
		if normal { // 倍率を除いて向きだけ反映する
			c := g.warp[i].cofactor()
			v = c.dir(v).scale(1 / math.Max(math.Cbrt(math.Abs(c.det())), 1e-9))
		} else {
			v = g.warp[i].dir(v)
		}
		for k := range v {
			out[i*3+k] = float32(v[k])
		}
	}
	return out
}

// ---- 頭身 ----

// 今の (頭身, 身長 m)
func (m *model) proportion() (heads, height float64) { return m.proportionOf(m.bodyValue) }

func (m *model) proportionOf(value func(string) float64) (heads, height float64) {
	if m.rig == nil {
		m.rig = m.buildRig()
	}
	r := m.rig
	at, size := m.joints(value)
	h := m.human["head"]
	place := func(i int, z float64) float64 { return at[i][2] + size[i][2][2]*(z-r.at[i][2]) }
	top, chin := place(h, r.top), place(h, r.chin)
	sole := r.sole
	if i, ok := m.human["leftFoot"]; ok {
		sole = place(i, r.sole)
	}
	return (top - sole) / (top - chin), top - sole
}

// t=0 が元のまま、1 で約 2.5 頭身のちびキャラ、負なら大人びた体型
func balance(t float64) map[string]float64 {
	v := map[string]float64{"頭": 1 + t, "首の長さ": 1 - .6*t, "胴の長さ": 1 - .42*t, "肩幅": 1 - .1*t, "腕の長さ": 1 - .42*t, "手": 1 + .25*t,
		"脚の長さ": 1 - .52*t, "足": 1 + .2*t, "腕の太さ": 1 + .15*t, "太もも": 1 + .1*t, "ふくらはぎ": 1 + .15*t}
	if t < 0 {
		v["頭"] = 1 + t*.35
	}
	for _, p := range bodyParams {
		if x, ok := v[p.name]; ok {
			v[p.name] = clamp(math.Round(x*1000)/1000, p.lo, p.hi)
		}
	}
	return v
}

// 頭身が heads になる全身のバランスを求める。胸などの体つきと全体の大きさは変えない
func (m *model) balanceFor(heads float64) map[string]float64 {
	lo, hi := -.8, 1.6
	for range 30 {
		t := (lo + hi) / 2
		v := balance(t)
		h, _ := m.proportionOf(func(name string) float64 {
			if x, ok := v[name]; ok {
				return x
			}
			return m.bodyValue(name)
		})
		if h > heads {
			lo = t
		} else {
			hi = t
		}
	}
	return balance((lo + hi) / 2)
}
