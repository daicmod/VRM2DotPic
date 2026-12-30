package main

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func (s *session) do(script string) ([]any, error) {
	list, err := splitScript([]byte(script))
	if err != nil {
		return nil, err
	}
	return s.run(list)
}

func editing(t *testing.T, path string) (s *session, do func(string) []any) {
	s = &session{m: open(t, path)}
	return s, func(script string) []any {
		t.Helper()
		out, err := s.do(script)
		must(t, err)
		return out
	}
}

func TestMeshEdit(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		s, do := editing(t, path)
		original := vertices(s.m)
		// 体型もポーズも変えた状態で、見えている位置どおりに動く
		do(`[{"op":"body.heads","heads":4},{"op":"body.set","values":{"胸":0.5}},{"op":"pose.motion","motion":"walk","time":0.3}]`)
		before := vertices(s.m)
		hand := s.m.posOf("leftHand")
		at, _ := json.Marshal(hand)
		do(`{"op":"mesh.edit","select":{"sphere":{"center":` + string(at) + `,"radius":0.05,"hard":true}},"move":[0.01,0.02,0.03]}`)
		after, n := vertices(s.m), 0
		for i := range before {
			want := vec3{}
			d := before[i].sub(hand).len()
			if math.Abs(d-.05) < 1e-4 {
				continue
			}
			if d < .05 {
				want, n = vec3{.01, .02, .03}, n+1
			}
			if e := after[i].sub(before[i]).sub(want).len(); e > 2e-4 {
				t.Fatalf("頂点 %d が %.5f m ずれた", i, e)
			}
		}
		if n == 0 {
			t.Fatal("何も選ばれていない")
		}
		if d := apart(vertices(s.m), before); d < .03 {
			t.Error("動いていない", d)
		}
		// 保存しても同じ形になる
		p := s.m.getPose()
		b := resave(t, s.m)
		b.applyPose(p)
		for k, v := range s.m.weights {
			b.weights[k] = v
		}
		if d := apart(vertices(b), after); d > 1e-4 {
			t.Error("保存すると形が変わる", d)
		}
		// 取り消すと、体型もポーズも含めて戻る
		do(`{"op":"undo"}`)
		if d := apart(vertices(s.m), before); d > 1e-9 {
			t.Error("取り消せない", d)
		}
		do(`{"op":"undo"}`)
		if d := apart(vertices(s.m), original); d > 1e-9 {
			t.Error("始めに戻らない", d)
		}
	})
}

func TestMeshShapes(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		s, do := editing(t, path)
		size := func() (lo, hi vec3) {
			o := do(`{"op":"mesh.measure","select":{"bone":"head"}}`)[0].(obj)
			copy(lo[:], o["min"].([]float64))
			copy(hi[:], o["max"].([]float64))
			return
		}
		lo, hi := size()
		do(`{"op":"mesh.edit","select":{"bone":"head"},"scale":[1.5,1,1],"center":[0,0,1]}`)
		lo2, hi2 := size()
		if a, b := hi[0]-lo[0], hi2[0]-lo2[0]; math.Abs(b/a-1.5) > .02 {
			t.Error("横幅", a, b)
		}
		do(`{"op":"undo"}`)
		// 左右対称: 片側の指定で両側が同じだけ動く
		c := s.m.posOf("leftLowerLeg")
		at, _ := json.Marshal(c)
		before := vertices(s.m)
		do(`{"op":"mesh.edit","select":{"bone":"leftLowerLeg","sphere":{"center":` + string(at) + `,"radius":0.15}},"inflate":0.02,"mirror":true}`)
		var far [2]float64
		for i, v := range vertices(s.m) {
			k := b2i(v[0] > 0)
			far[k] = math.Max(far[k], v.sub(before[i]).len())
		}
		if far[0] < .01 || math.Abs(far[0]-far[1]) > .003 {
			t.Error("左右で違う", far)
		}
		do(`{"op":"mesh.edit","select":{"bone":"head"},"smooth":3}`)
		for _, g := range s.m.geoms {
			for i := 0; i < len(g.nrm); i += 3 {
				n := vec3{float64(g.nrm[i]), float64(g.nrm[i+1]), float64(g.nrm[i+2])}.len()
				if math.IsNaN(n) || math.IsNaN(float64(g.pos[i])) {
					t.Fatal("座標か法線が壊れた")
				}
			}
		}
	})
}

func TestScriptEdits(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		s, do := editing(t, path)
		dir := filepath.ToSlash(t.TempDir())
		name := s.m.exprNames[0]
		do(`[{"op":"face.set","expressions":{"` + name + `":1}},{"op":"expression.save","name":"新しい顔"},
			{"op":"material.set","material":0,"color":"#ff8000","visible":false},{"op":"meta.set","values":{"version":"9"}},
			{"op":"json.set","path":"asset/generator","value":"テスト"}]`)
		if s.m.expr["新しい顔"].binds == nil || !s.m.hidden[s.partsOf(0)[0]] || !s.dirty {
			t.Error("反映されていない")
		}
		do(`{"op":"save","path":"` + dir + `/a.vrm"}`)
		b := open(t, dir+"/a.vrm")
		if b.expr["新しい顔"].binds == nil || hexColor(b.materials[0].color[:]) != "#ff8000" || dig(b.doc, "asset", "generator") != "テスト" {
			t.Error("保存されていない")
		}
		if _, err := s.do(`{"op":"save","path":"` + dir + `/a.vrm"}`); err == nil {
			t.Error("黙って上書きした")
		}
		// 髪などの色は、テクスチャの色相を変えても元の画像を共用する材質に影響しない
		i := slices.IndexFunc(s.m.materials, func(x material) bool { return x.image >= 0 })
		do(`[{"op":"texture.adjust","material":` + string(rune('0'+i)) + `,"hue":90},{"op":"texture.export","material":` + string(rune('0'+i)) + `,"path":"` + dir + `/t.png"}]`)
		if _, err := os.Stat(dir + "/t.png"); err != nil {
			t.Error(err)
		}
		// 手は指定した場所に届く
		to := s.m.posOf("leftUpperArm").add(vec3{0, .3, 0})
		at, _ := json.Marshal(to)
		if o := do(`{"op":"pose.move","bone":"leftHand","to":` + string(at) + `}`)[0].(obj); o["missedBy"].(float64) > .01 {
			t.Error("手が届かない", o)
		}
		// どの一覧も JSON にできる
		for _, w := range strings.Fields("bones materials expressions morphs body motions nodes meta") {
			if _, err := json.Marshal(do(`{"op":"list","what":"` + w + `"}`)); err != nil {
				t.Error(w, err)
			}
		}
	})
}

func TestScriptErrorsChangeNothing(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		s, _ := editing(t, path)
		s.m.rebind() // 元のファイルと書式を揃えてから比べる
		m, before, js := s.m, vertices(s.m), string(s.m.js)
		for _, bad := range []string{
			`{"op":"なし"}`, `{"op":"body.set","value":{}}`, `{"op":"body.set","values":{"頭":99}}`, `{"op":"body.set","values":{"しっぽ":1}}`,
			`{"op":"mesh.edit","select":{},"move":[0,0,1]}`, `{"op":"mesh.edit","select":{"bone":"head"},"move":[0,1]}`, `{"op":"mesh.edit","select":{"bone":"head"}}`,
			`{"op":"mesh.edit","select":{"sphere":{"center":[9,9,9],"radius":0.1}},"move":[0,0,1]}`,
			`{"op":"material.set","material":"ない","color":"#ffffff"}`, `{"op":"material.set","material":0,"color":"red"}`,
			`{"op":"face.set","expressions":{"ない":1}}`, `{"op":"pose.rotate","bone":"tail","euler":[0,0,0]}`, `{"op":"pose.rotate","bone":"head"}`,
			`{"op":"json.set","path":"buffers","value":[]}`, `{"op":"json.set","path":"nodes","value":[]}`, `{"op":"json.set","path":"accessors","value":3}`,
			`{"op":"json.set","path":"nodes/0/children","value":[0]}`, `{"op":"json.set","path":"nodes/1/children","value":[2,2]}`, `{"op":"undo"}`, `{"op":"open","path":"ない.vrm"}`, `{"op":"json.get","path":"a/b"}`,
		} {
			// 前の変更も一緒に取り消される
			if _, err := s.do(`[{"op":"body.set","values":{"頭":1.5}},{"op":"mesh.edit","select":{"bone":"head"},"move":[0,0,0.1]},` + bad + `]`); err == nil {
				t.Error("エラーになるべき:", bad)
			}
			if s.m != m || s.dirty || len(s.undos) != 0 || string(s.m.js) != js {
				t.Fatal("変更が残った:", bad)
			}
		}
		if d := apart(vertices(s.m), before); d > 1e-9 {
			t.Error("形が変わった", d)
		}
		key := "extensions/VRM/meta/licenseName"
		if s.m.v1 {
			key = "extensions/VRMC_vrm/meta/licenseUrl"
		}
		if _, err := s.do(`{"op":"json.set","path":"` + key + `","value":"CC0"}`); err == nil {
			t.Error("ライセンスを書き換えられた")
		}
	})
}

// 頭を動かすと瞳も付いてくる (目は別のボーンなので、以前は置き去りになった)
func TestHeadEditMovesEyes(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		s, do := editing(t, path)
		eye := func(b string) vec3 {
			var c vec3
			copy(c[:], do(`{"op":"mesh.measure","select":{"bone":"` + b + `"}}`)[0].(obj)["center"].([]float64))
			return c
		}
		l, r := eye("leftEye"), eye("rightEye")
		do(`{"op":"mesh.edit","select":{"bone":"head"},"move":[0,0.03,0.03]}`)
		for b, was := range map[string]vec3{"leftEye": l, "rightEye": r} {
			if d := eye(b).sub(was).sub(vec3{0, .03, .03}).len(); d > 3e-4 {
				t.Error(b, "が頭と一緒に動かない", d)
			}
		}
		do(`{"op":"undo"}`)
		// 目だけを選んだときは、反対の目も頭も動かさない
		head := s.m.posOf("head")
		do(`{"op":"mesh.edit","select":{"bone":"leftEye"},"move":[0,0,0.01]}`)
		if eye("rightEye") != r || s.m.posOf("head") != head {
			t.Error("左目以外も動いた")
		}
	})
}

// 1 行にまとめても、未保存の印と取り消しの記録は 1 つずつ実行したときと同じになる
func TestScriptBookkeeping(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		dir := filepath.ToSlash(t.TempDir())
		src, _ := json.Marshal(path)
		opening := `{"op":"open","path":` + string(src) + `}`
		s := &session{}
		do := func(script string) {
			t.Helper()
			_, err := s.do(script)
			must(t, err)
		}
		state := func(name string, dirty bool, undos int) {
			t.Helper()
			if s.dirty != dirty || len(s.undos) != undos {
				t.Errorf("%s: 未保存 %v 取り消し %d", name, s.dirty, len(s.undos))
			}
		}
		// 開いてすぐ編集
		do(`[` + opening + `,{"op":"body.set","values":{"頭":1.5}}]`)
		state("開く+編集", true, 1)
		if _, err := s.do(opening); err == nil {
			t.Error("未保存の変更を黙って捨てた")
		}
		// 編集して保存、そのあとの編集
		do(`[{"op":"body.set","values":{"頭":1.4}},{"op":"save","path":"` + dir + `/a.vrm"}]`)
		state("編集+保存", false, 2)
		do(`[{"op":"save","path":"` + dir + `/b.vrm"},{"op":"body.set","values":{"頭":1.3}}]`)
		state("保存+編集", true, 3)
		// 同じ行で編集してから開くのも、捨てることになる
		m := s.m
		if _, err := s.do(`[{"op":"save","path":"` + dir + `/c.vrm"},{"op":"body.reset"},` + opening + `]`); err == nil || s.m != m {
			t.Error("同じ行の編集を黙って捨てた")
		}
		state("失敗したあと", true, 3)
		// 別のモデルを開いて編集したら、取り消しはそのモデルの中で行う
		do(`[{"op":"open","path":"` + dir + `/a.vrm","discard":true},{"op":"body.set","values":{"頭":1.2}}]`)
		state("別のモデル", true, 1)
		do(`{"op":"undo"}`)
		if s.m.path != dir+"/a.vrm" || s.m.bodyValue("頭") != 1 {
			t.Error("前のモデルに戻った", s.m.path, s.m.bodyValue("頭"))
		}
		do(`[{"op":"open","path":"` + dir + `/b.vrm","discard":true},{"op":"info"}]`)
		state("開くだけ", false, 0)
	})
}

// 保存すると開けなくなる JSON は受け付けない
func TestJSONSetRefs(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		s, do := editing(t, path)
		if x := brokenRefs(s.m.doc, s.m.views); x != nil {
			t.Fatal("正しいモデルなのに:", x)
		}
		bad := []string{`"textures/0/source","value":999`, `"textures/0/source","value":-1`, `"images/0/bufferView","value":9999`, `"images/0/bufferView","value":` + s.plainView(t),
			`"textures/-","value":{"source":999}`, `"materials/0/pbrMetallicRoughness/baseColorTexture/index","value":999`, `"images","value":[]`}
		if !s.m.v1 {
			bad = append(bad, `"extensions/VRM/materialProperties/0/textureProperties/_MainTex","value":999`, `"extensions/VRM/secondaryAnimation/boneGroups/0/bones/0","value":9999`)
		}
		for _, x := range bad {
			if _, err := s.do(`{"op":"json.set","path":` + x + `}`); err == nil {
				t.Error("エラーになるべき:", x)
			}
		}
		if s.dirty || len(s.undos) != 0 {
			t.Error("変更が残った")
		}
		do(`{"op":"json.set","path":"textures/0/source","value":1}`)
		resave(t, s.m)
		// もとから不備のあるモデルでも、ほかの場所は直せる
		digObj(s.m.doc, "textures", 0)["sampler"] = json.Number("999")
		s.m.js = writeDoc(s.m.doc)
		do(`{"op":"json.set","path":"asset/generator","value":"x"}`)
	})
}

// 画像ではない bufferView の番号
func (s *session) plainView(t *testing.T) string {
	b, err := json.Marshal(s.m.j.Accessors[0].BufferView)
	must(t, err)
	return string(b)
}

// 極端な数は、空の返事や壊れたモデルにせずエラーにする
func TestHugeNumbers(t *testing.T) {
	both(t, func(t *testing.T, path string) {
		s, _ := editing(t, path)
		for _, bad := range []string{`"pose.move","bone":"leftHand","to":[1e200,0,0]`, `"pose.move","bone":"leftHand","by":[0,-1e30,0]`, `"pose.rotate","bone":"head","axis":[0,0,1],"deg":1e300`,
			`"pose.rotate","bone":"head","euler":[1e300,0,0]`, `"mesh.edit","select":{"bone":"head"},"move":[1e30,0,0]`, `"mesh.edit","select":{"bone":"head"},"inflate":1e30`} {
			if _, err := s.do(`{"op":` + bad + `}`); err == nil {
				t.Error("エラーになるべき:", bad)
			}
		}
		if s.dirty {
			t.Error("変更が残った")
		}
		// JSON にできない結果は、どの命令でもエラーになる
		inf := command{"x", kindView, "", func(*session, []byte) (any, error) { return obj{"v": math.Inf(1)}, nil }}
		if _, err := s.call(inf, nil); err == nil {
			t.Error("表せない結果を返した")
		}
	})
}

func TestScriptFile(t *testing.T) {
	if _, err := os.Stat(sample); err != nil {
		t.Skip("見本モデルがありません")
	}
	t.Parallel()
	d := t.TempDir()
	good, bad, dst := filepath.Join(d, "a.json"), filepath.Join(d, "b.json"), filepath.Join(d, "o.vrm")
	os.WriteFile(good, []byte("\ufeff{\"op\":\"body.heads\",\"heads\":3}\n[{\"op\":\"info\"}]"), 0o644)
	os.WriteFile(bad, []byte(`[{"op":"body.heads","heads":3},{"op":"x"}]`), 0o644)
	var out bytes.Buffer
	if err := runScript([]string{sample, bad, dst}, nil, &out); err == nil {
		t.Error("エラーになるべき")
	}
	if _, err := os.Stat(dst); err == nil {
		t.Error("失敗したのに保存した")
	}
	must(t, runScript([]string{sample, good, dst}, nil, &out))
	if h, _ := open(t, dst).proportion(); math.Abs(h-3) > .1 {
		t.Error("頭身", h)
	}
	if err := runScript([]string{sample, good, sample}, nil, &out); err == nil {
		t.Error("入力を上書きした")
	}
	// 標準入力は、失敗しても次の行へ進む
	out.Reset()
	must(t, runScript([]string{sample, "-"}, strings.NewReader("{\"op\":\"x\"}\n{\"op\":\"info\"}"), &out))
	if s := strings.Split(strings.TrimSpace(out.String()), "\n"); len(s) != 3 || !strings.Contains(s[1], `"ok":false`) || !strings.Contains(s[2], `"ok":true`) {
		t.Error(out.String())
	}
}

// 台本から作ったシートは、コマンドで作ったものと同じになり、モデルは変わらない
func TestSprite(t *testing.T) {
	if _, err := os.Stat(sample); err != nil {
		t.Skip("見本モデルがありません")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := filepath.ToSlash(t.TempDir())
	s, do := &session{}, func(string) []any { return nil }
	do = func(script string) []any {
		t.Helper()
		out, err := s.do(script)
		must(t, err)
		return out
	}
	look := func() []byte { return do(`{"op":"render","size":[64,96]}`)[0].(picture).png }
	do(`[{"op":"open","path":"` + sample + `"},{"op":"pose.motion","motion":"wave","time":0.3},{"op":"face.set","expressions":{"Joy":1}},{"op":"save","path":"` + dir + `/a.vrm"}]`)
	before, shape := look(), vertices(s.m)
	o := do(`{"op":"sprite","out":"` + dir + `/a","motions":["walk","jump"],"variants":["chibi"],"sizes":[48,32],"dirs":4,"frames":2,"gif":true,"json":true,"preview":"` + dir + `/p.gif"}`)[0].(pictures)
	if apart(vertices(s.m), shape) > 1e-9 || !bytes.Equal(look(), before) || s.dirty || len(s.undos) != 1 {
		t.Error("モデルか記録が変わった")
	}
	if n := len(o.info["sheets"].([]obj)); n != 4 || len(o.pngs) != 2 {
		t.Error("枚数", n, len(o.pngs))
	}
	for _, x := range o.info["sheets"].([]obj) {
		for _, f := range x["files"].([]string) {
			if _, err := os.Stat(f); err != nil {
				t.Error(err)
			}
		}
	}
	x := readGIF(t, dir+"/p.gif")
	if sum := x.Delay[0] + x.Delay[1] + x.Delay[2] + x.Delay[3]; len(x.Image) != 4 || x.Config.Width != 64*4*2 || x.Config.Height != 64*2 || sum != 200 {
		t.Error("確認用の GIF", len(x.Image), x.Config.Width, x.Config.Height, x.Delay)
	}
	// 同じ顔でコマンドから作ったものと比べる
	a, err := parse([]string{dir + "/a.vrm", dir + "/b", "--motion", "walk", "jump", "--variants", "chibi", "--sizes", "32", "48", "--dirs", "4", "--frames", "2", "--expr", "Joy=1"})
	must(t, err)
	r, err := newRenderer()
	must(t, err)
	wait, err := one(r, load(a.inputs[0], func(string) {}), a, a.out, func(string) {})
	must(t, err)
	files, err := wait()
	must(t, err)
	for _, f := range files {
		p, err := os.ReadFile(f.path)
		must(t, err)
		if q, err := os.ReadFile(filepath.Join(dir, "a", filepath.Base(f.path))); err != nil || !bytes.Equal(p, q) {
			t.Error("コマンドと違う", f.path, err)
		}
	}
	// 上書きと指定の間違いは、何も書かずに断る
	for _, bad := range []string{`"out":"` + dir + `/a","variants":["chibi"],"sizes":[48]`, `"preview":"` + dir + `/p.gif"`, `"preview":"` + dir + `/p.png"`, `"gif":true`, `"out":"` + dir + `/a.vrm"`,
		`"preset":"x"`, `"motions":["x"]`, `"motions":["walk","walk"]`, `"variants":["big"]`, `"sizes":[5]`, `"sizes":[]`, `"sizes":48`, `"cell":[48]`, `"dirs":3000`, `"dirs":["down","down"]`, `"colors":2`, `"frames":1`, `"gifScale":9`, `"size":48`} {
		if _, err := s.do(`{"op":"sprite",` + bad + `}`); err == nil {
			t.Error("エラーになるべき:", bad)
		}
	}
	do(`{"op":"sprite","out":"` + dir + `/a","variants":["chibi"],"sizes":[48],"overwrite":true}`)
	// プリセットより、書いた指定を優先する
	var p spriteParams
	must(t, json.Unmarshal([]byte(`{"dirs":["up","左",22.5],"preset":"rpgmaker","sizes":[64,64]}`), &p))
	if !slices.Equal(p.Dirs, []float64{180, 270, 22.5}) || p.Prefix != "$" || p.Idle != "middle" || p.Cell != [2]int{} || !slices.Equal(p.Sizes, []int{64}) {
		t.Error("プリセット", p)
	}
	if o := do(`{"op":"sprite","motions":["walk","run","jump","wave","idle","bow","cheer"],"variants":["chibi"],"frames":2,"joined":true}`)[0].(pictures); len(o.pngs) != 1 || o.info["cropped"] == nil {
		t.Error("大きなシートの画像がない", o.info)
	}
	for _, x := range presets {
		if o := do(`{"op":"sprite","preset":"` + x.id + `","variants":["normal"],"pose":true,"preview":"` + dir + `/` + x.id + `.gif"}`)[0].(pictures); len(o.pngs) != 1 {
			t.Error(x.id, "画像がない")
		}
		readGIF(t, dir+"/"+x.id+".gif")
	}
}

func TestMCP(t *testing.T) {
	if _, err := os.Stat(sample); err != nil {
		t.Skip("見本モデルがありません")
	}
	runtime.LockOSThread()
	var out bytes.Buffer
	in := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"vrm_edit","arguments":{"commands":[{"op":"pose.reset"}]}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"vrm_open","arguments":{"path":"` + sample + `"}}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"vrm_edit","arguments":{"commands":[{"op":"save","path":"x.vrm"}]}}}
{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"vrm_edit","arguments":{"commands":[{"op":"mesh.edit","select":{"bone":"head"},"scale":[1.3,1.3,1.3]}]}}}
{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"vrm_render","arguments":{"az":[0,90],"size":[64,96]}}}
{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"vrm_sprite","arguments":{"motions":["walk"],"sizes":[32],"dirs":1}}}
{"jsonrpc":"2.0","id":"八","method":"ない"}
こわれた行
`
	must(t, runMCP(strings.NewReader(in), &out))
	var got []obj
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		o := obj{}
		must(t, json.Unmarshal([]byte(l), &o))
		got = append(got, o)
	}
	if len(got) != 10 {
		t.Fatalf("返事が %d 個", len(got))
	}
	if dig(got[0], "result", "protocolVersion") != "2025-03-26" || len(digList(got[1], "result", "tools")) != 7 {
		t.Error("初期化か一覧がおかしい")
	}
	for i, bad := range map[int]bool{2: true, 3: false, 4: true, 5: false, 6: false, 7: false} {
		if (dig(got[i], "result", "isError") == true) != bad {
			t.Error(i, got[i])
		}
	}
	if dig(got[6], "result", "content", 1, "type") != "image" || dig(got[8], "id") != "八" || dig(got[8], "error") == nil || dig(got[9], "error", "code") != -32700. ||
		len(digList(got[7], "result", "content")) != 3 {
		t.Error("画像かエラーがおかしい")
	}
}
