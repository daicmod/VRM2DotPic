package main

// 動き。内蔵の動作と、モーションファイル (VRMA / BVH) の再生

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type motion struct {
	id, name string // id はファイル名と --motion に使う
	seconds  float64
	act      func(m *model, t float64) (lift float64) // t は 0..1。足が地面から離れる高さ (m) を返す
	clip     *clip
	travel   bool // 前後左右の移動も再現する
}

var motions = []*motion{
	{id: "walk", name: "歩く", seconds: .9, act: actWalk}, {id: "run", name: "走る", seconds: .6, act: actRun},
	{id: "jump", name: "ジャンプ", seconds: 1.1, act: actJump}, {id: "wave", name: "手を振る", seconds: 1.2, act: actWave},
	{id: "idle", name: "待機 (呼吸)", seconds: 2.4, act: actIdle}, {id: "bow", name: "おじぎ", seconds: 2, act: actBow},
	{id: "cheer", name: "ばんざい", seconds: .9, act: actCheer},
}

var walk = motions[0]

func findMotion(s string) (*motion, error) {
	for _, x := range motions {
		if x.id == s || x.name == s {
			return x, nil
		}
	}
	if isMotionFile(s) {
		return loadMotion(s)
	}
	var ids []string
	for _, x := range motions {
		ids = append(ids, x.id)
	}
	return nil, errors.New(T("動きは ") + strings.Join(ids, " ") + T(" か、.vrma / .bvh ファイルで指定してください: ") + s)
}

var X, Y, Z = vec3{1, 0, 0}, vec3{0, 1, 0}, vec3{0, 0, 1}
var feet = []string{"leftFoot", "leftToes", "rightFoot", "rightToes"}

// t < 0 で待機、0..1 で動きの 1 周。custom は待機に使うポーズ
func setPose(m *model, head float64, mo *motion, t float64, custom *pose) {
	m.reset()
	m.overlay = nil
	rest := map[string]float64{}
	for _, n := range feet {
		if _, ok := m.bone(n); ok {
			rest[n] = m.posOf(n)[2]
		}
	}
	lift, ground := 0., true
	switch {
	case t < 0 && custom != nil:
		m.applyPose(custom)
	case t < 0:
		stand(m, 0)
	case mo.clip != nil:
		mo.clip.apply(m, t, mo.travel)
		ground = false
	default:
		lift = mo.act(m, t)
	}
	h := m.human["head"]
	m.s[h] = m.restS[h].scale(head)
	m.dirty = true
	if !ground || len(rest) == 0 {
		return
	}
	low := math.Inf(1) // 低いほうの足を地面に合わせる
	for n, z := range rest {
		low = math.Min(low, m.posOf(n)[2]-z)
	}
	m.move("hips", vec3{0, 0, lift - low})
}

func upperBody(m *model) string {
	for _, b := range []string{"upperChest", "chest"} {
		if _, ok := m.bone(b); ok {
			return b
		}
	}
	return "spine"
}

// 左右で繰り返す。sg は腕の伸びる向き
func sides(m *model, f func(i int, s string, sg float64)) {
	for i, s := range []string{"right", "left"} {
		sg := -1.
		if m.posOf(s + "UpperArm")[0] > 0 {
			sg = 1
		}
		f(i, s, sg)
	}
}

// 腕を下ろして立つ。bend は膝を曲げる角度
func stand(m *model, bend float64) {
	sides(m, func(i int, s string, sg float64) {
		if bend != 0 {
			m.rotate(s+"UpperLeg", X, bend)
			m.rotate(s+"LowerLeg", X, -2*bend)
			m.rotate(s+"Foot", X, bend)
		}
		m.rotate(s+"UpperArm", Y, cfg.ArmDown*sg)
		m.rotate(s+"LowerArm", X, 4)
	})
}

func stride(m *model, t, step, knee, arm, elbow, lean float64) {
	ph := t * 2 * math.Pi
	s0 := math.Sin(ph)
	m.rotate("spine", X, -lean)
	m.rotate(upperBody(m), Z, -cfg.Twist*s0)
	m.rotate("neck", Z, cfg.Twist*s0)
	sides(m, func(i int, s string, sg float64) {
		p := ph + float64(i)*math.Pi
		t := step*math.Sin(p) + 3
		k := -(6 + knee*math.Max(0, math.Cos(p)))
		toe := 12*math.Max(0, math.Sin(p)) - 22*math.Max(0, -math.Sin(p))
		m.rotate(s+"UpperLeg", X, t)
		m.rotate(s+"LowerLeg", X, k)
		m.rotate(s+"Foot", X, toe-t-k)
		m.rotate(s+"UpperArm", Y, cfg.ArmDown*sg)
		m.rotate(s+"UpperArm", X, -arm*math.Sin(p))
		m.rotate(s+"LowerArm", X, elbow)
	})
}

func actWalk(m *model, t float64) float64 {
	stride(m, t, cfg.Stride, cfg.Knee, cfg.Arm, 22, cfg.Lean)
	return 0
}

func legLength(m *model) float64 {
	return math.Max(0, m.posOf("leftUpperLeg")[2]-m.posOf("leftFoot")[2])
}

func actRun(m *model, t float64) float64 {
	leg := legLength(m)
	stride(m, t, cfg.Stride*1.6, cfg.Knee*1.9, cfg.Arm*1.7, 85, cfg.Lean+9)
	return leg * .16 * math.Max(0, math.Abs(math.Sin(t*2*math.Pi))-.4)
}

func actJump(m *model, t float64) float64 {
	hill := func(a, b float64) float64 { // a から b までの山
		if t <= a || t >= b {
			return 0
		}
		return math.Sin((t - a) / (b - a) * math.Pi)
	}
	crouch, air, land := hill(0, .32), hill(.28, .74), hill(.7, 1)
	high := m.worldOf("head").point(vec3{})[2] * .2
	bend := 42*crouch + 34*land + 12*air
	m.rotate("spine", X, -12*crouch-10*land)
	sides(m, func(i int, s string, sg float64) {
		m.rotate(s+"UpperLeg", X, bend)
		m.rotate(s+"LowerLeg", X, -2*bend)
		m.rotate(s+"Foot", X, bend-30*air)
		m.rotate(s+"UpperArm", Y, (cfg.ArmDown-50*air)*sg)
		m.rotate(s+"UpperArm", X, -40*crouch+50*air)
		m.rotate(s+"LowerArm", X, 4+20*(crouch+land))
	})
	return high * air * air
}

func actWave(m *model, t float64) float64 {
	swing := math.Sin(t * 4 * math.Pi)
	m.rotate(upperBody(m), Y, -2)
	m.rotate("neck", Y, 4)
	sides(m, func(i int, s string, sg float64) {
		if i == 1 {
			m.rotate(s+"UpperArm", Y, cfg.ArmDown*sg)
			m.rotate(s+"LowerArm", X, 6)
			return
		}
		m.rotate(s+"UpperArm", Y, 8*sg)
		m.rotate(s+"LowerArm", X, 80) // 手のひらを前へ
		m.rotate(s+"LowerArm", Y, (-78+24*swing)*sg)
		m.rotate(s+"Hand", Y, 8*swing*sg)
	})
	return 0
}

func actIdle(m *model, t float64) float64 {
	s := math.Sin(t * 2 * math.Pi)
	m.rotate("spine", X, 1.2*s)
	m.rotate(upperBody(m), X, 1.5*s)
	m.rotate("neck", X, -2*s)
	bend := 9 * (1 - s) // 小さなドット絵でも上下がわかるくらい
	sides(m, func(i int, side string, sg float64) {
		m.rotate(side+"UpperLeg", X, bend)
		m.rotate(side+"LowerLeg", X, -2*bend)
		m.rotate(side+"Foot", X, bend)
		m.rotate(side+"UpperArm", Y, (cfg.ArmDown-2-2*s)*sg)
		m.rotate(side+"LowerArm", X, 6+2*s)
	})
	return 0
}

func actBow(m *model, t float64) float64 {
	d := smooth(t/.35) * smooth((1-t)/.35)
	m.rotate("spine", X, -24*d)
	m.rotate(upperBody(m), X, -16*d)
	m.rotate("neck", X, -12*d)
	sides(m, func(i int, s string, sg float64) {
		m.rotate(s+"UpperArm", Y, cfg.ArmDown*sg)
		m.rotate(s+"UpperArm", X, 22*d)
		m.rotate(s+"LowerArm", X, 4+8*d)
	})
	return 0
}

func actCheer(m *model, t float64) float64 {
	up := .5 - .5*math.Cos(t*2*math.Pi)
	leg := legLength(m)
	bend := 16 * (1 - up)
	sides(m, func(i int, s string, sg float64) {
		m.rotate(s+"UpperLeg", X, bend)
		m.rotate(s+"LowerLeg", X, -2*bend)
		m.rotate(s+"Foot", X, bend-15*up)
		m.rotate(s+"UpperArm", Y, (-30-28*up)*sg)
		m.rotate(s+"LowerArm", Y, (-40+25*up)*sg)
	})
	return leg * .12 * up
}

// ---- モーションファイル ----

// 骨の向きは「T ポーズからの回転」を、Z-up・+Y 正面の全体座標で持つ
type clip struct {
	rate   float64 // 1 秒あたりのコマ数
	bones  []string
	turns  [][]quat // [コマ][bones]
	hips   []vec3   // 腰の移動。腰の高さを 1 とする
	faces  []string
	weight [][]float64
	aim    map[string]vec3 // 元の骨格の T ポーズでの骨の向き。相手と違えば補正する
}

func isMotionFile(p string) bool {
	e := strings.ToLower(filepath.Ext(p))
	return e == ".vrma" || e == ".bvh"
}

func loadMotion(path string) (mo *motion, err error) {
	defer func() {
		if e := recover(); e != nil {
			mo, err = nil, fmt.Errorf(T("モーションファイルが壊れています: %v"), e)
		}
	}()
	var c *clip
	switch strings.ToLower(filepath.Ext(path)) {
	case ".vrma":
		c, err = loadVRMA(path)
	case ".bvh":
		c, err = loadBVH(path)
	default:
		err = errors.New(T(".vrma か .bvh を選んでください"))
	}
	if err != nil {
		return nil, err
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	id := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?* `, r) || r < 32 {
			return '_'
		}
		return r
	}, name)
	return &motion{id: id, name: name, seconds: math.Max(float64(len(c.turns)-1)/c.rate, .05), clip: c}, nil
}

func (q quat) mix(p quat, k float64) quat {
	if q[0]*p[0]+q[1]*p[1]+q[2]*p[2]+q[3]*p[3] < 0 {
		k = -k
	}
	a := 1 - math.Abs(k)
	return quat{q[0]*a + p[0]*k, q[1]*a + p[1]*k, q[2]*a + p[2]*k, q[3]*a + p[3]*k}.unit()
}

func (c *clip) apply(m *model, t float64, travel bool) {
	x := clamp(t, 0, 1) * float64(len(c.turns)-1)
	f := min(int(x), len(c.turns)-1)
	g, k := min(f+1, len(c.turns)-1), x-math.Floor(x)
	toZ, _ := decompose(m.toZ)
	at := map[string]vec3{}
	for b, i := range m.human {
		at[b] = m.nodeAt(i)
	}
	low := math.Inf(1)
	for _, b := range feet {
		if p, ok := at[b]; ok {
			low = math.Min(low, p[2])
		}
	}
	fix := map[string]quat{}
	for b, d := range c.aim {
		side, part := b[:len(b)-8], b[len(b)-8:] // UpperArm, LowerArm, UpperLeg, LowerLeg
		if p, ok := at[b]; ok {
			if q, ok := at[side+nextOf[part][0]]; ok && q.sub(p).len() > 1e-6 {
				fix[b] = fromTo(q.sub(p).unit(), d)
			}
		}
	}
	for _, s := range []string{"left", "right"} { // 手は前腕と同じだけずれている
		if q, ok := fix[s+"LowerArm"]; ok {
			fix[s+"Hand"] = q
		}
	}
	turn := map[int]quat{}
	for i, b := range c.bones {
		if n, ok := m.human[b]; ok {
			q := c.turns[f][i].mix(c.turns[g][i], k)
			if a, ok := fix[b]; ok {
				q = q.mul(a)
			}
			turn[n] = toZ.inv().mul(q).mul(toZ)
		}
	}
	rest, now := make([]quat, len(m.parent)), make([]quat, len(m.parent))
	for _, i := range m.order {
		pr, pn := quat{0, 0, 0, 1}, quat{0, 0, 0, 1}
		if p := m.parent[i]; p >= 0 {
			pr, pn = rest[p], now[p]
		}
		rest[i], now[i] = pr.mul(m.restQ[i]), pn.mul(m.restQ[i])
		if q, ok := turn[i]; ok {
			now[i] = q.mul(rest[i])
			m.q[i] = pn.inv().mul(now[i]).unit()
		}
	}
	m.dirty = true
	d := c.hips[f].scale(1 - k).add(c.hips[g].scale(k))
	if !travel {
		d[0], d[1] = 0, 0
	}
	if !math.IsInf(low, 0) {
		m.move("hips", d.scale(at["hips"][2]-low))
	}
	if len(c.faces) > 0 {
		m.overlay = map[string]float64{}
		for i, n := range c.faces {
			if name := m.faceName(n); name != "" {
				m.overlay[name] = c.weight[f][i]*(1-k) + c.weight[g][i]*k
			}
		}
	}
}

func (m *model) nodeAt(i int) vec3 { return m.toZ.dir(m.world()[i].point(vec3{})) }

var oldFaces = map[string]string{"happy": "joy", "sad": "sorrow", "relaxed": "fun", "aa": "a", "ih": "i", "ou": "u", "ee": "e", "oh": "o", "blinkleft": "blink_l", "blinkright": "blink_r"}

// VRM 1.0 の表情の名前を、このモデルでの名前にする
func (m *model) faceName(n string) string {
	want := strings.ToLower(n)
	for _, k := range m.exprNames {
		if l := strings.ToLower(k); l == want || l == oldFaces[want] {
			return k
		}
	}
	return ""
}

func loadVRMA(path string) (*clip, error) {
	m, err := openGLB(path)
	if err != nil {
		return nil, err
	}
	var a struct {
		Animations []struct {
			Channels []struct {
				Sampler int
				Target  struct {
					Node *int
					Path string
				}
			}
			Samplers []struct {
				Input, Output int
				Interpolation string
			}
		}
		Extensions struct {
			V *struct {
				Humanoid struct {
					HumanBones map[string]struct{ Node int }
				}
				Expressions struct {
					Preset, Custom map[string]struct{ Node int }
				}
			} `json:"VRMC_vrm_animation"`
		}
	}
	if err := json.Unmarshal(m.js, &a); err != nil {
		return nil, err
	}
	v := a.Extensions.V
	if v == nil || len(a.Animations) == 0 {
		return nil, errors.New(T("VRM アニメーション (VRMC_vrm_animation) が入っていません"))
	}
	if _, ok := v.Humanoid.HumanBones["hips"]; !ok {
		return nil, errors.New(T("腰のボーンがありません"))
	}
	type track struct {
		at, val []float32
		w       int
		mode    string
	}
	type key struct {
		node int
		path string
	}
	tracks, last := map[key]track{}, 0.
	for _, c := range a.Animations[0].Channels {
		if c.Target.Node == nil || c.Target.Path != "translation" && c.Target.Path != "rotation" {
			continue
		}
		s := a.Animations[0].Samplers[c.Sampler]
		t := track{m.read(s.Input), m.read(s.Output), 3, s.Interpolation}
		if c.Target.Path == "rotation" {
			t.w = 4
		}
		if len(t.at) == 0 {
			continue
		}
		tracks[key{*c.Target.Node, c.Target.Path}] = t
		last = math.Max(last, float64(t.at[len(t.at)-1]))
	}
	if last > 3600 || math.IsNaN(last) {
		return nil, errors.New(T("モーションが長すぎます"))
	}
	sample := func(n int, path string, x float64) ([]float64, bool) {
		t, ok := tracks[key{n, path}]
		if !ok {
			return nil, false
		}
		i := 0
		for lo, hi := 0, len(t.at)-1; lo <= hi; {
			if mid := (lo + hi) / 2; float64(t.at[mid]) <= x {
				i, lo = mid, mid+1
			} else {
				hi = mid - 1
			}
		}
		next, cubic := min(i+1, len(t.at)-1), t.mode == "CUBICSPLINE"
		k, dt := 0., float64(t.at[next]-t.at[i])
		if dt > 0 && t.mode != "STEP" {
			k = clamp((x-float64(t.at[i]))/dt, 0, 1)
		}
		get := func(i, part, c int) float64 {
			if cubic {
				return float64(t.val[(i*3+part)*t.w+c])
			}
			return float64(t.val[i*t.w+c])
		}
		out := make([]float64, t.w)
		if t.w == 4 && !cubic {
			var p, q quat
			for c := range p {
				p[c], q[c] = get(i, 0, c), get(next, 0, c)
			}
			r := p.mix(q, k)
			return append(out[:0], r[:]...), true
		}
		for c := range out {
			if cubic {
				k2, k3 := k*k, k*k*k
				out[c] = (2*k3-3*k2+1)*get(i, 1, c) + (k3-2*k2+k)*dt*get(i, 2, c) + (3*k2-2*k3)*get(next, 1, c) + (k3-k2)*dt*get(next, 0, c)
			} else {
				out[c] = get(i, 0, c)*(1-k) + get(next, 0, c)*k
			}
		}
		return out, true
	}
	n := len(m.j.Nodes)
	parent, order := make([]int, n), []int{}
	for i := range parent {
		parent[i] = -1
	}
	for i, x := range m.j.Nodes {
		for _, c := range x.Children {
			parent[c] = i
		}
	}
	var visit func(int)
	visit = func(i int) {
		order = append(order, i)
		for _, c := range m.j.Nodes[i].Children {
			visit(c)
		}
	}
	for i, p := range parent {
		if p < 0 {
			visit(i)
		}
	}
	// 時刻 x の全体座標での姿勢。x < 0 なら T ポーズ
	place := func(x float64) (rot []quat, at []vec3) {
		rot, at = make([]quat, n), make([]vec3, n)
		size := make([]vec3, n)
		for _, i := range order {
			q, t, s := quat{0, 0, 0, 1}, vec3{}, vec3{1, 1, 1}
			copy(q[:], m.j.Nodes[i].Rotation)
			copy(t[:], m.j.Nodes[i].Translation)
			copy(s[:], m.j.Nodes[i].Scale)
			if x >= 0 {
				if v, ok := sample(i, "rotation", x); ok {
					copy(q[:], v)
				}
				if v, ok := sample(i, "translation", x); ok {
					copy(t[:], v)
				}
			}
			rot[i], at[i], size[i] = q.unit(), t, s
			if p := parent[i]; p >= 0 {
				for k := range t {
					t[k] *= size[p][k]
					size[i][k] *= size[p][k]
				}
				at[i] = at[p].add(rot[p].dir(t))
				rot[i] = rot[p].mul(rot[i])
			}
		}
		return
	}
	c := &clip{rate: 30}
	for b := range v.Humanoid.HumanBones {
		c.bones = append(c.bones, b)
	}
	slices.Sort(c.bones)
	faces := []int{}
	for _, group := range []map[string]struct{ Node int }{v.Expressions.Preset, v.Expressions.Custom} {
		for name, e := range group {
			c.faces = append(c.faces, name)
			faces = append(faces, e.Node)
		}
	}
	rot0, at0 := place(-1)
	hips := v.Humanoid.HumanBones["hips"].Node
	low := math.Inf(1)
	for _, b := range feet {
		if x, ok := v.Humanoid.HumanBones[b]; ok {
			low = math.Min(low, at0[x.Node][1])
		}
	}
	high := at0[hips][1] - low
	if !(high > 1e-6) || math.IsInf(high, 0) {
		high = math.Max(at0[hips][1], 1e-6)
	}
	toZ, _ := decompose(mat4{{-1}, {0, 0, 1}, {0, 1}, {0, 0, 0, 1}}) // VRM アニメーションは Y が上、+Z が正面
	count := int(math.Ceil(last*c.rate)) + 1
	for f := 0; f < count; f++ {
		x := math.Min(float64(f)/c.rate, last)
		rot, at := place(x)
		q := make([]quat, len(c.bones))
		for k, b := range c.bones {
			i := v.Humanoid.HumanBones[b].Node
			q[k] = toZ.mul(rot[i].mul(rot0[i].inv())).mul(toZ.inv()).unit()
		}
		w := make([]float64, len(faces))
		for k, i := range faces {
			if v, ok := sample(i, "translation", x); ok {
				w[k] = clamp(v[0], 0, 1)
			}
		}
		c.turns, c.weight = append(c.turns, q), append(c.weight, w)
		c.hips = append(c.hips, toZ.dir(at[hips].sub(at0[hips])).scale(1/high))
	}
	return c, nil
}

// BVH の関節名 -> 人型ボーン。名前はソフトごとに違うので、よくある呼び方を集めてある
func bvhBones(names []string) map[string]int {
	out, keys := map[string]int{}, make([]string, len(names))
	marks := strings.NewReplacer("_", "", "-", "", " ", "", ".", "")
	prefix := strings.NewReplacer("mixamorig", "", "bip01", "", "jbipc", "", "jbip", "")
	elbow := false // 「Shoulder, Elbow, Wrist」式では Shoulder が上腕
	for i, n := range names {
		if k := strings.LastIndex(n, ":"); k >= 0 {
			n = n[k+1:]
		}
		keys[i] = prefix.Replace(marks.Replace(strings.ToLower(n)))
		elbow = elbow || strings.Contains(keys[i], "elbow")
	}
	put := func(bone string, i int) {
		if _, ok := out[bone]; !ok {
			out[bone] = i
		}
	}
	center := map[string]string{"hips": "hips", "hip": "hips", "pelvis": "hips", "root": "hips", "spine": "spine", "abdomen": "spine", "torso": "spine", "spine1": "chest", "chest": "chest",
		"spine2": "upperChest", "chest2": "upperChest", "upperchest": "upperChest", "spine3": "upperChest", "neck": "neck", "neck1": "neck", "head": "head"}
	limb := map[string]string{"collar": "Shoulder", "clavicle": "Shoulder", "shoulder": "Shoulder", "arm": "UpperArm", "uparm": "UpperArm", "upperarm": "UpperArm", "shldr": "UpperArm",
		"forearm": "LowerArm", "lowarm": "LowerArm", "lowerarm": "LowerArm", "elbow": "LowerArm", "hand": "Hand", "wrist": "Hand",
		"upleg": "UpperLeg", "upperleg": "UpperLeg", "thigh": "UpperLeg", "hip": "UpperLeg", "leg": "LowerLeg", "lowleg": "LowerLeg", "lowerleg": "LowerLeg", "knee": "LowerLeg", "calf": "LowerLeg", "shin": "LowerLeg",
		"foot": "Foot", "ankle": "Foot", "toe": "Toes", "toes": "Toes", "toebase": "Toes"}
	if elbow {
		limb["shoulder"] = "UpperArm"
	}
	for i, k := range keys {
		if b, ok := center[k]; ok {
			put(b, i)
			continue
		}
		for _, s := range [][3]string{{"left", "left", ""}, {"right", "right", ""}, {"l", "left", ""}, {"r", "right", ""}} {
			rest, ok := strings.CutPrefix(k, s[0])
			if !ok {
				rest, ok = strings.CutSuffix(k, s[0])
			}
			if b := limb[rest]; ok && b != "" {
				put(s[1]+b, i)
				break
			}
		}
	}
	if _, ok := out["hips"]; !ok && len(names) > 0 {
		out["hips"] = 0
	}
	return out
}

func loadBVH(path string) (*clip, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	word, i := strings.Fields(string(b)), 0
	next := func() string { i++; return word[i-1] }
	num := func() float64 {
		s := next()
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			panic(T("数値ではありません: ") + s)
		}
		return v
	}
	type joint struct {
		parent   int
		offset   vec3
		channels []string
	}
	var js []joint
	var names []string
	var ends []joint
	stack := []int{}
	if len(word) == 0 || !strings.EqualFold(next(), "HIERARCHY") {
		return nil, errors.New(T("BVH ファイルではありません"))
	}
	total, open := 0, -1 // open = -2 は End Site の中
	for {
		w := next()
		if strings.EqualFold(w, "MOTION") {
			break
		}
		parent := -1
		if len(stack) > 0 {
			parent = stack[len(stack)-1]
		}
		switch strings.ToUpper(w) {
		case "ROOT", "JOINT":
			name := next()
			for word[i] != "{" { // 空白の入った名前
				name += " " + next()
			}
			names, js, open = append(names, name), append(js, joint{parent: parent}), len(js)
		case "END":
			next()
			ends, open = append(ends, joint{parent: parent}), -2
		case "{":
			stack = append(stack, open)
		case "}":
			stack = stack[:len(stack)-1]
		case "OFFSET":
			o := vec3{num(), num(), num()}
			if parent == -2 {
				ends[len(ends)-1].offset = o
			} else {
				js[parent].offset = o
			}
		case "CHANNELS":
			for n := int(num()); n > 0; n-- {
				js[parent].channels = append(js[parent].channels, strings.ToLower(next()))
				total++
			}
		default:
			return nil, errors.New(T("BVH の書式が違います: ") + w)
		}
	}
	next() // Frames:
	frames := int(num())
	next()
	next() // Frame Time:
	dt := num()
	if frames < 1 || total == 0 || (len(word)-i)/total < frames {
		return nil, errors.New(T("BVH のコマ数が足りません"))
	}
	if !(dt > 0) {
		dt = 1. / 30
	}
	bones := bvhBones(names)
	for _, b := range []string{"leftUpperLeg", "rightUpperLeg", "leftUpperArm", "rightUpperArm"} {
		if _, ok := bones[b]; !ok {
			return nil, errors.New(T("手足の関節を名前から見つけられません: ") + strings.Join(names, ", "))
		}
	}
	rest := make([]vec3, len(js))
	for k, x := range js {
		rest[k] = x.offset
		if x.parent >= 0 {
			rest[k] = rest[k].add(rest[x.parent])
		}
	}
	// 上と右の向きを骨格から決める (+Y 上・+Z 正面とは限らない)
	hips := bones["hips"]
	legs := rest[bones["leftUpperLeg"]].add(rest[bones["rightUpperLeg"]]).scale(.5)
	d := rest[bones["leftUpperArm"]].add(rest[bones["rightUpperArm"]]).scale(.5).sub(legs)
	axis := 1
	for k := range d {
		if math.Abs(d[k]) > math.Abs(d[axis]) {
			axis = k
		}
	}
	up := vec3{}
	up[axis] = math.Copysign(1, d[axis])
	right := rest[bones["rightUpperLeg"]].sub(rest[bones["leftUpperLeg"]])
	right = right.sub(up.scale(right.dot(up)))
	if right.len() < 1e-9 {
		return nil, errors.New(T("左右の脚の位置が同じで、向きがわかりません"))
	}
	right = right.unit()
	front := cross(up, right)
	toZ, _ := decompose(mat4{{right[0], right[1], right[2]}, {front[0], front[1], front[2]}, {up[0], up[1], up[2]}, {0, 0, 0, 1}})
	c := &clip{rate: 1 / dt, aim: map[string]vec3{}}
	for b := range bones {
		c.bones = append(c.bones, b)
	}
	slices.Sort(c.bones)
	for _, s := range []string{"left", "right"} {
		for _, p := range []string{"UpperArm", "LowerArm", "UpperLeg", "LowerLeg"} {
			a, ok := bones[s+p]
			b, ok2 := bones[s+nextOf[p][0]]
			if ok && ok2 && rest[b].sub(rest[a]).len() > 1e-9 {
				c.aim[s+p] = toZ.dir(rest[b].sub(rest[a])).unit()
			}
		}
	}
	low := math.Inf(1) // 全コマで一番低い関節を床とみなす
	high := 0.
	for _, r := range rest {
		high = math.Max(high, toZ.dir(rest[hips].sub(r))[2])
	}
	if high < 1e-9 {
		return nil, errors.New(T("脚の長さが 0 です"))
	}
	for f := 0; f < frames; f++ {
		rot, at := make([]quat, len(js)), make([]vec3, len(js))
		for k, x := range js {
			q, t := quat{0, 0, 0, 1}, x.offset
			moved := false
			for _, ch := range x.channels {
				v := num()
				a := int(ch[0] - 'x')
				if a < 0 || a > 2 {
					panic(T("不明なチャンネル: ") + ch)
				}
				if strings.HasSuffix(ch, "position") {
					if !moved && x.parent < 0 {
						t, moved = vec3{}, true // ルートの位置は OFFSET を含んでいることが多い
					}
					if x.parent < 0 {
						t[a] = v
					}
				} else {
					e := vec3{}
					e[a] = 1
					q = q.mul(axisAngle(e, radians(v)))
				}
			}
			rot[k], at[k] = q, t
			if x.parent >= 0 {
				at[k] = at[x.parent].add(rot[x.parent].dir(t))
				rot[k] = rot[x.parent].mul(q)
			}
			low = math.Min(low, toZ.dir(at[k])[2])
		}
		q := make([]quat, len(c.bones))
		for k, b := range c.bones {
			q[k] = toZ.mul(rot[bones[b]]).mul(toZ.inv()).unit()
		}
		c.turns, c.hips = append(c.turns, q), append(c.hips, toZ.dir(at[hips]))
	}
	start := c.hips[0]
	for f := range c.hips {
		h := c.hips[f]
		c.hips[f] = vec3{(h[0] - start[0]) / high, (h[1] - start[1]) / high, (h[2]-low)/high - 1}
	}
	return c, nil
}

func newModel(path string) *model {
	return &model{path: path, decoding: map[int]chan decoded{}, human: map[string]int{}, names: map[string]int{}, expr: map[string]expression{}, weights: map[string]float64{}}
}

// GLB を開き、JSON とバッファを読めるようにする
func openGLB(path string) (*model, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 20 || string(data[:4]) != "glTF" || binary.LittleEndian.Uint32(data[4:]) != 2 {
		return nil, errors.New(T("GLB 形式 (VRM / VRMA) のファイルではありません"))
	}
	m := newModel(path)
	var blob []byte
	for at := 12; at+8 <= len(data); {
		n, kind := int(binary.LittleEndian.Uint32(data[at:])), binary.LittleEndian.Uint32(data[at+4:])
		if at+8+n > len(data) {
			return nil, errors.New(T("ファイルが途中で切れています"))
		}
		if kind == 0x4E4F534A {
			m.js = data[at+8 : at+8+n]
		} else if kind == 0x004E4942 {
			blob = data[at+8 : at+8+n]
		}
		at += 8 + n
	}
	if err := json.Unmarshal(m.js, &m.j); err != nil {
		return nil, err
	}
	for _, e := range m.j.ExtensionsRequired {
		if e == "KHR_draco_mesh_compression" || e == "EXT_meshopt_compression" {
			return nil, errors.New(T("圧縮メッシュには対応していません: ") + e)
		}
	}
	if len(m.j.Buffers) > 1 || len(m.j.Buffers) == 1 && m.j.Buffers[0].Uri != "" {
		return nil, errors.New(T("外部バッファを参照するファイルには対応していません"))
	}
	for _, v := range m.j.BufferViews {
		m.views = append(m.views, blob[v.ByteOffset:v.ByteOffset+v.ByteLength:v.ByteOffset+v.ByteLength])
	}
	return m, nil
}
