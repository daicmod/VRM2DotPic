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
	if len(got) != 9 {
		t.Fatalf("返事が %d 個", len(got))
	}
	if dig(got[0], "result", "protocolVersion") != "2025-03-26" || len(digList(got[1], "result", "tools")) != 6 {
		t.Error("初期化か一覧がおかしい")
	}
	for i, bad := range map[int]bool{2: true, 3: false, 4: true, 5: false, 6: false} {
		if (dig(got[i], "result", "isError") == true) != bad {
			t.Error(i, got[i])
		}
	}
	if dig(got[6], "result", "content", 1, "type") != "image" || dig(got[7], "id") != "八" || dig(got[7], "error") == nil || dig(got[8], "error", "code") != -32700. {
		t.Error("画像かエラーがおかしい")
	}
}
