package main

// 関節をつかんで動かす (逆運動学)。つながった骨を、人の体として無理のない範囲で曲げる

import (
	"math"
	"slices"
	"strings"
)

// 1 回のドラッグ。いつも始めた時の姿勢から解き直すので、行って戻れば元の姿勢に戻る
type grab struct {
	m     *model
	bone  string
	whole bool // 届かない分を背骨・腰で補い、足を地面に残す
	t     map[int][2]any
	from  vec3 // つかんだ関節の、始めの位置
	feet  map[string]foot
	hint  vec3        // カメラの方向。体にめり込む手はこちらへ逃がす
	chest float64     // 肩幅から見積もった体の太さ (半径)
	thick [13]float64 // 腰から首までの、実際の厚み
	head  float64     // 頭の高さ
	push0 float64     // 始めからめり込んでいた分 (手首と前腕)
	arm0  float64
}

type foot struct {
	at   vec3
	turn quat
}

const (
	maxElbow = 148.
	maxKnee  = 150.
)

// 骨ごとの、T ポーズから曲げてよい角度
var bendLimit = map[string]float64{"spine": 35, "chest": 30, "upperChest": 25, "neck": 40, "head": 55, "Shoulder": 25, "Foot": 45, "Toes": 45}

func sideOf(b string) (side, part string) {
	for _, s := range []string{"left", "right"} {
		if p := strings.TrimPrefix(b, s); p != b {
			return s, p
		}
	}
	return "", b
}

func newGrab(m *model, bone string, whole bool, back vec3) *grab {
	g := &grab{m: m, bone: bone, whole: whole, hint: back, t: map[int][2]any{}, feet: map[string]foot{}}
	for _, i := range m.human {
		g.t[i] = [2]any{m.t[i], m.q[i]}
	}
	g.from = m.posOf(bone)
	for _, s := range []string{"left", "right"} {
		if g.has(s+"UpperLeg", s+"LowerLeg", s+"Foot") {
			g.feet[s] = foot{m.posOf(s + "Foot"), g.turn(m.human[s+"Foot"])}
		}
	}
	if g.has("leftUpperArm", "rightUpperArm") {
		g.chest = m.posOf("leftUpperArm").sub(m.posOf("rightUpperArm")).len() * .6
	}
	_, tall := m.proportion()
	g.head = math.Max(.05, tall-m.restHeight("head"))
	if _, p := sideOf(bone); p == "Hand" {
		g.measure()
		g.push0 = g.push(g.from)
		if side, _ := sideOf(bone); g.has(side + "LowerArm") {
			g.arm0 = g.forearm(g.limb(side, false))
		}
	}
	return g
}

// 服や体型を含めた胴の厚みを、T ポーズの体の正面側で測る
func (g *grab) measure() {
	m := g.m
	t, q, s := slices.Clone(m.t), slices.Clone(m.q), slices.Clone(m.s)
	m.reset()
	low, high := g.torso()
	n := float64(len(g.thick) - 1)
	m.eachVertex("", func(v vec3) {
		k := (v[2] - low[2]) / (high[2] - low[2]) * n
		if math.Abs(v[0]-low[0]) > g.chest*.6 || k < -.5 || k > n-1 { // 首の近くは、あごや髪が入るので測らない
			return
		}
		i := int(math.Round(k))
		g.thick[i] = math.Max(g.thick[i], v[1]-(low[1]+(high[1]-low[1])*k/n))
	})
	copy(m.t, t)
	copy(m.q, q)
	copy(m.s, s)
	m.dirty = true
}

// 胴の芯の両端
func (g *grab) torso() (low, high vec3) {
	low, high = g.m.posOf("hips"), g.m.posOf(upperBody(g.m))
	if g.has("neck") {
		high = g.m.posOf("neck")
	}
	return
}

func (g *grab) has(bones ...string) bool {
	for _, b := range bones {
		if _, ok := g.m.human[b]; !ok {
			return false
		}
	}
	return true
}

// T ポーズでの高さ
func (m *model) restHeight(bone string) float64 {
	t := mat4{{1}, {0, 1}, {0, 0, 1}, {0, 0, 0, 1}}
	for i := m.human[bone]; i >= 0; i = m.parent[i] {
		t = trs(m.restT[i], m.restQ[i], m.restS[i]).mul(t)
	}
	return m.toZ.mul(t).point(vec3{})[2]
}

// 骨 i の全体での向き (モデルの座標)
func (g *grab) turn(i int) quat {
	q := quat{0, 0, 0, 1}
	for ; i >= 0; i = g.m.parent[i] {
		q = g.m.q[i].mul(q)
	}
	return q
}

func (g *grab) setTurn(i int, q quat) {
	if p := g.m.parent[i]; p >= 0 {
		q = g.turn(p).inv().mul(q)
	}
	g.m.q[i] = q.unit()
	g.m.dirty = true
}

// T ポーズで v を向いていたものが、骨と一緒に回って今どちらを向いているか
func (g *grab) carried(bone string, v vec3) vec3 {
	i := g.m.human[bone]
	rest := quat{0, 0, 0, 1}
	for p := i; p >= 0; p = g.m.parent[p] {
		rest = g.m.restQ[p].mul(rest)
	}
	return g.m.toZ.dir(g.turn(i).mul(rest.inv()).dir(g.m.toZ.dirT(v)))
}

// a を b の向きへ向ける最短の回転を、割合 k だけ骨にかける
func (g *grab) aim(bone string, a, b vec3, k float64) {
	if axis, angle := between(a, b); angle > 1e-7 {
		g.m.rotate(bone, axis, angle*k*180/math.Pi)
	}
}

func between(a, b vec3) (axis vec3, angle float64) {
	if a.len() < 1e-9 || b.len() < 1e-9 {
		return X, 0
	}
	a, b = a.unit(), b.unit()
	n := cross(a, b)
	if n.len() < 1e-9 {
		if a.dot(b) > 0 {
			return X, 0
		}
		if n = cross(a, X); n.len() < .1 {
			n = cross(a, Y)
		}
		return n.unit(), math.Pi
	}
	return n.unit(), math.Atan2(n.len(), a.dot(b))
}

// axis の周りに a を b へ合わせる角度 (-π..π)
func around(axis, a, b vec3) float64 {
	a, b = flat(a, axis), flat(b, axis)
	return math.Atan2(cross(a, b).dot(axis), a.dot(b))
}

// axis に垂直な成分
func flat(v, axis vec3) vec3 { return v.sub(axis.scale(v.dot(axis))) }

// T ポーズからの角度を抑える。始めから曲がっていた分までは許す
func (g *grab) limit(bone string) {
	_, part := sideOf(bone)
	most, ok := bendLimit[part]
	if !ok {
		return
	}
	i := g.m.human[bone]
	toBody := func(v vec3) vec3 { return v }
	if slices.Contains(trunk, bone) { // 背骨は前へよく曲がり、横・後ろ・ひねりは小さい
		rest := quat{0, 0, 0, 1}
		for p := i; p >= 0; p = g.m.parent[p] {
			rest = g.m.restQ[p].mul(rest)
		}
		toBody = func(v vec3) vec3 {
			if v = g.m.toZ.dir(rest.dir(v)); v[0] > 0 {
				v[0] /= .45
			}
			return vec3{v[0], v[1] / .45, v[2] / .5}
		}
	}
	size := func(q quat) (turn vec3, deg float64) {
		v := vec3{q[0], q[1], q[2]}
		if v.len() < 1e-9 {
			return
		}
		turn = v.unit().scale(2 * math.Atan2(v.len(), math.Abs(q[3])) * math.Copysign(1, q[3]))
		return turn, toBody(turn).len() * 180 / math.Pi
	}
	_, was := size(g.m.restQ[i].inv().mul(g.t[i][1].(quat)))
	turn, now := size(g.m.relQ(i))
	if most = math.Max(most, was); now > most+1e-6 {
		turn = turn.scale(most / now)
		g.m.setRelQ(i, axisAngle(turn.unit(), turn.len()))
	}
}

// 背骨などを少しずつ同じ向きに曲げて、end を to へ近づける
func (g *grab) bend(chain []string, end string, to vec3) {
	var use []string
	for _, b := range chain {
		if g.has(b) && b != end {
			use = append(use, b)
		}
	}
	if len(use) == 0 {
		return
	}
	for n := 0; n < 12; n++ {
		base := g.m.posOf(use[0])
		axis, angle := between(g.m.posOf(end).sub(base), to.sub(base))
		if angle < 1e-5 {
			return
		}
		for _, b := range use {
			g.m.rotate(b, axis, angle/float64(len(use))*180/math.Pi)
			g.limit(b)
		}
	}
}

// 腕か脚。b は肘・膝、flex は T ポーズで b を曲げる軸
type limb struct {
	a, b, c string
	flex    vec3
	most    float64 // 曲げられる角度
	near    vec3    // T ポーズの体から見て、肘・膝が自然に向く方向
	body    string
}

func (g *grab) limb(side string, leg bool) limb {
	out := 1.
	if side == "left" {
		out = -1
	}
	if leg {
		return limb{side + "UpperLeg", side + "LowerLeg", side + "Foot", cross(Z, Y), maxKnee, vec3{.15 * out, 1, 0}, "hips"}
	}
	return limb{side + "UpperArm", side + "LowerArm", side + "Hand", cross(vec3{out, 0, 0}, Y), maxElbow, vec3{.4 * out, -.35, -1}, upperBody(g.m)}
}

func (g *grab) lengths(l limb) (a, b float64) {
	p := g.m.posOf(l.b)
	return p.sub(g.m.posOf(l.a)).len(), g.m.posOf(l.c).sub(p).len()
}

// 付け根から先端までの距離の範囲
func (g *grab) reach(l limb) (lo, hi float64) {
	a, b := g.lengths(l)
	return math.Sqrt(math.Max(0, a*a+b*b+2*a*b*math.Cos(radians(l.most)))), (a + b) * .9995
}

// 先端 (手首・足首) を to へ置く
func (g *grab) solve(l limb, to vec3) {
	m := g.m
	root := m.posOf(l.a)
	a, b := g.lengths(l)
	lo, hi := g.reach(l)
	v := to.sub(root)
	if v.len() < 1e-6 || a < 1e-6 || b < 1e-6 {
		return
	}
	d := clamp(v.len(), lo, hi)
	moved := to.sub(m.posOf(l.c)).len()
	// 肘・膝の角度を、付け根からの距離に合わせる
	want := math.Acos(clamp((d*d-a*a-b*b)/(2*a*b), -1, 1))
	upper, lower := m.posOf(l.b).sub(root), m.posOf(l.c).sub(m.posOf(l.b))
	axis, now := between(upper, lower)
	if now < radians(4) { // ほぼ真っすぐなら、体のつくりで決まる向きに曲げる
		axis = flat(g.carried(l.a, l.flex), upper.unit()).unit()
		now *= math.Copysign(1, cross(upper, lower).dot(axis))
	}
	m.rotate(l.b, axis, (want-now)*180/math.Pi)
	g.aim(l.a, m.posOf(l.c).sub(root), v, 1)
	// 肘・膝を自然な側へ寄せる。小さな動きでは、今の向きをなるべく保つ
	line := v.unit()
	e, p := flat(m.posOf(l.b).sub(root), line), flat(g.carried(l.body, l.near.unit()), line)
	if e.len() > 1e-6 && p.len() > 1e-6 {
		k := .85 * smooth(moved/(.5*(a+b))) * smooth(e.len()/(.35*a)) * smooth(p.len()/.4)
		turn := around(line, e, p)
		m.rotate(l.a, line, turn*k*math.Cos(turn/2)*180/math.Pi)
	}
}

// 肘・膝を to の方へ動かし、先端はなるべく元の場所に残す
func (g *grab) solveMiddle(l limb, to vec3, most float64) {
	m := g.m
	root, tip := m.posOf(l.a), m.posOf(l.c)
	g.aim(l.a, m.posOf(l.b).sub(root), to.sub(root), 1)
	mid := m.posOf(l.b)
	u, s := mid.sub(root), tip.sub(mid)
	if u.len() < 1e-6 || s.len() < 1e-6 {
		return
	}
	u = u.unit()
	axis, angle := between(u, s)
	angle *= smooth(s.len() / (.6 * m.posOf(l.c).sub(mid).len())) // 先端の元の位置を通るときに裏返らないように
	twist := around(u, g.carried(l.a, l.flex), axis)
	turn := clamp(twist, -radians(most), radians(most)) * smooth(angle/radians(25))
	m.rotate(l.a, u, turn*180/math.Pi)
	// 曲がらない側へ動かしたときは、代わりに真っすぐ伸ばす
	angle = math.Min(angle, radians(l.most)) * smooth((180-math.Abs(twist)*180/math.Pi)/math.Min(70, 180-most))
	hinge := flat(g.carried(l.a, l.flex), u)
	g.aim(l.b, m.posOf(l.c).sub(mid), u, 1)
	if hinge.len() > 1e-6 {
		m.rotate(l.b, hinge.unit(), angle*180/math.Pi)
	}
}

// 足の裏の向きを保つ。足首が曲がり過ぎる分は、すねに付いていく
func (g *grab) keepFoot(side string) {
	g.setTurn(g.m.human[side+"Foot"], g.feet[side].turn)
	g.limit(side + "Foot")
}

// 腰を v だけ動かし、足は元の場所に残す。planted なら足が離れない所で止める
func (g *grab) shift(v vec3, planted bool) {
	at := map[string]vec3{}
	for s := range g.feet {
		at[s] = g.m.posOf(s + "UpperLeg")
	}
	for n := 0; n < 30 && g.whole; n++ {
		for _, s := range []string{"left", "right"} {
			f, ok := g.feet[s]
			if !ok {
				continue
			}
			lo, hi := g.reach(g.limb(s, true))
			d := at[s].add(v).sub(f.at)
			if !planted {
				hi = math.Inf(1)
			}
			hi, lo = math.Max(hi, at[s].sub(f.at).len()), math.Min(lo, at[s].sub(f.at).len())
			if n := d.len(); n > 1e-6 && (n > hi || n < lo) {
				v = v.add(d.scale(clamp(n, lo, hi)/n - 1))
			}
		}
	}
	g.m.move("hips", v)
	if !g.whole {
		return
	}
	for s, f := range g.feet {
		g.solve(g.limb(s, true), f.at)
		g.keepFoot(s)
	}
}

// 前腕と手首が、胴・太もも・頭にどれだけ入っているか
func (g *grab) forearm(l limb) (out float64) {
	b, c := g.m.posOf(l.b), g.m.posOf(l.c)
	for _, k := range []float64{.4, .7, 1} {
		out = math.Max(out, g.pushBody(b.add(c.sub(b).scale(k))))
	}
	return
}

// 手首を to へ置く。腕が体を突き抜けるなら、抜けなくなるまで手前に出す
func (g *grab) clear(l limb, to vec3) {
	m := g.m
	a, b := m.human[l.a], m.human[l.b]
	qa, qb := m.q[a], m.q[b]
	inside := func(z float64) float64 {
		m.q[a], m.q[b], m.dirty = qa, qb, true
		g.solve(l, to.add(g.hint.scale(z)))
		return g.forearm(l) - g.arm0
	}
	const step, enough = .04, .004
	if inside(0) <= enough {
		return
	}
	best, least := 0., math.Inf(1)
	for z := step; z < 1; z += step {
		d := inside(z)
		if d < least {
			best, least = z, d
		}
		if d <= enough {
			lo := z - step
			for n := 0; n < 5; n++ {
				if mid := (lo + z) / 2; inside(mid) <= enough {
					z = mid
				} else {
					lo = mid
				}
			}
			inside(z)
			return
		}
	}
	inside(best)
}

var trunk = []string{"spine", "chest", "upperChest", "neck"}

// p が球の中にあるとき、カメラの方へどれだけ出せば外に出るか
func (g *grab) escape(p, c vec3, r float64) float64 {
	d := p.sub(c)
	k := d.dot(g.hint)
	if q := k*k - d.dot(d) + r*r; q > 0 {
		return math.Max(0, math.Sqrt(q)-k)
	}
	return 0
}

// 肘・膝は付け根からの距離が決まっている。画面上で近過ぎる分は、奥行き (たいてい体の前) に出す
func (g *grab) onSphere(l limb, to vec3) vec3 {
	root := g.m.posOf(l.a)
	r, _ := g.lengths(l)
	depth := g.from.sub(root).dot(g.hint)
	if math.Abs(depth) < .25*r {
		depth = g.hint.dot(g.carried(l.body, vec3{l.near[0], 1, 0}))
	}
	v := flat(to.sub(root), g.hint)
	z := math.Sqrt(math.Max(0, r*r-v.dot(v)))
	return root.add(v).add(g.hint.scale(math.Copysign(z, depth)))
}

// 胴・頭と、手首が入れない肩の近くを避けるため、カメラの方へ出す量
func (g *grab) push(p vec3) (out float64) {
	ball := func(c vec3, r float64) { out = math.Max(out, g.escape(p, c, r)) }
	if side, _ := sideOf(g.bone); g.has(side+"UpperArm", side+"LowerArm", side+"Hand") {
		l := g.limb(side, false)
		lo, _ := g.reach(l)
		ball(g.m.posOf(l.a), lo*1.1)
	}
	return math.Max(out, g.pushBody(p))
}

// 胴・太もも・頭だけを避ける量
func (g *grab) pushBody(p vec3) (out float64) {
	ball := func(c vec3, r float64) { out = math.Max(out, g.escape(p, c, r)) }
	for s := range g.feet {
		a, b := g.m.posOf(s+"UpperLeg"), g.m.posOf(s+"LowerLeg")
		for i := 0; i <= 10; i++ {
			ball(a.add(b.sub(a).scale(float64(i)/10)), g.chest*(1-.03*float64(i)))
		}
	}
	low, high := g.torso()
	for i, r := range g.thick {
		ball(low.add(high.sub(low).scale(float64(i)/float64(len(g.thick)-1))), math.Max(g.chest*.8, r+g.chest*.3)) // 腕の太さの分を足す
	}
	ball(g.m.posOf("head").add(g.carried("head", Z).scale(g.head*.45)), g.head*.5)
	return
}

// つかんだ関節を to へ動かす
func (g *grab) drag(to vec3) {
	m := g.m
	for i, x := range g.t {
		m.t[i], m.q[i] = x[0].(vec3), x[1].(quat)
	}
	m.dirty = true
	if to.sub(g.from).len() < 1e-9 {
		return
	}
	side, part := sideOf(g.bone)
	end := g.bone
	parent := func() string { // つながっている、すぐ手前の人型ボーン
		for p := m.parent[m.human[end]]; p >= 0; p = m.parent[p] {
			for b, i := range m.human {
				if i == p {
					return b
				}
			}
		}
		return ""
	}
	switch {
	case part == "Hand" && g.has(side+"UpperArm", side+"LowerArm"):
		to = to.add(g.hint.scale(math.Max(0, g.push(to)-g.push0)))
		l := g.limb(side, false)
		_, far := g.reach(l)
		over := func() (vec3, float64) { // 腕を伸ばしても足りない分
			v := to.sub(m.posOf(l.a))
			return v.unit(), v.len() - far*.985
		}
		if g.whole {
			if v, d := over(); d > 0 {
				g.bend([]string{"spine", "chest", "upperChest", side + "Shoulder"}, l.a, m.posOf(l.a).add(v.scale(d)))
			}
			if v, d := over(); d > 0 && len(g.feet) == 2 {
				g.shift(v.scale(d*smooth(d/.2)), true) // 少し足りないだけなら腰までは動かさない
			}
		}
		g.clear(l, to)
	case part == "Foot" && g.has(side+"UpperLeg", side+"LowerLeg"):
		to[2] = math.Max(to[2], math.Min(g.from[2], m.restHeight(g.bone))) // 床より下へは行かない
		l := g.limb(side, true)
		lo, _ := g.reach(l)
		g.solve(l, to.add(g.hint.scale(g.escape(to, m.posOf(l.a), lo*1.1))))
		g.keepFoot(side)
	case part == "LowerArm" && g.has(side+"UpperArm", side+"Hand"):
		l := g.limb(side, false)
		g.solveMiddle(l, g.onSphere(l, to), 120)
	case part == "LowerLeg" && g.has(side+"UpperLeg", side+"Foot"):
		l := g.limb(side, true)
		g.solveMiddle(l, g.onSphere(l, to), 60)
		g.keepFoot(side)
	case part == "hips" || part == "spine" || part == "UpperLeg":
		g.shift(to.sub(g.from), false)
	case part == "chest" || part == "upperChest" || part == "neck" || part == "head" || part == "Shoulder" || part == "UpperArm":
		chain := append([]string{}, trunk...)
		if part == "Shoulder" || part == "UpperArm" {
			chain = []string{"spine", "chest", "upperChest"}
			if part == "UpperArm" {
				chain = append(chain, side+"Shoulder")
			}
		}
		for i, b := range chain {
			if b == end {
				chain = chain[:i]
				break
			}
		}
		face := g.turn(m.human["head"])
		if !g.whole {
			for !g.has(chain[len(chain)-1]) && len(chain) > 1 {
				chain = chain[:len(chain)-1]
			}
			chain = chain[len(chain)-1:]
		}
		g.bend(chain, end, to)
		if g.whole && len(g.feet) == 2 {
			g.shift(to.sub(m.posOf(end)), true)
		}
		// 体が傾いても、顔はなるべく元の方を向く
		h := m.human["head"]
		now := g.turn(h)
		g.setTurn(h, now.mix(face, .5))
		g.limit("head")
	default: // 目・あご・つま先など。手前の骨を回す
		if b := parent(); b != "" {
			at := m.posOf(b)
			g.aim(b, g.from.sub(at), to.sub(at), 1)
			g.limit(b)
		}
	}
}
