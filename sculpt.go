package main

// 頂点の直接編集。今のポーズで見えている位置で選んで動かし、ファイルの頂点に書き戻す

import (
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
)

type selection struct {
	Material json.RawMessage
	Bone     string
	Sphere   *struct {
		Center *triple
		Radius float64
		Hard   bool
	}
	Box *struct{ Min, Max *triple }
}

type meshParams struct {
	Select                    selection
	Move, Scale, Axis, Center *triple
	Deg, Inflate              *float64
	Smooth                    int
	Mirror                    bool
}

// 同じ場所にある頂点をまとめたもの。UV や材質の境目で面が裂けないよう、必ず一緒に動かす
type welded struct {
	at     []vec3
	normal []vec3
	pull   [2][]float64 // 選ばれている強さ (0..1)。後ろは左右を入れ替えた選択
	id     [][]int      // 部品の頂点 -> まとめた番号。使われていない頂点は -1
	mat    [][]mat4     // 部品の頂点 -> 今の場所への行列 (編集前の座標から)
}

func flipX(v vec3) vec3 { v[0] = -v[0]; return v }

func (s *session) weld(sel *selection, mirror bool) (*welded, error) {
	m := s.m
	if sel.Material == nil && sel.Bone == "" && sel.Sphere == nil && sel.Box == nil {
		return nil, errors.New(T("select に material・bone・sphere・box のどれかを指定してください"))
	}
	if b := sel.Box; b != nil && (b.Min == nil || b.Max == nil) {
		return nil, errors.New(T("box には min と max が必要です"))
	}
	if b := sel.Sphere; b != nil && (b.Center == nil || b.Radius <= 0) {
		return nil, errors.New(T("sphere には center と 0 より大きい radius が必要です"))
	}
	var mats []int
	if sel.Material != nil {
		var err error
		if mats, err = s.materialsFor(sel.Material); err != nil {
			return nil, err
		}
	}
	bones := [2]string{sel.Bone, sel.Bone}
	if sel.Bone != "" {
		if _, err := s.boneNamed(sel.Bone); err != nil {
			return nil, err
		}
		if side, part := sideOf(sel.Bone); side == "left" {
			bones[1] = "right" + part
		} else if side == "right" {
			bones[1] = "left" + part
		}
	}
	owner, human := make([]string, len(m.parent)), map[int]string{}
	for b, i := range m.human {
		human[i] = b
	}
	for _, i := range m.order {
		if owner[i] = human[i]; owner[i] == "" && m.parent[i] >= 0 {
			owner[i] = owner[m.parent[i]]
		}
	}
	// 頭には目と顎も付いてくる。目は別のボーンなので、含めないと瞳だけが元の場所に残る
	belongs := func(o, b string) bool {
		return b == "" || o == b || b == "head" && (o == "leftEye" || o == "rightEye" || o == "jaw")
	}
	strength := func(p vec3) float64 {
		if b := sel.Box; b != nil {
			for i := range p {
				if p[i] < b.Min[i] || p[i] > b.Max[i] {
					return 0
				}
			}
		}
		if b := sel.Sphere; b != nil {
			d := p.sub(vec3(*b.Center)).len() / b.Radius
			if d >= 1 {
				return 0
			} else if !b.Hard {
				return smooth(1 - d)
			}
		}
		return 1
	}

	w := &welded{}
	known := map[[3]int64]int{}
	for gi := range m.geoms {
		g := &m.geoms[gi]
		n := len(g.pos) / 3
		id, mat, chosen := make([]int, n), make([]mat4, n), make([]bool, n)
		for i := range id {
			id[i] = -1
		}
		for _, p := range m.prims {
			if p.geom == gi && !m.hidden[p.id] {
				for _, i := range p.indices {
					id[i] = 0
					chosen[i] = chosen[i] || sel.Material == nil || slices.Contains(mats, p.material)
				}
			}
		}
		pos, nrm := m.morphed(g)
		jm := m.jointMatrices(g)
		for i := range id {
			if id[i] < 0 {
				continue
			}
			var a mat4
			var held [2]float64
			for k := i * 4; k < i*4+4; k++ {
				x := float64(g.weights[k])
				if x == 0 {
					continue
				}
				j := int(g.joints[k])
				for r := range a {
					for c := range a {
						a[r][c] += x * jm[j][r][c]
					}
				}
				for f, b := range bones {
					if belongs(owner[m.jointNode(g, j)], b) {
						held[f] += x
					}
				}
			}
			a = m.toZ.mul(a)
			p := a.point(vec3{float64(pos[i*3]), float64(pos[i*3+1]), float64(pos[i*3+2])})
			v := a.cofactor().dir(vec3{float64(nrm[i*3]), float64(nrm[i*3+1]), float64(nrm[i*3+2])})
			if g.warp != nil {
				a = a.mul(g.warp[i])
			}
			mat[i] = a
			key := [3]int64{}
			for k := range p {
				key[k] = int64(math.Round(p[k] * 1e6))
			}
			at, ok := known[key]
			if !ok {
				at = len(w.at)
				known[key] = at
				w.at, w.normal = append(w.at, p), append(w.normal, vec3{})
				w.pull[0], w.pull[1] = append(w.pull[0], 0), append(w.pull[1], 0)
			}
			id[i] = at
			if v.len() > 1e-12 {
				w.normal[at] = w.normal[at].add(v.unit())
			}
			if chosen[i] {
				w.pull[0][at] = math.Max(w.pull[0][at], math.Min(1, held[0])*strength(p))
				if mirror {
					w.pull[1][at] = math.Max(w.pull[1][at], math.Min(1, held[1])*strength(flipX(p)))
				}
			}
		}
		w.id, w.mat = append(w.id, id), append(w.mat, mat)
	}
	if !slices.ContainsFunc(w.pull[0], func(x float64) bool { return x > 0 }) {
		return nil, errors.New(T("選んだ範囲に頂点がありません (list や render で位置を確かめてください)"))
	}
	return w, nil
}

func (w *welded) center() (c vec3) {
	sum := 0.
	for i, k := range w.pull[0] {
		c, sum = c.add(w.at[i].scale(k)), sum+k
	}
	return c.scale(1 / sum)
}

func (w *welded) summary(s *session) obj {
	lo, hi, n := vec3{math.Inf(1), math.Inf(1), math.Inf(1)}, vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}, 0
	for i, p := range w.at {
		if w.pull[0][i] > 0 {
			n++
			for k := range p {
				lo[k], hi[k] = math.Min(lo[k], p[k]), math.Max(hi[k], p[k])
			}
		}
	}
	names := []string{}
	for _, p := range s.m.prims {
		if p.material < 0 || s.m.hidden[p.id] {
			continue
		}
		name := s.m.materials[p.material].name
		if !slices.Contains(names, name) && slices.ContainsFunc(p.indices, func(i uint32) bool { return w.pull[0][w.id[p.geom][i]] > 0 }) {
			names = append(names, name)
		}
	}
	return obj{"points": n, "min": shorts(lo), "max": shorts(hi), "center": shorts(w.center()), "materials": names}
}

// 面の向きから求めた、まとめた頂点ごとの法線
func (w *welded) faceNormals(m *model, at []vec3) []vec3 {
	out := make([]vec3, len(at))
	w.eachFace(m, func(f [3]int) {
		n := cross(at[f[1]].sub(at[f[0]]), at[f[2]].sub(at[f[0]]))
		for _, i := range f {
			out[i] = out[i].add(n)
		}
	})
	return out
}

func (w *welded) eachFace(m *model, f func([3]int)) {
	for _, p := range m.prims {
		if m.hidden[p.id] {
			continue
		}
		id := w.id[p.geom]
		for i := 0; i+2 < len(p.indices); i += 3 {
			f([3]int{id[p.indices[i]], id[p.indices[i+1]], id[p.indices[i+2]]})
		}
	}
}

func (s *session) meshEdit(p *meshParams) (any, error) {
	turn := quat{0, 0, 0, 1}
	switch {
	case (p.Axis == nil) != (p.Deg == nil):
		return nil, errors.New(T("回転には axis と deg の両方が必要です"))
	case p.Axis != nil && vec3(*p.Axis).len() < 1e-9:
		return nil, errors.New(T("axis は 0 以外の向きにしてください"))
	case p.Axis != nil:
		turn = axisAngle(vec3(*p.Axis), radians(*p.Deg))
	case p.Move == nil && p.Scale == nil && p.Inflate == nil && p.Smooth == 0:
		return nil, errors.New(T("move・scale・axis と deg・inflate・smooth のどれかを指定してください"))
	}
	if p.Smooth < 0 || p.Smooth > 50 {
		return nil, errors.New(T("smooth は 1〜50 にしてください"))
	}
	if err := errors.Join(inRange("inflate", or(p.Inflate, 0), -maxNumber, maxNumber), inRange("deg", or(p.Deg, 0), -maxNumber, maxNumber)); err != nil {
		return nil, err
	}
	size := p.Scale.or(vec3{1, 1, 1})
	for _, x := range size {
		if x <= 0 {
			return nil, errors.New(T("scale は 0 より大きくしてください"))
		}
	}
	m := s.m
	w, err := s.weld(&p.Select, p.Mirror)
	if err != nil {
		return nil, err
	}
	center, move := p.Center.or(w.center()), p.Move.or(vec3{})
	shift := func(v, normal vec3) vec3 { // 強さ 1 のときの動き
		d := v.sub(center)
		for i := range d {
			d[i] *= size[i]
		}
		d = center.add(turn.dir(d)).add(move).sub(v)
		if normal.len() > 1e-9 {
			d = d.add(normal.unit().scale(or(p.Inflate, 0)))
		}
		return d
	}
	to, power := slices.Clone(w.at), make([]float64, len(w.at))
	for i, v := range w.at {
		a, b := w.pull[0][i], w.pull[1][i]
		if a+b == 0 {
			continue
		}
		// 左右の両方に入る真ん中あたりは、二重に動かさず平均にする
		power[i] = math.Max(a, b)
		d := shift(v, w.normal[i]).scale(a).add(flipX(shift(flipX(v), flipX(w.normal[i]))).scale(b))
		to[i] = v.add(d.scale(power[i] / (a + b)))
	}
	if p.Smooth > 0 {
		near := make([]map[int]bool, len(to))
		w.eachFace(m, func(f [3]int) {
			for k, i := range f {
				if power[i] > 0 {
					if near[i] == nil {
						near[i] = map[int]bool{}
					}
					near[i][f[(k+1)%3]], near[i][f[(k+2)%3]] = true, true
				}
			}
		})
		around := make([][]int, len(to)) // 足す順番を固定して、結果を毎回同じにする
		for i, x := range near {
			for k := range x {
				if k != i {
					around[i] = append(around[i], k)
				}
			}
			slices.Sort(around[i])
		}
		for range p.Smooth {
			next := slices.Clone(to)
			for i, list := range around {
				if len(list) > 0 {
					var sum vec3
					for _, k := range list {
						sum = sum.add(to[k])
					}
					next[i] = to[i].add(sum.scale(1 / float64(len(list))).sub(to[i]).scale(.5 * power[i]))
				}
			}
			to = next
		}
	}

	was, now := w.faceNormals(m, w.at), w.faceNormals(m, to)
	doc, err := parseDoc(m.js)
	if err != nil {
		return nil, err
	}
	out := &writer{doc, slices.Clone(m.views)}
	done, moved, far := map[int]bool{}, map[int]bool{}, 0.
	for gi := range m.geoms {
		g := &m.geoms[gi]
		x := m.j.Meshes[g.mesh].Primitives[0]
		for _, q := range m.prims {
			if q.geom == gi {
				x = m.j.Meshes[q.id[0]].Primitives[q.id[1]]
				break
			}
		}
		pos, nrm := slices.Clone(g.basePos), slices.Clone(g.baseNrm)
		newPos, newNrm := false, false
		for i, k := range w.id[gi] {
			if k < 0 {
				continue
			}
			a := w.mat[gi][i]
			if math.Abs(a.det()) < 1e-15 {
				continue
			}
			if d := to[k].sub(w.at[k]); d != (vec3{}) {
				far, newPos, moved[k] = math.Max(far, d.len()), true, true
				d = a.inv().dir(d)
				for c := range d {
					pos[i*3+c] += float32(d[c])
				}
			}
			if n0, n1 := was[k], now[k]; n0 != n1 && n0.len() > 1e-14 && n1.len() > 1e-14 {
				// 元の法線の癖 (顔の陰など) を残し、面が傾いた分だけ回す
				c := a.cofactor()
				n := fromTo(n0.unit(), n1.unit()).dir(c.dir(vec3{float64(nrm[i*3]), float64(nrm[i*3+1]), float64(nrm[i*3+2])}))
				if n = a.dirT(n).scale(math.Copysign(1, a.det())); n.len() > 1e-14 {
					newNrm = true
					for c, v := range n.unit() {
						nrm[i*3+c] = float32(v)
					}
				}
			}
		}
		if at := x.Attributes["POSITION"]; newPos && !done[at] {
			done[at] = true
			out.put(at, 3, pos)
		}
		if at, ok := x.Attributes["NORMAL"]; ok && newNrm && !done[at] {
			done[at] = true
			out.put(at, 3, nrm)
		}
	}
	if len(moved) == 0 {
		return nil, errors.New(T("動いた頂点がありません"))
	}
	result := w.summary(s)
	if err := s.rebuild(out.doc, out.views); err != nil {
		return nil, err
	}
	names := result["materials"].([]string)
	return obj{"moved": len(moved), "farthest": short(far), "materials": strings.Join(names, ", ")}, nil
}
