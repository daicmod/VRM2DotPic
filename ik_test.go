package main

import (
	"math"
	"math/rand"
	"testing"
)

// 膝・肘が体のつくりと逆に曲がっていないか。逆なら負の角度 (度)
func bendOf(g *grab, l limb) float64 {
	u, s := g.m.posOf(l.b).sub(g.m.posOf(l.a)), g.m.posOf(l.c).sub(g.m.posOf(l.b))
	n, a := between(u, s)
	return a * 180 / math.Pi * math.Copysign(1, n.dot(g.carried(l.a, l.flex)))
}

func TestGrab(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		m := open(t, path)
		start := func(b string, whole bool) *grab {
			m.reset()
			for i, s := range []string{"rightUpperArm", "leftUpperArm"} {
				m.rotate(s, Y, 65*float64(1-2*i))
			}
			return newGrab(m, b, whole, Y)
		}
		near := func(name string, a, b vec3, tol float64) {
			t.Helper()
			if d := a.sub(b).len(); !(d < tol) {
				t.Errorf("%s: %.3f m 離れている", name, d)
			}
		}
		// 手: 届く所には届き、肘は逆に曲がらない。元の場所へ戻せば元の姿勢に戻る
		r := rand.New(rand.NewSource(1))
		for _, s := range []string{"left", "right"} {
			g := start(s+"Hand", true)
			l := g.limb(s, false)
			_, far := g.reach(l)
			was, root := m.getPose(), m.posOf(l.a)
			for n := 0; n < 200; n++ {
				v := vec3{r.NormFloat64(), math.Abs(r.NormFloat64()) + .3, r.NormFloat64()}.unit().scale(far * (.4 + .5*r.Float64()))
				to := root.add(v)
				if g.push(to) > 0 {
					continue
				}
				g.drag(to)
				if tip := m.posOf(l.c); flat(tip.sub(to), g.hint).len() > .002+far*.02 || tip.sub(to).dot(g.hint) < -.002 {
					near("手", tip, to, .002) // 前腕を避けて手前に出るのはよい
				}
				if b := bendOf(g, l); b < -1 || b > maxElbow+1 {
					t.Fatal("肘の角度", b)
				}
			}
			g.drag(g.from)
			for k, q := range was.Bones {
				if p := m.relQ(m.human[k]); math.Abs(p[0]*q[0]+p[1]*q[1]+p[2]*q[2]+p[3]*q[3]) < 1-1e-9 {
					t.Error("元に戻らない", k)
				}
			}
			// 胸の前へ動かしても、体にめり込まない
			g.drag(m.posOf(upperBody(m)))
			if p := m.posOf(l.c); g.push(p) > .01 {
				t.Error("手が体の中にある", p)
			}
		}
		// 腰を下げると膝が曲がり、足は動かない
		for _, b := range []string{"hips", "head", "leftHand"} {
			g := start(b, true)
			down := vec3{0, 0, -.25}
			if b == "leftHand" {
				down = vec3{-.1, .3, -m.posOf(b)[2] + .05}
			}
			g.drag(g.from.add(down))
			for s, f := range g.feet {
				near(b+" で足", m.posOf(s+"Foot"), f.at, .004)
				if k := bendOf(g, g.limb(s, true)); k < -1 || b != "leftHand" && k < 30 {
					t.Error(b, "膝", k)
				}
				if m.posOf(s + "LowerLeg")[1] < m.posOf("hips")[1]-.02 {
					t.Error(b, "膝が後ろへ出た")
				}
			}
			near(b, m.posOf(b), g.from.add(down), map[string]float64{"hips": .001, "head": .06, "leftHand": .12}[b])
			if g.has("leftFoot") && m.posOf("hips")[2] > g.t[m.human["hips"]][0].(vec3).len()+1 {
				t.Error("腰が高い")
			}
		}
		g := start("leftHand", false)
		g.drag(g.from.add(vec3{-3, 0, 2}))
		if q := m.relQ(m.human["spine"]); math.Abs(q[3]) < 1-1e-9 {
			t.Error("連動を切っても背骨が動く")
		}
		// 足は床より下へ行かず、膝は前へ曲がる
		g = start("rightFoot", true)
		g.drag(g.from.add(vec3{.1, .2, -.4}))
		if m.posOf("rightFoot")[2] < g.from[2]-.01 {
			t.Error("足が床の下")
		}
		g.drag(g.from.add(vec3{0, .1, .35}))
		near("足", m.posOf("rightFoot"), g.from.add(vec3{0, .1, .35}), .002)
		if m.posOf("rightLowerLeg")[1] < .1 {
			t.Error("膝が前に出ない", m.posOf("rightLowerLeg"))
		}
		// どの関節をどこへ動かしても、曲がる範囲を守り、少しの動きで姿勢が跳ばない
		for _, b := range boneNames[:25] {
			if _, ok := m.human[b]; !ok {
				continue
			}
			for _, whole := range []bool{true, false} {
				g := start(b, whole)
				for n := 0; n < 16; n++ {
					dir := vec3{r.NormFloat64(), 0, r.NormFloat64()}.unit()
					var last map[string]vec3
					for k := 0; k <= 60; k++ {
						g.drag(g.from.add(dir.scale(float64(k) * .01)))
						at := map[string]vec3{}
						for x := range m.human {
							if at[x] = m.posOf(x); !(at[x].len() < 10) {
								t.Fatal("位置がおかしい", b, x, at[x])
							}
							if last != nil && !isFinger(x) && flat(at[x].sub(last[x]), g.hint).len() > .16 { // 画面上の動き
								t.Errorf("%s を %v へ %d cm: %s が %.2f m 跳んだ", b, dir, k, x, at[x].sub(last[x]).len())
							}
						}
						last = at
						for _, s := range []string{"left", "right"} {
							for _, leg := range []bool{false, true} {
								if a := bendOf(g, g.limb(s, leg)); a < -2 || a > maxKnee+2 {
									t.Errorf("%s を動かすと %s の曲がりが %.0f 度 (脚 %v)", b, s, a, leg)
								}
							}
						}
						if t.Failed() {
							return
						}
					}
				}
			}
		}
	})
}
