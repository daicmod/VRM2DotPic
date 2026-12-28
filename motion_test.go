package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const seconds = 1.

// 骨の「T ポーズからの回転」を元に、確認用の動きを付ける
func testMove(m *model, t float64) {
	setPose(m, 1, walk, t, nil)
	m.rotate("leftUpperArm", Z, 25)
	m.rotate("head", Z, 30*math.Sin(t*6))
	m.move("hips", vec3{0, t * .5, .1 * t})
}

// 0.x のモデルの骨格と testMove を BVH にする。zup なら Z が上、+X が正面の座標で書く
func writeBVH(m *model, frames int, zup bool) string {
	name := map[string]string{"hips": "mixamorig:Hips", "spine": "Spine", "chest": "Spine1", "upperChest": "Spine2", "neck": "Neck", "head": "Head",
		"Shoulder": "Shoulder", "UpperArm": "Arm", "LowerArm": "ForeArm", "Hand": "Hand", "UpperLeg": "UpLeg", "LowerLeg": "Leg", "Foot": "Foot", "Toes": "ToeBase"}
	bone := map[int]string{}
	for b, i := range m.human {
		if isFinger(b) || strings.HasSuffix(b, "Eye") {
			continue
		}
		if n, ok := name[b]; ok {
			bone[i] = n
		} else if n, ok := name[strings.TrimPrefix(b, "left")]; ok {
			bone[i] = "Left" + n
		} else if n, ok := name[strings.TrimPrefix(b, "right")]; ok {
			bone[i] = "Right" + n
		}
	}
	turn := mat4{{-1}, {0, 0, 1}, {0, 1}, {0, 0, 0, 1}} // Z-up・+Y 正面 -> Y-up・+Z 正面
	if zup {
		turn = mat4{{0, 1}, {-1}, {0, 0, 1}, {0, 0, 0, 1}}
	}
	spin, _ := decompose(turn)
	var order []int
	var head strings.Builder
	const cm = 100
	m.reset()
	at := map[int]vec3{}
	for i := range m.parent {
		at[i] = turn.dir(m.nodeAt(i)).scale(cm)
	}
	var walkTree func(i, up int)
	walkTree = func(i, up int) {
		if n, ok := bone[i]; ok {
			kind, ch, from := "JOINT", "CHANNELS 3 Zrotation Xrotation Yrotation", at[up]
			if up < 0 {
				kind, ch, from = "ROOT", "CHANNELS 6 Xposition Yposition Zposition Zrotation Xrotation Yrotation", vec3{}
			}
			d := at[i].sub(from)
			fmt.Fprintf(&head, "%s %s\n{\nOFFSET %f %f %f\n%s\n", kind, n, d[0], d[1], d[2], ch)
			order = append(order, i)
			n0 := len(order)
			for _, c := range m.j.Nodes[i].Children {
				walkTree(c, i)
			}
			if len(order) == n0 {
				head.WriteString("End Site\n{\nOFFSET 0 1 0\n}\n")
			}
			head.WriteString("}\n")
			return
		}
		for _, c := range m.j.Nodes[i].Children {
			walkTree(c, up)
		}
	}
	walkTree(m.human["hips"], -1)
	out := "HIERARCHY\n" + head.String() + fmt.Sprintf("MOTION\nFrames: %d\nFrame Time: %f\n", frames, seconds/float64(frames-1))
	toZ, _ := decompose(m.toZ)
	for f := 0; f < frames; f++ {
		testMove(m, float64(f)/float64(frames-1))
		world := map[int]quat{-1: {0, 0, 0, 1}}
		full := make([]quat, len(m.parent))
		rest := make([]quat, len(m.parent))
		for _, i := range m.order {
			full[i], rest[i] = m.q[i], m.restQ[i]
			if p := m.parent[i]; p >= 0 {
				full[i], rest[i] = full[p].mul(m.q[i]), rest[p].mul(m.restQ[i])
			}
			c := spin.mul(toZ)
			world[i] = c.mul(full[i].mul(rest[i].inv())).mul(c.inv())
		}
		up := func(i int) int {
			for i = m.parent[i]; i >= 0; i = m.parent[i] {
				if _, ok := bone[i]; ok {
					return i
				}
			}
			return -1
		}
		for _, i := range order {
			if up(i) < 0 {
				p := turn.dir(m.nodeAt(i)).scale(cm)
				out += fmt.Sprintf("%f %f %f ", p[0], p[1], p[2])
			}
			r := trs(vec3{}, world[up(i)].inv().mul(world[i]), vec3{1, 1, 1}) // R = Rz Rx Ry
			x := math.Asin(clamp(r[2][1], -1, 1))
			z, y := math.Atan2(-r[0][1], r[1][1]), math.Atan2(-r[2][0], r[2][2])
			out += fmt.Sprintf("%f %f %f ", z*180/math.Pi, x*180/math.Pi, y*180/math.Pi)
		}
		out += "\n"
	}
	m.reset()
	return out
}

// モデルの骨格と testMove を VRM アニメーションにする
func writeVRMA(t *testing.T, m *model, frames int, dst string) {
	w := &writer{doc: obj{"asset": obj{"version": "2.0"}}}
	human, nodes := obj{}, []any{}
	floats := func(v []float32, kind string, n int) int {
		b := []byte{}
		for _, x := range v {
			u := math.Float32bits(x)
			b = append(b, byte(u), byte(u>>8), byte(u>>16), byte(u>>24))
		}
		acc := digList(w.doc, "accessors")
		w.doc["accessors"] = append(acc, obj{"bufferView": w.addView(b), "componentType": 5126, "count": n, "type": kind})
		return len(acc)
	}
	flip := !m.v1 // VRM アニメーションは +Z が正面
	pos := func(v vec3) vec3 {
		if flip {
			return vec3{-v[0], v[1], -v[2]}
		}
		return v
	}
	rot := func(q quat) quat {
		if flip {
			return quat{-q[0], q[1], -q[2], q[3]}
		}
		return q
	}
	for i := range m.parent {
		p, q := pos(m.restT[i]), rot(m.restQ[i])
		n := obj{"name": fmt.Sprint(i), "translation": list(p[:]...), "rotation": list(q[:]...)}
		if c := m.j.Nodes[i].Children; len(c) > 0 {
			n["children"] = c
		}
		nodes = append(nodes, n)
	}
	face := len(nodes)
	w.doc["nodes"] = append(nodes, obj{"name": "happy"})
	for b, i := range m.human {
		human[b] = obj{"node": i}
	}
	var at []float32
	turns, moves, joy := map[int][]float32{}, []float32{}, []float32{}
	for f := 0; f < frames; f++ {
		x := float64(f) / float64(frames-1)
		at = append(at, float32(x*seconds))
		testMove(m, x)
		for _, i := range m.human {
			for _, v := range rot(m.q[i]) {
				turns[i] = append(turns[i], float32(v))
			}
		}
		for _, v := range pos(m.t[m.human["hips"]]) {
			moves = append(moves, float32(v))
		}
		joy = append(joy, float32(x), 0, 0)
	}
	in := floats(at, "SCALAR", frames)
	samplers, channels := []any{}, []any{}
	add := func(node int, path string, out int) {
		channels = append(channels, obj{"sampler": len(samplers), "target": obj{"node": node, "path": path}})
		samplers = append(samplers, obj{"input": in, "output": out, "interpolation": "LINEAR"})
	}
	for i, v := range turns {
		add(i, "rotation", floats(v, "VEC4", frames))
	}
	add(m.human["hips"], "translation", floats(moves, "VEC3", frames))
	add(face, "translation", floats(joy, "VEC3", frames))
	w.doc["animations"] = []any{obj{"samplers": samplers, "channels": channels}}
	w.doc["extensions"] = obj{"VRMC_vrm_animation": obj{"specVersion": "1.0", "humanoid": obj{"humanBones": human},
		"expressions": obj{"preset": obj{"happy": obj{"node": face}}}}}
	must(t, w.write(dst))
	m.reset()
}

var checked = []string{"hips", "head", "leftUpperArm", "leftLowerArm", "leftHand", "rightHand", "leftLowerLeg", "rightFoot", "leftFoot", "leftToes"}

func places(m *model) (v []vec3) {
	for _, b := range checked {
		v = append(v, m.posOf(b))
	}
	return
}

func TestMotionFiles(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		src, m := open(t, sample), open(t, path)
		dir := t.TempDir()
		const frames = 31
		files := []string{"a.bvh", "z.bvh", "a.vrma"}
		must(t, os.WriteFile(filepath.Join(dir, files[0]), []byte(writeBVH(src, frames, false)), 0o644))
		must(t, os.WriteFile(filepath.Join(dir, files[1]), []byte(writeBVH(src, frames, true)), 0o644))
		writeVRMA(t, m, frames, filepath.Join(dir, files[2]))
		for _, f := range files {
			mo, err := loadMotion(filepath.Join(dir, f))
			must(t, err)
			mo.travel = true
			if mo.id != f[:1] || math.Abs(mo.seconds-seconds) > 1e-3 || len(mo.clip.turns) != frames {
				t.Error(f, mo.id, mo.seconds, len(mo.clip.turns))
			}
			testMove(m, 0)
			start := m.posOf("hips")
			m.reset()
			start = start.sub(m.posOf("hips"))
			for _, x := range []float64{0, .3, .7, 1} {
				testMove(m, x)
				want := places(m)
				setPose(m, 1, mo, x, nil)
				// BVH は最初の位置と床の高さを基準にするので、腰の位置を合わせて比べる
				got := places(m)
				shift := want[0].sub(got[0])
				if d := got[0].sub(places0(want, start)); f != "a.vrma" && math.Hypot(d[0], d[1]) > .002 {
					t.Error(f, x, "腰の移動", d)
				} else if f == "a.vrma" && shift.len() > .002 {
					t.Error(f, x, "腰の移動", shift)
				}
				for i := range got {
					if d := got[i].add(shift).sub(want[i]).len(); d > .003 {
						t.Error(f, x, checked[i], "が", d, "m ずれた")
					}
				}
				if f == "a.vrma" && math.Abs(m.overlay["Joy"]-x) > .01 {
					t.Error("表情", m.overlay)
				}
			}
			// 頭身を変えても、足が床に埋まったり大きく浮いたりしない
			m.setBodies(m.balanceFor(2.5))
			setPose(m, 1, mo, 0, nil)
			if z := math.Min(m.posOf("leftToes")[2], m.posOf("rightToes")[2]); z < -.03 || z > .06 {
				t.Error(f, "ちび体型での足の高さ", z)
			}
			m.setBodies(balance(0))
		}
	})
}

func places0(want []vec3, start vec3) vec3 { return want[0].sub(vec3{start[0], start[1], 0}) }

func TestBrokenMotionFiles(t *testing.T) {
	d := t.TempDir()
	good := "HIERARCHY\nROOT Hips\n{\nOFFSET 0 0 0\nCHANNELS 3 Xrotation Yrotation Zrotation\n}\nMOTION\nFrames: 1\nFrame Time: 0.1\n0 0 0\n"
	for name, s := range map[string]string{"empty.bvh": "", "text.bvh": "hello", "cut.bvh": good[:60], "nolegs.bvh": good, "few.bvh": strings.Replace(good, "Frames: 1", "Frames: 99999999999", 1),
		"a.vrma": "glTF", "b.vrma": "", "c.txt": "x"} {
		p := filepath.Join(d, name)
		os.WriteFile(p, []byte(s), 0o644)
		if _, err := loadMotion(p); err == nil {
			t.Error("エラーになるべき:", name)
		}
	}
	if _, err := loadMotion(sample); err == nil {
		t.Error("VRM はモーションではない")
	}
}

func TestMotionNames(t *testing.T) {
	for _, c := range [][]string{
		{"Hips", "Chest", "LeftCollar", "LeftShoulder", "LeftElbow", "LeftWrist", "LeftHip", "LeftKnee", "LeftAnkle"},
		{"hip", "abdomen", "lCollar", "lShldr", "lForeArm", "lHand", "lThigh", "lShin", "lFoot"},
		{"Bip01_Pelvis", "Bip01_Spine", "Bip01_L_Clavicle", "Bip01_L_UpperArm", "Bip01_L_Forearm", "Bip01_L_Hand", "Bip01_L_Thigh", "Bip01_L_Calf", "Bip01_L_Foot"},
		{"J_Bip_C_Hips", "x", "J_Bip_L_Shoulder", "J_Bip_L_UpperArm", "J_Bip_L_LowerArm", "J_Bip_L_Hand", "J_Bip_L_UpperLeg", "J_Bip_L_LowerLeg", "J_Bip_L_Foot"},
	} {
		got := bvhBones(c)
		for i, b := range []string{"hips", "", "leftShoulder", "leftUpperArm", "leftLowerArm", "leftHand", "leftUpperLeg", "leftLowerLeg", "leftFoot"} {
			if k, ok := got[b]; b != "" && (!ok || k != i) {
				t.Error(c[0], b, k, ok)
			}
		}
	}
}
