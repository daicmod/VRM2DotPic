package main

// 揺れもの (VRM 0.x secondaryAnimation / 1.0 VRMC_springBone) の簡易シミュレーション

import (
	"encoding/json"
	"math"
	"slices"
	"sort"
)

type collider struct {
	node         int
	offset, tail vec3
	capsule      bool
	radius       float64
}
type joint struct {
	node                int
	axis                vec3 // 静止時に先端がある向き (ローカル)
	length              float64
	stiff, drag, radius float64
	gravity             vec3
	colliders           []collider
	cur, prev           vec3
}
type springs struct {
	m      *model
	joints []*joint
}

type xyz struct{ X, Y, Z float64 }

func newSprings(m *model) *springs {
	s := &springs{m: m}
	var ext struct {
		Extensions struct {
			VRM struct {
				SecondaryAnimation struct {
					BoneGroups []struct {
						Bones, ColliderGroups                          []int
						Stiffiness, GravityPower, DragForce, HitRadius float64
						GravityDir                                     xyz
					}
					ColliderGroups []struct {
						Node      int
						Colliders []struct {
							Offset xyz
							Radius float64
						}
					}
				}
			}
			Spring struct {
				Colliders []struct {
					Node  int
					Shape struct {
						Sphere, Capsule *struct {
							Offset, Tail vec3
							Radius       float64
						}
					}
				}
				ColliderGroups []struct{ Colliders []int }
				Springs        []struct {
					ColliderGroups []int
					Joints         []struct {
						Node                    int
						HitRadius, GravityPower float64
						Stiffness, DragForce    *float64
						GravityDir              *vec3
					}
				}
			} `json:"VRMC_springBone"`
		}
	}
	if json.Unmarshal(m.js, &ext) != nil {
		return s
	}
	if m.v1 {
		x := ext.Extensions.Spring
		for _, sp := range x.Springs {
			var cs []collider
			for _, g := range sp.ColliderGroups {
				for _, i := range x.ColliderGroups[g].Colliders {
					c := x.Colliders[i]
					if h := c.Shape.Sphere; h != nil {
						cs = append(cs, collider{node: c.Node, offset: h.Offset, radius: h.Radius})
					} else if h := c.Shape.Capsule; h != nil {
						cs = append(cs, collider{c.Node, h.Offset, h.Tail, true, h.Radius})
					}
				}
			}
			for i := 0; i+1 < len(sp.Joints); i++ { // 末端は先端の位置を表すだけ
				a := sp.Joints[i]
				s.add(a.Node, sp.Joints[i+1].Node, or(a.Stiffness, 1), or(a.GravityDir, vec3{0, -1, 0}).scale(a.GravityPower), or(a.DragForce, .5), a.HitRadius, cs)
			}
		}
	} else {
		x := ext.Extensions.VRM.SecondaryAnimation
		used := map[int]bool{}
		for _, g := range x.BoneGroups {
			var cs []collider
			for _, i := range g.ColliderGroups {
				for _, c := range x.ColliderGroups[i].Colliders { // Unity 座標なので Z が逆
					cs = append(cs, collider{node: x.ColliderGroups[i].Node, offset: vec3{c.Offset.X, c.Offset.Y, -c.Offset.Z}, radius: c.Radius})
				}
			}
			var walk func(int)
			walk = func(n int) {
				if n < 0 || used[n] {
					return
				}
				used[n] = true
				ch, tip := m.j.Nodes[n].Children, -1
				if len(ch) > 0 {
					tip = ch[0]
				}
				s.add(n, tip, g.Stiffiness, vec3{g.GravityDir.X, g.GravityDir.Y, g.GravityDir.Z}.scale(g.GravityPower), g.DragForce, g.HitRadius, cs)
				for _, c := range ch {
					walk(c)
				}
			}
			for _, b := range g.Bones {
				walk(b)
			}
		}
	}
	if m.size != nil { // 当たり判定も体型に合わせる
		for _, j := range s.joints {
			j.radius *= m.size[j.node]
			for i, c := range j.colliders {
				k := m.size[c.node]
				c.offset, c.tail, c.radius = c.offset.scale(k), c.tail.scale(k), c.radius*k
				j.colliders[i] = c
			}
		}
	}
	rank := make([]int, len(m.order))
	for i, n := range m.order {
		rank[n] = i
	}
	sort.SliceStable(s.joints, func(i, j int) bool { return rank[s.joints[i].node] < rank[s.joints[j].node] }) // 親から解く
	s.reset()
	return s
}

func (s *springs) add(node, tip int, stiff float64, gravity vec3, drag, radius float64, cs []collider) {
	v := vec3{}
	if tip >= 0 {
		v = s.m.restT[tip]
		for k := range v {
			v[k] *= s.m.restS[node][k]
		}
	}
	if v.len() < 1e-6 { // 先端が無ければ、骨の伸びる向きに 7cm とみなす
		if v = s.m.restT[node]; v.len() < 1e-6 {
			v = vec3{0, -1, 0}
		}
		v = v.unit().scale(.07)
	}
	s.joints = append(s.joints, &joint{node: node, axis: v.unit(), length: v.len(), stiff: stiff, drag: drag, radius: radius, gravity: gravity, colliders: slices.Clone(cs)})
}

// 揺れを止め、今の姿勢を静止状態とする
func (s *springs) reset() {
	for _, j := range s.joints {
		s.m.q[j.node] = s.m.restQ[j.node]
	}
	s.m.dirty = true
	w := s.m.world()
	for _, j := range s.joints {
		j.cur = w[j.node].point(j.axis.scale(j.length))
		j.prev = j.cur
	}
}

func (s *springs) step(dt float64) {
	if len(s.joints) == 0 || dt <= 0 {
		return
	}
	dt = math.Min(dt, 1./20)
	m := s.m
	n := len(m.parent)
	pos, rot, size, done := make([]vec3, n), make([]quat, n), make([]float64, n), make([]bool, n)
	place := func(i int) (parent quat) { // 位置と倍率だけ決める
		pq, pp, ps := quat{0, 0, 0, 1}, vec3{}, 1.
		if p := m.parent[i]; p >= 0 {
			pq, pp, ps = rot[p], pos[p], size[p]
		}
		pos[i], size[i] = pp.add(pq.dir(m.t[i].scale(ps))), ps*m.s[i][0]
		return pq
	}
	var frame func(int)
	frame = func(i int) {
		if i >= 0 && !done[i] {
			frame(m.parent[i])
			rot[i] = place(i).mul(m.q[i])
			done[i] = true
		}
	}
	for _, j := range s.joints {
		i := j.node
		frame(m.parent[i])
		pq := place(i)
		head, k := pos[i], size[i]
		base := pq.mul(m.restQ[i])
		rest, length := base.dir(j.axis), j.length*k
		fit := func(x vec3) vec3 { d := x.sub(head); return head.add(d.scale(length / math.Max(d.len(), 1e-9))) }
		tip := fit(j.cur.add(j.cur.sub(j.prev).scale(1 - j.drag)).add(rest.scale(j.stiff).add(j.gravity).scale(dt)))
		for _, c := range j.colliders {
			frame(c.node)
			at := func(v vec3) vec3 { return pos[c.node].add(rot[c.node].dir(v.scale(size[c.node]))) }
			o := at(c.offset)
			if c.capsule {
				seg := at(c.tail).sub(o)
				o = o.add(seg.scale(clamp(tip.sub(o).dot(seg)/math.Max(seg.dot(seg), 1e-12), 0, 1)))
			}
			d, reach := tip.sub(o), c.radius*size[c.node]+j.radius*k
			if l := d.len(); l > 1e-9 && l < reach {
				tip = fit(o.add(d.scale(reach / l)))
			}
		}
		j.prev, j.cur = j.cur, tip
		rot[i] = fromTo(rest, tip.sub(head).scale(1/math.Max(length, 1e-9))).mul(base).unit()
		done[i] = true
		m.q[i] = pq.inv().mul(rot[i]).unit()
	}
	m.dirty = true
}
