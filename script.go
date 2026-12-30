package main

// 台本 (JSON の命令) でモデルを編集する。vrmdot script と vrmdot mcp が共用する

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

// 命令の種類
const (
	kindView = iota // 見るだけ
	kindEdit        // モデルを変える。取り消せる
	kindFile        // モデルは変えずにファイルを書く
	kindBase        // 開く・保存・取り消し・描画
)

type command struct {
	name string
	kind int
	doc  string
	run  func(s *session, params []byte) (any, error)
}

var commands []command

// 引数を T に読む命令を足す。綴りの間違いに気付けるよう、知らない項目はエラーにする
func add[P any](name string, kind int, doc string, f func(s *session, p *P) (any, error)) {
	commands = append(commands, command{name, kind, doc, func(s *session, params []byte) (any, error) {
		p := new(P)
		d := json.NewDecoder(bytes.NewReader(params))
		d.DisallowUnknownFields()
		if err := d.Decode(p); err != nil {
			return nil, fmt.Errorf(T("引数が正しくありません: %w"), err)
		}
		return f(s, p)
	}})
}

func findCommand(name string) (command, error) {
	var names []string
	for _, c := range commands {
		if c.name == name {
			return c, nil
		}
		names = append(names, c.name)
	}
	return command{}, fmt.Errorf(T("op がありません: %q (使えるもの: %s)"), name, strings.Join(names, " "))
}

// 命令の一覧。kinds を省略すると全部
func commandHelp(kinds ...int) string {
	var b strings.Builder
	for _, c := range commands {
		if len(kinds) == 0 || slices.Contains(kinds, c.kind) {
			fmt.Fprintf(&b, "%s %s\n", c.name, c.help())
		}
	}
	return b.String()
}

const scriptRules = `座標はメートル。原点は足元、+X = キャラの右手側、+Y = キャラの正面、+Z = 上。角度は度、色は "#rrggbb"。
material は番号か名前。名前は一部でもよく、当てはまる材質すべてが対象になる。
ポーズと、登録していない表情は VRM に保存されない (体型・頂点・色などは保存される)。`

// ---- 作業中の状態 ----

type session struct {
	m     *model
	r     *renderer // 描画するときに用意する
	dirty bool
	undos []checkpoint
}

// 頂点などを変えるとモデルごと作り直すので、元のモデルも一緒に覚えておく
type checkpoint struct {
	m *model
	s *snapshot
}

const maxUndo = 50

func (s *session) checkpoint() (c checkpoint) {
	if s.m != nil {
		c = checkpoint{s.m, s.m.snapshot()}
	}
	return
}

func (s *session) rollback(c checkpoint) {
	if s.m = c.m; c.m != nil {
		c.m.restore(c.s)
	}
}

// 命令を順に実行する。途中で失敗したら、モデルを始めの状態に戻す。
// 途中で別のモデルを開いたら、取り消しで戻る先はそのモデルを開いた直後になる
func (s *session) run(list []json.RawMessage, kinds ...int) (out []any, err error) {
	before, was := s.checkpoint(), *s
	fail := func(i int, name string, err error) ([]any, error) {
		s.dirty, s.undos = was.dirty, was.undos
		s.rollback(before)
		if len(list) > 1 {
			return nil, fmt.Errorf(T("%d 番目の %s: %w (モデルへの変更はすべて取り消しました)"), i+1, name, err)
		}
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	start, edited := before, false
	for i, raw := range list {
		var p map[string]json.RawMessage
		if err := json.Unmarshal(raw, &p); err != nil {
			return fail(i, T("命令"), err)
		}
		var name string
		json.Unmarshal(p["op"], &name)
		delete(p, "op")
		c, err := findCommand(name)
		if err != nil {
			return fail(i, T("命令"), err)
		}
		if len(kinds) > 0 && !slices.Contains(kinds, c.kind) {
			return fail(i, name, errors.New(T("このツールでは使えない命令です")))
		}
		params, _ := json.Marshal(p)
		result, err := s.call(c, params)
		if err != nil {
			return fail(i, name, err)
		}
		if c.name == "open" {
			start, edited = s.checkpoint(), false
		} else if c.kind == kindEdit {
			s.dirty, edited = true, true
		}
		out = append(out, result)
	}
	if edited {
		s.undos = append(slices.Clone(s.undos), start)
		if len(s.undos) > maxUndo {
			s.undos = s.undos[1:]
		}
	}
	return out, nil
}

func (s *session) call(c command, params []byte) (out any, err error) {
	defer func() {
		if e := recover(); e != nil {
			out, err = nil, fmt.Errorf(T("処理できませんでした: %v"), e)
		}
	}()
	if s.m == nil && c.name != "open" {
		return nil, errors.New(T("先に open で VRM を開いてください"))
	}
	if out, err = c.run(s, params); err == nil {
		if _, e := json.Marshal(out); e != nil { // 桁あふれなど。空の返事にしない
			return nil, fmt.Errorf(T("結果を表せません: %w"), e)
		}
	}
	return
}

// JSON と views からモデルを作り直す。体型・表情・ポーズなどは引き継ぐ
func (s *session) rebuild(doc obj, views [][]byte) error {
	old := s.m
	m := newModel(old.path)
	m.js, m.views = writeDoc(doc), views
	if err := json.Unmarshal(m.js, &m.j); err != nil {
		return err
	}
	if err := m.checkTree(); err != nil { // 循環していると読み込みが終わらない
		return err
	}
	if err := m.readAll(); err != nil {
		return err
	}
	for _, b := range []string{"hips", "head"} {
		if _, ok := m.human[b]; !ok {
			return errors.New(T("必須のボーンがありません: ") + b)
		}
	}
	if err := m.openForEdit(); err != nil {
		return err
	}
	_, a := old.meta()
	_, b := m.meta()
	if !slices.Equal(a, b) {
		return errors.New(T("ライセンスの項目は変更できません"))
	}
	p := old.getPose()
	now := old.snapshot()
	m.images, m.raw, m.hidden, m.body = now.images, now.raw, now.hidden, now.body
	for k, v := range now.weights {
		if _, ok := m.expr[k]; ok {
			m.weights[k] = v
		}
	}
	m.reshape()
	m.applyPose(p)
	s.m = m
	return nil
}

// 骨の親子関係が木になっているか
func (m *model) checkTree() error {
	n := len(m.j.Nodes)
	child := make([]bool, n)
	for i, x := range m.j.Nodes {
		for _, c := range x.Children {
			if c < 0 || c >= n || child[c] {
				return fmt.Errorf(T("nodes/%d の children が正しくありません: %d"), i, c)
			}
			child[c] = true
		}
	}
	var list []int
	for i, c := range child {
		if !c {
			list = append(list, i)
		}
	}
	for i := 0; i < len(list); i++ {
		list = append(list, m.j.Nodes[list[i]].Children...)
	}
	if len(list) != n {
		return errors.New(T("nodes の親子関係が循環しています"))
	}
	return nil
}

// ---- 引数 ----

type none struct{}

// 長さの違う配列を黙って受け付けないための vec3
type triple vec3

const maxNumber = 1e6 // 座標や角度として受け付ける大きさ

func (v *triple) UnmarshalJSON(b []byte) error {
	var a []float64
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	if len(a) != 3 {
		return fmt.Errorf(T("[x, y, z] の 3 つの数で指定してください: %s"), b)
	}
	for _, x := range a {
		if math.Abs(x) > maxNumber {
			return fmt.Errorf(T("数が大きすぎます (%g まで): %s"), maxNumber, b)
		}
	}
	copy(v[:], a)
	return nil
}

func (v *triple) or(d vec3) vec3 {
	if v == nil {
		return d
	}
	return vec3(*v)
}

func inRange(name string, v, lo, hi float64) error {
	if v < lo || v > hi {
		return fmt.Errorf(T("%s は %g〜%g にしてください: %g"), name, lo, hi, v)
	}
	return nil
}

func parseColor(s string) (c [3]float64, err error) {
	n, err := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	if err != nil || len(s) != 7 || s[0] != '#' {
		return c, errors.New(T(`色は "#rrggbb" で指定してください: `) + s)
	}
	return [3]float64{float64(n>>16) / 255, float64(n>>8&255) / 255, float64(n&255) / 255}, nil
}

func hexColor(linear []float64) string {
	return fmt.Sprintf("#%06x", uint32(rgbColor(srgb3(linear))>>8))
}

func short(v float64) float64 { return math.Round(v*1e4) / 1e4 }
func shorts(v vec3) []float64 { return []float64{short(v[0]), short(v[1]), short(v[2])} }

// 書き出し先を確かめる
func writable(path string, overwrite bool, ext ...string) error {
	if !slices.Contains(ext, strings.ToLower(filepath.Ext(path))) {
		return fmt.Errorf(T("path は %s のファイルにしてください: %q"), strings.Join(ext, T(" か ")), path)
	}
	if _, err := os.Stat(path); err == nil && !overwrite {
		return errors.New(T("すでにあるファイルです。上書きするなら overwrite を true にしてください: ") + path)
	}
	return nil
}

func (s *session) boneNamed(name string) (int, error) {
	if i, ok := s.m.human[name]; ok {
		return i, nil
	}
	var names []string
	for _, b := range boneNames {
		if _, ok := s.m.human[b]; ok {
			names = append(names, b)
		}
	}
	return 0, fmt.Errorf(T("ボーンがありません: %q (あるもの: %s)"), name, strings.Join(names, " "))
}

// 番号か名前 (一部でもよい) に当てはまる材質
func (s *session) materialsFor(raw json.RawMessage) (out []int, err error) {
	var i int
	if json.Unmarshal(raw, &i) == nil && string(raw) != "null" {
		if i < 0 || i >= len(s.m.materials) {
			return nil, fmt.Errorf(T("material の番号は 0〜%d です: %d"), len(s.m.materials)-1, i)
		}
		return []int{i}, nil
	}
	var name string
	if json.Unmarshal(raw, &name) != nil || name == "" {
		return nil, errors.New(T("material を番号か名前で指定してください"))
	}
	var names []string
	for _, exact := range []bool{true, false} {
		for i, x := range s.m.materials {
			if x.name == name || !exact && strings.Contains(strings.ToLower(x.name), strings.ToLower(name)) {
				out = append(out, i)
			}
			if exact {
				names = append(names, x.name)
			}
		}
		if out != nil {
			return out, nil
		}
	}
	return nil, fmt.Errorf(T("材質がありません: %q (あるもの: %s)"), name, strings.Join(names, ", "))
}

func (s *session) materialNames(list []int) (out []string) {
	for _, i := range list {
		out = append(out, s.m.materials[i].name)
	}
	return
}

func (s *session) partsOf(material int) (ids []partID) {
	for _, p := range s.m.prims {
		if p.material == material {
			ids = append(ids, p.id)
		}
	}
	return
}

// 名前からモーフを探す。"Fcl." などの前置きは省略できる
func (s *session) morphs() (names []string, ids map[string][]partID) {
	ids = map[string][]partID{}
	seen := map[int]bool{}
	for _, g := range s.m.geoms {
		if seen[g.mesh] {
			continue
		}
		seen[g.mesh] = true
		for i, n := range s.m.morphNames(g.mesh) {
			n = n[strings.LastIndex(n, ".")+1:]
			if ids[n] == nil {
				names = append(names, n)
			}
			ids[n] = append(ids[n], partID{g.mesh, i})
		}
	}
	return
}

// ---- 命令 ----

func init() {
	// 開く・保存
	add("open", kindBase, `{path, discard?} — VRM を開く。未保存の変更を捨てるなら discard: true`, func(s *session, p *struct {
		Path    string
		Discard bool
	}) (any, error) {
		if s.dirty && !p.Discard {
			return nil, errors.New(T("未保存の変更があります。save するか、捨てるなら discard を true にしてください"))
		}
		l := load(p.Path, func(string) {})
		if l.err == nil {
			l.err = l.m.openForEdit()
		}
		if l.err != nil {
			return nil, l.err
		}
		s.m, s.dirty, s.undos = l.m, false, nil
		return s.info(), nil
	})
	add("save", kindBase, `{path, overwrite?} — VRM として保存する。すでにあるファイルには overwrite: true が必要`, func(s *session, p *struct {
		Path      string
		Overwrite bool
	}) (any, error) {
		if err := writable(p.Path, p.Overwrite, ".vrm"); err != nil {
			return nil, err
		}
		if err := s.m.save(p.Path); err != nil {
			return nil, err
		}
		s.dirty = false
		return obj{"saved": p.Path}, nil
	})
	add("undo", kindBase, `{steps?} — 変更を取り消す。まとめて実行した命令は 1 回分`, func(s *session, p *struct{ Steps *int }) (any, error) {
		n := or(p.Steps, 1)
		if n < 1 || n > len(s.undos) {
			return nil, fmt.Errorf(T("取り消せるのは %d 回までです"), len(s.undos))
		}
		at := len(s.undos) - n
		s.rollback(s.undos[at])
		s.undos, s.dirty = s.undos[:at], true
		return obj{"undoLeft": at}, nil
	})
	add("render", kindBase, `{path?, overwrite?, az?: [0, 90], elev?, focus?, height?, target?, size?: [幅, 高さ], style?, outline?, perspective?, background?} — 今の姿を PNG に描く。
    az は見る向き (0 = 正面、90 = 画面の右を向いた横顔、180 = 後ろ)。複数なら横に並べる (8 枚まで)。focus は all (標準) / bust / face / ボーン名。
    height は写す高さ (m)、target は中心 [x, y, z]。style は mtoon (標準) / texture / sprite。background は色か none (透明)`, (*session).render)

	// 調べる
	add("info", kindView, `{} — モデルの概要`, func(s *session, _ *none) (any, error) { return s.info(), nil })
	add("list", kindView, `{what, filter?} — 一覧。what は bones / materials / expressions / morphs / body / motions / nodes / meta。filter は名前の一部`, (*session).list)
	add("mesh.measure", kindView, `{select} — 選んだ頂点の数と範囲を調べる。select は mesh.edit と同じ`, func(s *session, p *struct{ Select selection }) (any, error) {
		w, err := s.weld(&p.Select, false)
		if err != nil {
			return nil, err
		}
		return w.summary(s), nil
	})
	add("json.get", kindView, `{path?} — glTF / VRM の JSON を読む。path は "extensions/VRM/secondaryAnimation" のように / で区切る。大きいときは項目名だけ返す`, func(s *session, p *struct{ Path string }) (any, error) {
		v, err := lookIn(s.m.doc, jsonPath(p.Path))
		if err != nil {
			return nil, err
		}
		if b, _ := json.Marshal(v); len(b) > 20000 {
			if o, ok := v.(obj); ok {
				var keys []string
				for k := range o {
					keys = append(keys, k)
				}
				slices.Sort(keys)
				return obj{"keys": keys, "note": T("大きいので項目名だけです。path で絞ってください")}, nil
			}
			return obj{"length": len(v.([]any)), "note": T("大きいので件数だけです。path に番号を付けてください")}, nil
		}
		return v, nil
	})

	// 体型
	add("body.set", kindEdit, `{values: {"頭": 1.2, "胸": 0.3}} — 体型を変える。項目と範囲は list の body`, func(s *session, p *struct{ Values map[string]float64 }) (any, error) {
		values := map[string]float64{}
		for k, v := range p.Values {
			i := slices.IndexFunc(bodyParams, func(b bodyParam) bool { return b.called(k) })
			if i < 0 {
				return nil, errors.New(T("体型の項目がありません: ") + k + T(" (list の body で確認できます)"))
			}
			if err := inRange(k, v, bodyParams[i].least(), 10); err != nil {
				return nil, err
			}
			values[bodyParams[i].name] = v
		}
		s.m.setBodies(values)
		return s.bodyInfo(), nil
	})
	add("body.heads", kindEdit, `{heads} — 頭身を変える (1.8〜8.5)。頭・胴・手足の比率をまとめて動かす`, func(s *session, p *struct{ Heads float64 }) (any, error) {
		if err := inRange("heads", p.Heads, 1.8, 8.5); err != nil {
			return nil, err
		}
		s.m.setBodies(s.m.balanceFor(p.Heads))
		return s.bodyInfo(), nil
	})
	add("body.reset", kindEdit, `{} — 体型を元に戻す`, func(s *session, _ *none) (any, error) {
		v := map[string]float64{}
		for _, b := range bodyParams {
			v[b.name] = b.plain
		}
		s.m.setBodies(v)
		return s.bodyInfo(), nil
	})

	// 頂点
	add("mesh.edit", kindEdit, `{select, move?: [x,y,z], scale?: [x,y,z], axis?: [x,y,z], deg?, center?: [x,y,z], inflate?, smooth?, mirror?} — 頂点を直接動かす。
    select は {material?, bone?, sphere?: {center, radius, hard?}, box?: {min, max}} のすべてに当てはまる頂点。bone が head なら目と顎も含む。sphere は中心ほど強く効く (hard: true で一律)。
    位置は render で見えている今のポーズでの座標。順に scale・axis と deg の回転 (center が中心。省略すると選んだ範囲の中心)・move・inflate (外側へ膨らむ m)・smooth (ならす回数 1〜50) を行う。mirror: true で左右対称にも行う`, (*session).meshEdit)

	// 材質
	add("material.set", kindEdit, `{material, color?, shade?, line?, lineWidth?, cutoff?, shift?, toony?, visible?} — 色と質感。shade は陰、line は輪郭線の色、lineWidth は m。visible: false で隠す (保存すると面が消える)`, (*session).materialSet)
	add("texture.adjust", kindEdit, `{material, hue?: -180〜180, sat?: 倍率, val?: 倍率, shade?} — テクスチャの色相・彩度・明度を変える。shade: false で陰用の画像には行わない`, func(s *session, p *struct {
		Material      json.RawMessage
		Hue, Sat, Val *float64
		Shade         *bool
	}) (any, error) {
		h, sat, val := or(p.Hue, 0), or(p.Sat, 1), or(p.Val, 1)
		if err := errors.Join(inRange("hue", h, -180, 180), inRange("sat", sat, 0, 10), inRange("val", val, 0, 10)); err != nil {
			return nil, err
		}
		return s.changeTextures(p.Material, or(p.Shade, true), func(x *pixels) *pixels { return x.adjust(h, sat, val) })
	})
	add("texture.replace", kindEdit, `{material, path, shade?} — テクスチャを PNG / JPEG に差し替える`, func(s *session, p *struct {
		Material json.RawMessage
		Path     string
		Shade    *bool
	}) (any, error) {
		x, err := readImage(p.Path)
		if err != nil {
			return nil, err
		}
		return s.changeTextures(p.Material, or(p.Shade, true), func(*pixels) *pixels { return x })
	})
	add("texture.export", kindFile, `{material, path, overwrite?} — テクスチャを PNG に書き出す。描き直して texture.replace で戻せる`, func(s *session, p *struct {
		Material  json.RawMessage
		Path      string
		Overwrite bool
	}) (any, error) {
		list, err := s.materialsFor(p.Material)
		if err != nil {
			return nil, err
		}
		if len(list) > 1 {
			return nil, fmt.Errorf(T("材質を 1 つに絞ってください: %s"), strings.Join(s.materialNames(list), ", "))
		}
		if err := writable(p.Path, p.Overwrite, ".png"); err != nil {
			return nil, err
		}
		img := s.m.materials[list[0]].image
		if img < 0 {
			return nil, errors.New(T("テクスチャのない材質です"))
		}
		x, err := s.pixels(img)
		if err != nil {
			return nil, err
		}
		return obj{"path": p.Path, "size": []int{x.w, x.h}}, writePNG(p.Path, x)
	})

	// 表情
	add("face.set", kindEdit, `{expressions?: {"Joy": 1}, morphs?: {名前: 0〜1}, reset?} — 顔を変える。reset: true で先にすべて 0 に戻す。名前は list の expressions / morphs`, func(s *session, p *struct {
		Expressions, Morphs map[string]float64
		Reset               bool
	}) (any, error) {
		m := s.m
		if p.Reset {
			clear(m.weights)
			clear(m.raw)
		}
		for k, v := range p.Expressions {
			if _, ok := m.expr[k]; !ok {
				return nil, fmt.Errorf(T("表情がありません: %q (あるもの: %s)"), k, strings.Join(m.exprNames, " "))
			}
			if err := inRange(k, v, 0, 1); err != nil {
				return nil, err
			}
			m.weights[k] = v
		}
		_, ids := s.morphs()
		for k, v := range p.Morphs {
			list := ids[k[strings.LastIndex(k, ".")+1:]]
			if list == nil {
				return nil, errors.New(T("モーフがありません: ") + k + T(" (list の morphs で確認できます)"))
			}
			if err := inRange(k, v, 0, 1); err != nil {
				return nil, err
			}
			for _, id := range list {
				m.raw[id] = v
			}
		}
		return s.faceInfo(), nil
	})
	add("expression.save", kindEdit, `{name} — 今の顔を表情として登録する (同じ名前は上書き)。VRM に保存される`, func(s *session, p *struct{ Name string }) (any, error) {
		if strings.TrimSpace(p.Name) == "" {
			return nil, errors.New(T("name がありません"))
		}
		b := s.m.currentBinds()
		if len(b) == 0 {
			return nil, errors.New(T("顔が無表情のままです。先に face.set で顔を作ってください"))
		}
		s.m.setExpression(p.Name, b)
		clear(s.m.raw)
		clear(s.m.weights)
		s.m.weights[p.Name] = 1
		return s.faceInfo(), nil
	})
	add("expression.delete", kindEdit, `{name} — 表情を削除する`, func(s *session, p *struct{ Name string }) (any, error) {
		if _, ok := s.m.expr[p.Name]; !ok {
			return nil, errors.New(T("表情がありません: ") + p.Name)
		}
		s.m.deleteExpression(p.Name)
		return obj{"expressions": s.m.exprNames}, nil
	})

	// ポーズ
	add("pose.rotate", kindEdit, `{bone, euler: [x,y,z]} または {bone, axis: [x,y,z], deg} — 前者は T ポーズからの角度 (骨の座標) に置き換え、後者は今の姿勢から全体の座標の軸で回す`, func(s *session, p *struct {
		Bone        string
		Euler, Axis *triple
		Deg         *float64
	}) (any, error) {
		i, err := s.boneNamed(p.Bone)
		if err != nil {
			return nil, err
		}
		if err := inRange("deg", or(p.Deg, 0), -maxNumber, maxNumber); err != nil {
			return nil, err
		}
		switch {
		case p.Euler != nil && p.Axis == nil && p.Deg == nil:
			s.m.setRelQ(i, eulerQ(vec3(*p.Euler)))
		case p.Euler == nil && p.Axis != nil && p.Deg != nil && vec3(*p.Axis).len() > 1e-9:
			s.m.rotate(p.Bone, vec3(*p.Axis), *p.Deg)
		default:
			return nil, errors.New(T("euler か、axis (0 以外) と deg の組のどちらかを指定してください"))
		}
		return s.boneInfo(p.Bone), nil
	})
	add("pose.move", kindEdit, `{bone, to: [x,y,z] または by: [x,y,z], whole?} — 関節をつかんで動かす (手足は肘・膝も曲がる)。whole: false で背骨や腰を連動させない`, func(s *session, p *struct {
		Bone   string
		To, By *triple
		Whole  *bool
	}) (any, error) {
		if _, err := s.boneNamed(p.Bone); err != nil {
			return nil, err
		}
		if (p.To == nil) == (p.By == nil) {
			return nil, errors.New(T("to か by のどちらかを指定してください"))
		}
		g := newGrab(s.m, p.Bone, or(p.Whole, true), Y)
		to := p.To.or(g.from.add(p.By.or(vec3{})))
		g.drag(to)
		out := s.boneInfo(p.Bone)
		out["missedBy"] = short(s.m.posOf(p.Bone).sub(to).len())
		return out, nil
	})
	add("pose.motion", kindEdit, `{motion, time?: 0〜1} — 動きの一瞬をポーズにする。motion は stand (腕を下ろして立つ) / list の motions / .vrma か .bvh のファイル`, func(s *session, p *struct {
		Motion string
		Time   float64
	}) (any, error) {
		if err := inRange("time", p.Time, 0, 1); err != nil {
			return nil, err
		}
		mo, t := walk, -1.
		if p.Motion != "stand" {
			var err error
			if mo, err = findMotion(p.Motion); err != nil {
				return nil, err
			}
			t = p.Time
		}
		setPose(s.m, 1, mo, t, nil)
		for k, v := range s.m.overlay {
			s.m.weights[k] = v
		}
		s.m.overlay = nil
		return obj{"motion": p.Motion}, nil
	})
	add("pose.load", kindEdit, `{path} — ポーズの JSON を読む`, func(s *session, p *struct{ Path string }) (any, error) {
		x, err := loadPose(p.Path)
		if err != nil {
			return nil, err
		}
		s.m.applyPose(x)
		clear(s.m.weights)
		for k, v := range x.Expressions {
			if _, ok := s.m.expr[k]; ok {
				s.m.weights[k] = v
			}
		}
		return s.faceInfo(), nil
	})
	add("pose.save", kindFile, `{path, overwrite?} — ポーズを JSON に保存する (vrmdot --pose でも使える)`, func(s *session, p *struct {
		Path      string
		Overwrite bool
	}) (any, error) {
		if err := writable(p.Path, p.Overwrite, ".json"); err != nil {
			return nil, err
		}
		return obj{"path": p.Path}, saveJSON(p.Path, s.m.getPose())
	})
	add("pose.reset", kindEdit, `{} — T ポーズに戻す`, func(s *session, _ *none) (any, error) {
		s.m.reset()
		return obj{}, nil
	})

	// 情報と JSON
	add("meta.set", kindEdit, `{values: {"title": "…"}} — タイトルや作者を変える。項目は list の meta の editable`, func(s *session, p *struct{ Values map[string]string }) (any, error) {
		edit, _ := s.m.meta()
		for k, v := range p.Values {
			if !slices.ContainsFunc(edit, func(f metaField) bool { return f.key == k }) {
				return nil, errors.New(T("変更できない項目です: ") + k)
			}
			s.m.setMeta(k, v)
		}
		return s.list(&listParams{What: "meta"})
	})
	add("json.set", kindEdit, `{path, value} — glTF / VRM の JSON を直接書き換える (揺れものの硬さなど、ほかの命令にない項目用)。配列の末尾に足すには path の最後を - に、項目を消すには value を null にする`, func(s *session, p *struct {
		Path  string
		Value json.RawMessage
	}) (any, error) {
		at := jsonPath(p.Path)
		if len(at) == 0 || at[0] == "buffers" || at[0] == "bufferViews" {
			return nil, fmt.Errorf(T("変更できない場所です: %q"), p.Path)
		}
		if p.Value == nil {
			return nil, errors.New(T("value がありません"))
		}
		var v any
		d := json.NewDecoder(bytes.NewReader(p.Value))
		d.UseNumber()
		if err := d.Decode(&v); err != nil {
			return nil, err
		}
		doc, err := parseDoc(s.m.js)
		if err != nil {
			return nil, err
		}
		was := brokenRefs(doc, s.m.views)
		if err := putIn(doc, at, v); err != nil {
			return nil, err
		}
		for _, x := range brokenRefs(doc, s.m.views) { // もとからある不備は問わない
			if !slices.Contains(was, x) {
				return nil, errors.New(T("参照先がありません: ") + x)
			}
		}
		return obj{"path": p.Path}, s.rebuild(doc, slices.Clone(s.m.views))
	})
}

func jsonPath(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == '/' })
}

func lookIn(v any, path []string) (any, error) {
	for i, k := range path {
		var next any
		switch x := v.(type) {
		case obj:
			next = x[k]
		case []any:
			if n, err := strconv.Atoi(k); err == nil && n >= 0 && n < len(x) {
				next = x[n]
			}
		}
		if next == nil {
			return nil, errors.New(T("JSON にありません: ") + strings.Join(path[:i+1], "/"))
		}
		v = next
	}
	return v, nil
}

func putIn(doc obj, path []string, value any) error {
	last := path[len(path)-1]
	v, err := lookIn(doc, path[:len(path)-1])
	if err != nil {
		return err
	}
	switch x := v.(type) {
	case obj:
		if x[last] = value; value == nil {
			delete(x, last)
		}
		return nil
	case []any:
		if value == nil {
			return errors.New(T("配列の要素は、番号がずれるので消せません"))
		}
		if last == "-" { // 長さが変わるので、配列ごと入れ直す
			return putIn(doc, path[:len(path)-1], append(slices.Clone(x), value))
		}
		if n, err := strconv.Atoi(last); err == nil && n >= 0 && n < len(x) {
			x[n] = value
			return nil
		}
	}
	return errors.New(T("JSON にありません: ") + strings.Join(path, "/"))
}

// 番号でほかの項目を指す場所。* は配列や項目のすべて
var refs = [][2]string{
	{"textures/*/source", "images"}, {"textures/*/sampler", "samplers"}, {"images/*/bufferView", "bufferViews"},
	{"materials/*/pbrMetallicRoughness/*/index", "textures"}, {"materials/*/*/index", "textures"},
	{"materials/*/extensions/VRMC_materials_mtoon/*/index", "textures"},
	{"meshes/*/primitives/*/material", "materials"}, {"meshes/*/primitives/*/indices", "accessors"},
	{"nodes/*/mesh", "meshes"}, {"nodes/*/skin", "skins"}, {"skins/*/joints/*", "nodes"}, {"skins/*/skeleton", "nodes"},
	{"extensions/VRM/materialProperties/*/textureProperties/*", "textures"},
	{"extensions/VRM/humanoid/humanBones/*/node", "nodes"},
	{"extensions/VRM/blendShapeMaster/blendShapeGroups/*/binds/*/mesh", "meshes"},
	{"extensions/VRM/secondaryAnimation/boneGroups/*/bones/*", "nodes"},
	{"extensions/VRM/secondaryAnimation/boneGroups/*/colliderGroups/*", "extensions/VRM/secondaryAnimation/colliderGroups"},
	{"extensions/VRM/secondaryAnimation/colliderGroups/*/node", "nodes"},
	{"extensions/VRMC_vrm/humanoid/humanBones/*/node", "nodes"},
	{"extensions/VRMC_vrm/expressions/*/*/morphTargetBinds/*/node", "nodes"},
	{"extensions/VRMC_springBone/colliders/*/node", "nodes"},
	{"extensions/VRMC_springBone/springs/*/joints/*/node", "nodes"},
}

// 指す先がない番号と、画像として読めない画像の一覧。このまま保存すると開けないファイルになる
func brokenRefs(doc obj, views [][]byte) (out []string) {
	for _, r := range refs {
		to, _ := lookIn(doc, jsonPath(r[1]))
		list, _ := to.([]any)
		eachAt(doc, jsonPath(r[0]), "", func(at string, v any) {
			x, ok := v.(json.Number)
			if !ok {
				return
			}
			n, err := strconv.Atoi(x.String())
			if n == -1 && strings.HasPrefix(at, "extensions/VRM/") { // VRM 0.x では「なし」
				return
			}
			if err != nil || n < 0 || n >= len(list) {
				out = append(out, at+" = "+x.String())
			} else if r[1] == "bufferViews" && n < len(views) {
				if _, _, err := image.DecodeConfig(bytes.NewReader(views[n])); err != nil {
					out = append(out, at+" = "+x.String()+T(" (画像ではありません)"))
				}
			}
		})
	}
	return
}

func eachAt(v any, path []string, at string, f func(at string, v any)) {
	if len(path) == 0 {
		f(strings.TrimPrefix(at, "/"), v)
		return
	}
	switch x := v.(type) {
	case obj:
		if path[0] != "*" {
			if y, ok := x[path[0]]; ok {
				eachAt(y, path[1:], at+"/"+path[0], f)
			}
			return
		}
		for k, y := range x {
			eachAt(y, path[1:], at+"/"+k, f)
		}
	case []any:
		if path[0] == "*" {
			for i, y := range x {
				eachAt(y, path[1:], at+"/"+strconv.Itoa(i), f)
			}
		}
	}
}

// ---- 調べる ----

func (s *session) info() obj {
	m := s.m
	v, tri, verts := "0.x", 0, 0
	if m.v1 {
		v = "1.0"
	}
	for _, p := range m.prims {
		tri += len(p.indices) / 3
	}
	for _, g := range m.geoms {
		verts += len(g.pos) / 3
	}
	edit, _ := m.meta()
	return obj{"path": m.path, "vrm": v, "title": edit[0].value, "body": s.bodyInfo(), "face": s.faceInfo(), "triangles": tri, "vertices": verts,
		"bones": len(m.human), "materials": len(m.materials), "expressions": len(m.exprNames), "unsaved": s.dirty, "undoLeft": len(s.undos)}
}

func (s *session) bodyInfo() obj {
	heads, height := s.m.proportion()
	changed := obj{}
	for _, b := range bodyParams {
		if v := s.m.bodyValue(b.name); v != b.plain {
			changed[T(b.name)] = short(v)
		}
	}
	return obj{"heads": short(heads), "height": short(height), "changed": changed}
}

func (s *session) faceInfo() obj {
	ex, mo := obj{}, obj{}
	for k, v := range s.m.weights {
		if v != 0 {
			ex[k] = v
		}
	}
	names, ids := s.morphs()
	for _, n := range names {
		if v := s.m.raw[ids[n][0]]; v != 0 {
			mo[n] = v
		}
	}
	return obj{"expressions": ex, "morphs": mo}
}

func (s *session) boneInfo(b string) obj {
	e := s.m.relQ(s.m.human[b]).euler()
	return obj{"bone": b, "at": shorts(s.m.posOf(b)), "euler": shorts(e)}
}

type listParams struct{ What, Filter string }

func (s *session) list(p *listParams) (any, error) {
	m := s.m
	out := []any{}
	put := func(name string, o obj) {
		if strings.Contains(strings.ToLower(name), strings.ToLower(p.Filter)) {
			out = append(out, o)
		}
	}
	switch p.What {
	case "bones":
		for _, b := range boneNames {
			if i, ok := m.human[b]; ok {
				o := s.boneInfo(b)
				o["label"], o["node"] = boneLabel(b), i
				put(b, o)
			}
		}
	case "materials":
		for i, x := range m.materials {
			ids := s.partsOf(i)
			o := obj{"index": i, "name": x.name, "color": hexColor(x.color[:]), "cutoff": short(x.cutoff), "mtoon": x.mtoon, "texture": x.image >= 0,
				"visible": slices.ContainsFunc(ids, func(id partID) bool { return !m.hidden[id] })}
			if x.mtoon {
				o["shade"], o["line"], o["lineWidth"] = hexColor(x.shade[:]), hexColor(x.line[:]), math.Round(x.lineWidth*1e6)/1e6
				o["shift"], o["toony"] = short(x.shift), short(x.toony)
			}
			put(x.name, o)
		}
	case "expressions":
		for _, n := range m.exprNames {
			put(n, obj{"name": n, "value": m.weights[n], "morphs": len(m.expr[n].binds)})
		}
	case "morphs":
		names, ids := s.morphs()
		for _, n := range names {
			put(n, obj{"name": n, "value": m.raw[ids[n][0]]})
		}
	case "body":
		for _, b := range bodyParams {
			put(b.name+" "+T(b.name), obj{"name": T(b.name), "value": short(m.bodyValue(b.name)), "default": b.plain, "min": b.least(), "max": 10, "usual": []float64{b.lo, b.hi}})
		}
	case "motions":
		for _, x := range motions {
			put(x.id+x.name+T(x.name), obj{"motion": x.id, "label": T(x.name), "seconds": x.seconds})
		}
	case "nodes":
		for i, x := range m.j.Nodes {
			put(x.Name, obj{"index": i, "name": x.Name, "parent": m.parent[i], "at": shorts(m.nodeAt(i))})
		}
	case "meta":
		edit, license := m.meta()
		e, l := obj{}, obj{}
		for _, f := range edit {
			e[f.key] = f.value
		}
		for _, f := range license {
			l[f.key] = f.value
		}
		return obj{"editable": e, "license": l}, nil
	default:
		return nil, fmt.Errorf(T("what は bones materials expressions morphs body motions nodes meta のどれかです: %q"), p.What)
	}
	return out, nil
}

// ---- 材質 ----

type materialParams struct {
	Material                        json.RawMessage
	Color, Shade, Line              *string
	LineWidth, Cutoff, Shift, Toony *float64
	Visible                         *bool
}

func (s *session) materialSet(p *materialParams) (any, error) {
	list, err := s.materialsFor(p.Material)
	if err != nil {
		return nil, err
	}
	set := func(field string, v ...float64) error {
		for _, i := range list {
			if !s.m.materials[i].mtoon && field != "color" && field != "cutoff" {
				return errors.New(T("MToon ではないので ") + field + T(" を変えられません: ") + s.m.materials[i].name)
			}
			s.m.setMaterial(i, field, v...)
		}
		return nil
	}
	for _, x := range []struct {
		field string
		v     *string
	}{{"color", p.Color}, {"shade", p.Shade}, {"line", p.Line}} {
		if x.v != nil {
			c, err := parseColor(*x.v)
			if err == nil {
				err = set(x.field, c[:]...)
			}
			if err != nil {
				return nil, err
			}
		}
	}
	for _, x := range []struct {
		field  string
		v      *float64
		lo, hi float64
	}{{"lineWidth", p.LineWidth, 0, .05}, {"cutoff", p.Cutoff, 0, 1}, {"shift", p.Shift, -1, 1}, {"toony", p.Toony, 0, 1}} {
		if x.v != nil {
			err := inRange(x.field, *x.v, x.lo, x.hi)
			if err == nil {
				err = set(x.field, *x.v)
			}
			if err != nil {
				return nil, err
			}
		}
	}
	if p.Visible != nil {
		for _, i := range list {
			for _, id := range s.partsOf(i) {
				if delete(s.m.hidden, id); !*p.Visible {
					s.m.hidden[id] = true
				}
			}
		}
	}
	return obj{"materials": s.materialNames(list)}, nil
}

// 先読みの結果は 1 回しか受け取れないので、ここで受け取ったら次も使えるようにしておく
func (s *session) pixels(img int) (*pixels, error) {
	ahead := s.m.decoding[img] != nil
	p, err := s.m.pixelsOf(img)
	if err == nil && ahead {
		ch := make(chan decoded, 1)
		ch <- decoded{p: p}
		s.m.decoding[img] = ch
	}
	return p, err
}

// 選んだ材質の画像を変える。ほかの材質と共用している画像は複製する
func (s *session) changeTextures(raw json.RawMessage, shade bool, f func(*pixels) *pixels) (any, error) {
	list, err := s.materialsFor(raw)
	if err != nil {
		return nil, err
	}
	changed := []int{}
	made := map[*pixels]*pixels{}
	for _, mi := range list {
		x := s.m.materials[mi]
		if x.image < 0 {
			continue
		}
		images := []int{x.image}
		if shade && x.mtoon && x.shadeImg >= 0 && x.shadeImg != x.image {
			images = append(images, x.shadeImg)
		}
		for k, i := range images {
			p, err := s.pixels(i)
			if err != nil {
				return nil, err
			}
			if k == 1 && min(p.w, p.h) <= 8 { // 1x1 などのダミー画像や共用の白画像には触らない
				continue
			}
			if made[p] == nil {
				made[p] = f(p)
			}
			s.m.images[s.m.isolate(mi, i)] = made[p]
		}
		changed = append(changed, mi)
	}
	if len(changed) == 0 {
		return nil, errors.New(T("テクスチャのない材質です"))
	}
	return obj{"materials": s.materialNames(changed)}, nil
}

// ---- 描画 ----

func (s *session) gl() error {
	if s.r != nil {
		return nil
	}
	if err := initHiddenGL(); err != nil {
		return err
	}
	r, err := newRenderer()
	if err == nil {
		s.r = r
	}
	return err
}

type renderParams struct {
	Path        string
	Overwrite   bool
	Az          []float64
	Elev        float64
	Focus       string
	Height      *float64
	Target      *triple
	Size        []int
	Style       string
	Outline     *bool
	Perspective bool
	Background  *string
}

// MCP では画像そのものも返す
type picture struct {
	png  []byte
	info obj
}

func (p picture) MarshalJSON() ([]byte, error) { return json.Marshal(p.info) }

func (s *session) render(p *renderParams) (any, error) {
	m := s.m
	if p.Path != "" {
		if err := writable(p.Path, p.Overwrite, ".png"); err != nil {
			return nil, err
		}
	}
	if len(p.Az) == 0 {
		p.Az = []float64{0}
	}
	if p.Size == nil {
		p.Size = []int{512, 768}
	}
	if len(p.Size) != 2 || min(p.Size[0], p.Size[1]) < 16 || p.Size[1] > 2048 || len(p.Az) > 8 || p.Size[0]*len(p.Az) > 4096 {
		return nil, errors.New(T("size は [幅, 高さ] で、16 以上、高さ 2048 以下、並べた幅の合計 4096 以下にしてください。az は 8 つまでです"))
	}
	style, ok := map[string]int{"": styleMToon, "mtoon": styleMToon, "texture": styleTexture, "sprite": styleSprite}[p.Style]
	if !ok {
		return nil, errors.New(T("style は mtoon / texture / sprite です: ") + p.Style)
	}
	back, solid := [3]float64{.58, .62, .66}, true
	if b := or(p.Background, ""); b == "none" {
		solid = false
	} else if b != "" {
		var err error
		if back, err = parseColor(b); err != nil {
			return nil, err
		}
	}
	if err := errors.Join(inRange("elev", p.Elev, -89, 89), inRange("height", or(p.Height, 1), .01, 100)); err != nil {
		return nil, err
	}

	w, h := p.Size[0], p.Size[1]
	aspect := float64(w) / float64(h)
	cam := view{elev: p.Elev}
	if p.Perspective {
		cam.fov = 25
	}
	_, tall := m.proportion()
	head := m.posOf("head")
	switch p.Focus {
	case "", "all":
		var v []vec3
		lo, hi := vec3{math.Inf(1), math.Inf(1), math.Inf(1)}, vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
		m.eachVertex("", func(q vec3) {
			v = append(v, q)
			for i := range q {
				lo[i], hi[i] = math.Min(lo[i], q[i]), math.Max(hi[i], q[i])
			}
		})
		cam.target = p.Target.or(lo.add(hi).scale(.5))
		for _, az := range p.Az { // どの向きでも収まる大きさ
			right, up, _ := view{az: az, elev: p.Elev}.axes()
			for _, q := range v {
				d := q.sub(cam.target)
				cam.height = math.Max(cam.height, 2.1*math.Max(math.Abs(d.dot(up)), math.Abs(d.dot(right))/aspect))
			}
		}
		if p.Perspective {
			cam.height *= 1.15
		}
	case "face", "bust":
		size := math.Max(.05, tall-m.restHeight("head")) // 首の付け根から頭のてっぺんまで
		cam.target, cam.height = head.add(vec3{0, 0, size * .45}), size*1.35
		if p.Focus == "bust" {
			cam.target, cam.height = head.sub(vec3{0, 0, size * .1}), size*2.6
		}
		cam.height = math.Max(cam.height, cam.height*.8/aspect)
	default:
		if _, err := s.boneNamed(p.Focus); err != nil {
			return nil, err
		}
		cam.target, cam.height = m.posOf(p.Focus), tall*.25
	}
	cam.target, cam.height = p.Target.or(cam.target), or(p.Height, cam.height)

	if err := s.gl(); err != nil {
		return nil, err
	}
	var err error
	if s.r.m != m {
		err = s.r.setModel(m, true)
	} else if err = s.r.syncTextures(true); err == nil {
		s.r.upload()
	}
	if err != nil {
		s.r.m = nil // 次は最初から送り直す
		return nil, err
	}
	all := &pixels{w * len(p.Az), h, make([]byte, w*len(p.Az)*h*4)}
	for k, az := range p.Az {
		cam.az = az
		s.r.vp, s.r.light = cam.matrix(aspect), cam.light()
		t, err := s.r.drawView(w, h, style, or(p.Outline, true), false)
		if err != nil {
			return nil, err
		}
		b := t.pixels()
		for y := 0; y < h; y++ {
			copy(all.rgba[(y*all.w+k*w)*4:], b[y*w*4:(y+1)*w*4])
		}
	}
	if solid {
		for i := 0; i < len(all.rgba); i += 4 {
			a := float64(all.rgba[i+3]) / 255
			for c := range back {
				all.rgba[i+c] = byte(float64(all.rgba[i+c])*a + back[c]*255*(1-a) + .5)
			}
			all.rgba[i+3] = 255
		}
	}
	if e := glGetError.call(); e != 0 {
		return nil, fmt.Errorf(T("OpenGL エラー 0x%x"), e)
	}
	png, err := encodePNG(all.image())
	if err != nil {
		return nil, err
	}
	info := obj{"size": []int{all.w, all.h}, "az": p.Az, "elev": p.Elev, "target": shorts(cam.target), "height": short(cam.height)}
	if p.Path != "" {
		info["path"] = p.Path
		if err := os.WriteFile(p.Path, png, 0o644); err != nil {
			return nil, err
		}
	}
	return picture{png, info}, nil
}

// ---- 入口 ----

const scriptUsage = `台本 (JSON の命令) で VRM を編集する

  vrmdot script [入力.vrm] 台本.json [出力.vrm]   順に実行する。失敗したらそこで止まり、出力.vrm は書かない
  vrmdot script [入力.vrm] - [出力.vrm]           標準入力から 1 行に 1 つずつ受け取り、1 行ずつ結果を返す
  vrmdot mcp                                      AI エージェント用の MCP サーバー (標準入出力)

台本は {"op": 命令, ...} の配列か、それを並べたもの。例:
  [{"op": "body.heads", "heads": 5}, {"op": "material.set", "material": "HAIR", "color": "#ffc0d0"},
   {"op": "render", "path": "check.png", "az": [0, 90]}, {"op": "sprite", "out": "sheets", "preview": "check.gif"}]

`

// 台本を命令に分ける。配列でも、並べただけでもよい
func splitScript(b []byte) (out []json.RawMessage, err error) {
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(b, []byte("\ufeff"))))
	for {
		var x json.RawMessage
		if err := d.Decode(&x); err == io.EOF {
			return out, nil
		} else if err != nil {
			return nil, fmt.Errorf(T("JSON として読めません: %w"), err)
		}
		if x[0] != '[' {
			out = append(out, x)
			continue
		}
		var list []json.RawMessage
		if err := json.Unmarshal(x, &list); err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
}

func reply(w io.Writer, v any) error {
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	return e.Encode(v)
}

func runScript(args []string, in io.Reader, out io.Writer) error {
	script, input, output := "", "", ""
	for _, a := range args {
		isModel := strings.EqualFold(filepath.Ext(a), ".vrm")
		switch {
		case isModel && script == "" && input == "":
			input = a
		case isModel && script != "" && output == "":
			output = a
		case !isModel && script == "" && (a == "-" || !strings.HasPrefix(a, "-")):
			script = a
		default:
			return errors.New(T(scriptUsage) + T(scriptRules) + "\n\n" + commandHelp())
		}
	}
	if script == "" {
		return errors.New(T(scriptUsage) + T(scriptRules) + "\n\n" + commandHelp())
	}
	if output != "" {
		a, e1 := os.Stat(input)
		if b, e2 := os.Stat(output); e1 == nil && e2 == nil && os.SameFile(a, b) {
			return errors.New(T("出力は入力と別のファイルにしてください: ") + output)
		}
	}
	s := &session{}
	var opened any
	base := func(op, path string) error {
		cmd, _ := json.Marshal(obj{"op": op, "path": path})
		if op == "save" {
			cmd, _ = json.Marshal(obj{"op": op, "path": path, "overwrite": true})
		}
		got, err := s.run([]json.RawMessage{cmd})
		if err == nil {
			opened = got[0]
		}
		return err
	}
	if input != "" {
		if err := base("open", input); err != nil {
			return err
		}
	}
	failed := false
	if script == "-" {
		if input != "" {
			reply(out, obj{"ok": true, "result": opened})
		}
		err := eachLine(in, s, func(line []byte) error {
			list, err := splitScript(line)
			var got []any
			if err == nil {
				got, err = s.run(list)
			}
			switch {
			case err != nil:
				failed = true
				return reply(out, obj{"ok": false, "error": err.Error()})
			case len(got) == 1:
				return reply(out, obj{"ok": true, "result": got[0]})
			}
			return reply(out, obj{"ok": true, "result": got})
		})
		if err != nil {
			return err
		}
		if failed && output != "" {
			return errors.New(T("失敗した命令があるので保存しませんでした: ") + output)
		}
	} else {
		b, err := os.ReadFile(script)
		if err != nil {
			return err
		}
		list, err := splitScript(b)
		if err != nil {
			return fmt.Errorf("%s: %w", script, err)
		}
		for i, x := range list {
			got, err := s.run([]json.RawMessage{x})
			if err != nil {
				return fmt.Errorf(T("%s の %d 番目: %w"), script, i+1, err)
			}
			reply(out, obj{"ok": true, "result": got[0]})
		}
	}
	if output != "" {
		if err := base("save", output); err != nil {
			return err
		}
		reply(out, obj{"ok": true, "result": opened})
	}
	return nil
}

// 1 行ずつ f に渡す。待つ間も、OpenGL 用の見えない窓に届くメッセージを片付ける
// (溜めると、全部の窓に知らせて返事を待つ他のソフトを止めてしまう)
func eachLine(in io.Reader, s *session, f func([]byte) error) error {
	type read struct {
		b   []byte
		err error
	}
	lines := make(chan read)
	stop := make(chan bool)
	defer close(stop)
	go func() {
		r := bufio.NewReader(in)
		for {
			b, err := r.ReadBytes('\n')
			select {
			case lines <- read{b, err}:
			case <-stop:
				return
			}
			if err != nil {
				return
			}
		}
	}()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case x := <-lines:
			if b := bytes.TrimSpace(bytes.TrimPrefix(x.b, []byte("\ufeff"))); len(b) > 0 {
				if err := f(b); err != nil {
					return err
				}
			}
			if x.err == io.EOF {
				return nil
			} else if x.err != nil {
				return x.err
			}
		case <-tick.C:
			if s.r != nil {
				var msg [6]uintptr
				for u32("PeekMessageW", uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1) != 0 {
					u32("DispatchMessageW", uintptr(unsafe.Pointer(&msg)))
				}
			}
		}
	}
}
