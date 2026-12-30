package main

// 台本と MCP からドット絵のシートを作る

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type spriteParams struct {
	sheetSpec
	Out, Preset, Preview string
	Motions, Variants    []string
	Colors               *int
	Eyes                 *bool
	Pose, Overwrite      bool
}

const maxShown = 2048 // 返す画像の一辺

const spriteDoc = `{out?, preview?, preset?, motions?, variants?, sizes?, dirs?, frames?, gif?, overwrite?, …} — 今のモデルからドット絵のシートを作る。モデルもポーズも変わらない。今の表情・体型・色で描く。
    out は書き出すフォルダ。省略すると書き出さず、画像を返すだけ (MCP の場合)。preview は確認用の .gif のパス。全方向 (横) と頭身 (縦) を 1 つに並べ、動きを順に見せる。人に動きを見てもらうときに使う。
    preset は standard (8 方向) / rpgmaker / side (横スクロール) / topdown / quarter / face か .json のファイル。ほかの指定はこれより優先する。
    motions は list の motions の名前か .vrma / .bvh のファイル (標準 ["walk"])。variants は normal (今の頭身) / chibi (標準は両方)。sizes は身長 px [48, 64, 96]。cell は 1 コマの [幅, 高さ]。
    dirs は方向の数 (1 2 4 8 16) か、並べる順の配列 ["down", "left", 22.5]。elev は見下ろす角度。framing は full / bust / face。frames は動きのコマ数 2〜32。idle は待機コマの位置 first / middle / none / only。pose: true で待機コマに今のポーズを使う。
    colors は色数 6〜64、palette は .gpl / .hex / .png のファイル。eyes: false で目のドットを描かない。joined: true で動きを 1 枚に、swap で縦横を入れ替え。margin・gap は px。prefix はファイル名の頭。
    gif: true で動きと向きごとの GIF、json: true で Aseprite 形式の JSON、split: true で 1 コマずつの PNG も書く。gifScale は GIF の拡大率 1〜8、gifBack は背景の色 (gif は省略すると透明)`

func init() { add("sprite", kindBase, spriteDoc, (*session).sprite) }

// プリセットを土台にして、書いてある項目だけを上書きする
func (p *spriteParams) UnmarshalJSON(b []byte) (err error) {
	var name struct {
		Preset, Out      string
		GIF, JSON, Split bool
	}
	if err = json.Unmarshal(b, &name); err != nil {
		return err
	}
	if name.Out == "" && (name.GIF || name.JSON || name.Split) { // プリセットに入っている分は無視してよい
		return errors.New(T("gif・json・split には、書き出すフォルダ out が必要です"))
	}
	type plain spriteParams
	in := struct {
		*plain
		// 書き方の違うものと、書いたかどうかを見たいもの
		Dirs  json.RawMessage `json:"dirs"`
		Cell  json.RawMessage `json:"cell"`
		Sizes json.RawMessage `json:"sizes"`
	}{plain: (*plain)(p)}
	p.sheetSpec = standard()
	if name.Preset != "" {
		if p.sheetSpec, err = findPreset(name.Preset); err != nil {
			return err
		}
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err = d.Decode(&in); err != nil {
		return err
	}
	given := func(b json.RawMessage) bool { return b != nil && string(b) != "null" }
	if given(in.Dirs) {
		var list []any
		if json.Unmarshal(in.Dirs, &list) != nil {
			list = []any{string(in.Dirs)}
		}
		var s []string
		for _, x := range list {
			s = append(s, strings.Trim(fmt.Sprint(x), `"`))
		}
		if p.Dirs, err = parseDirs(s); err != nil {
			return err
		}
	}
	if given(in.Cell) {
		var v []int
		if json.Unmarshal(in.Cell, &v) != nil || len(v) != 2 {
			return errors.New(T("cell は [幅, 高さ] で指定してください: ") + string(in.Cell))
		}
		p.Cell = [2]int(v)
	}
	if given(in.Sizes) {
		var v []int
		if err = json.Unmarshal(in.Sizes, &v); err != nil {
			return errors.New(T("sizes は [48, 64] のように指定してください: ") + string(in.Sizes))
		}
		slices.Sort(v)
		p.Sizes = slices.Compact(v)
		if !given(in.Cell) {
			p.Cell = [2]int{} // プリセットのコマは、別の身長には合わない
		}
	} else if given(in.Cell) && p.Cell[1] > 0 {
		p.Sizes = []int{p.fitSize()}
	}
	return nil
}

func (p *spriteParams) options() (o options, err error) {
	o = options{sheetSpec: p.sheetSpec, out: p.Out, colors: or(p.Colors, 24), eyes: or(p.Eyes, true)}
	if o.colors < 6 || o.colors > 64 {
		return o, fmt.Errorf(T("colors は 6〜64 にしてください: %d"), o.colors)
	}
	for _, v := range p.Variants {
		if v != "normal" && v != "chibi" || slices.Contains(o.variants, v) {
			return o, errors.New(T("variants は normal と chibi から 1 つずつ選んでください: ") + v)
		}
		o.variants = append(o.variants, v)
	}
	if o.variants == nil {
		o.variants = []string{"normal", "chibi"}
	}
	for _, s := range p.Motions {
		mo, err := findMotion(s)
		if err != nil {
			return o, err
		}
		if slices.ContainsFunc(o.motions, func(x *motion) bool { return x.id == mo.id }) {
			return o, errors.New(T("同じ名前の動きが 2 つあります: ") + mo.id)
		}
		o.motions = append(o.motions, mo)
	}
	if o.motions == nil {
		o.motions = []*motion{walk}
	}
	_, err = o.check(len(o.motions))
	return o, err
}

// このシートと一緒に書くファイルとフォルダ
func (f *sheetFile) outputs(s *sheetSpec) (out []string) {
	base := strings.TrimSuffix(f.path, "_sheet.png")
	out = []string{f.path}
	if s.JSON {
		out = append(out, base+"_sheet.json")
	}
	if s.Split {
		out = append(out, base+"_frames")
	}
	if s.GIF {
		out = append(out, base+"_gif")
	}
	return
}

// 返り値。MCP では画像も一緒に返す
type pictures struct {
	pngs [][]byte
	info obj
}

func (p pictures) MarshalJSON() ([]byte, error) { return json.Marshal(p.info) }

func (s *session) sprite(p *spriteParams) (any, error) {
	o, err := p.options()
	if err != nil {
		return nil, err
	}
	if p.Preview != "" {
		if err := writable(p.Preview, p.Overwrite, ".gif"); err != nil {
			return nil, err
		}
	}
	if o.out != "" {
		if o.out, err = filepath.Abs(o.out); err != nil {
			return nil, err
		}
		if st, err := os.Stat(o.out); err == nil && !st.IsDir() {
			return nil, errors.New(T("out にはフォルダを指定してください: ") + o.out)
		}
		for _, v := range o.variants {
			for _, H := range o.Sizes {
				for _, list := range o.sheets() {
					for _, x := range newSheetFile(&o, v, H, list).outputs(&o.sheetSpec) {
						if _, err := os.Stat(x); err == nil && !p.Overwrite {
							return nil, errors.New(T("すでにあります。上書きするなら overwrite を true にしてください: ") + x)
						}
					}
				}
			}
		}
	}
	if err := s.gl(); err != nil {
		return nil, err
	}
	m := s.m
	if s.r.m != m {
		err = s.r.setModel(m, false)
	} else {
		err = s.r.syncTextures(false)
	}
	if err != nil {
		s.r.m = nil // 次は最初から送り直す
		return nil, err
	}
	var custom *pose
	if p.Pose {
		custom = m.getPose()
	}
	now := [2][]vec3{slices.Clone(m.t), slices.Clone(m.s)}
	turn := slices.Clone(m.q)
	defer func() {
		copy(m.t, now[0])
		copy(m.s, now[1])
		copy(m.q, turn)
		m.dirty, m.overlay = true, nil
	}()
	wait, err := capture(s.r, m, o, custom, func(string) {})
	if err != nil {
		return nil, err
	}
	files, err := wait()
	if err != nil {
		return nil, err
	}

	sheets := []obj{}
	for _, f := range files {
		w, h := f.size()
		var ids []string
		for _, mo := range f.motions {
			ids = append(ids, mo.id)
		}
		x := obj{"variant": f.variant, "height": f.tall, "motions": ids, "cell": []int{f.cw, f.ch}, "size": []int{w, h}}
		if o.out != "" {
			list := f.outputs(&o.sheetSpec)
			for i, p := range list {
				if filepath.Ext(p) == "" { // フォルダだと分かるようにする
					list[i] += string(filepath.Separator)
				}
			}
			x["files"] = list
		}
		sheets = append(sheets, x)
	}
	var names []string
	for _, d := range o.Dirs {
		names = append(names, dirName(d))
	}
	out := pictures{info: obj{"sheets": sheets, "dirs": names}}
	if p.Preview != "" {
		path, err := filepath.Abs(p.Preview)
		if err == nil {
			err = savePreview(path, files, &o)
		}
		if err != nil {
			return nil, err
		}
		out.info["preview"] = path
	}
	// 画像で返すのは、見やすい大きさのものを 4 枚まで。長過ぎるものは入る所まで
	shown, cropped := []int{}, []int{}
	for i, f := range files {
		w, h := f.size()
		if f.tall != o.showSize() || len(shown) == 4 {
			continue
		}
		im := f.im
		if max(w, h) > maxShown {
			im, cropped = im.SubImage(image.Rect(0, 0, maxShown, maxShown)).(*image.NRGBA), append(cropped, i)
		}
		b, err := encodePNG(onPlain(im, min(4, max(1, 1024/max(w, h)))))
		if err != nil {
			return nil, err
		}
		shown, out.pngs = append(shown, i), append(out.pngs, b)
	}
	out.info["shown"] = shown
	out.info["note"] = T("shown は、画像で返したシートの番号 (sheets の 0 から)。見やすいように拡大して背景色を付けてあり、書き出したファイルの背景は透明")
	if len(cropped) > 0 {
		out.info["cropped"] = cropped
		out.info["note"] = out.info["note"].(string) + T("。cropped は、大き過ぎるので左上だけを返したシート")
	}
	return out, nil
}

// 1 枚ごとの動き
func (o *options) sheets() (out [][]*motion) {
	if o.Joined {
		return [][]*motion{o.motions}
	}
	for _, mo := range o.motions {
		out = append(out, []*motion{mo})
	}
	return
}

// 見せるのにちょうどよい大きさ。収まる中で一番大きいもの
func (o *options) showSize() int {
	best := slices.Min(o.Sizes)
	for _, H := range o.Sizes {
		if w, h := o.grid(H, len(o.motions)).size(); max(w, h) <= maxShown {
			best = max(best, H)
		}
	}
	return best
}

// 透明の所に背景色を付け、k 倍に拡大する
func onPlain(im *image.NRGBA, k int) *image.NRGBA {
	b := im.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx()*k, b.Dy()*k))
	for y := 0; y < out.Rect.Dy(); y++ {
		for x := 0; x < out.Rect.Dx(); x++ {
			q, c := im.Pix[im.PixOffset(x/k, y/k):], rgb{148, 158, 168}
			if q[3] >= 128 {
				c = rgb(q[:3])
			}
			set(out, x, y, c)
		}
	}
	return out
}

// 確認用の GIF。横に向き (8 つで折り返す)、縦に頭身を並べ、動きを順に見せる
func savePreview(path string, files []*sheetFile, o *options) error {
	H := slices.Max(o.Sizes)
	rows := map[string][]*sheetFile{}
	for _, f := range files {
		if f.tall == H {
			rows[f.variant] = append(rows[f.variant], f)
		}
	}
	first := rows[o.variants[0]][0]
	cw, ch, across := first.cw, first.ch, min(8, len(o.Dirs))
	down := (len(o.Dirs) + across - 1) / across
	w, h := cw*across, ch*down*len(o.variants)
	if max(w, h) > maxGIF {
		return fmt.Errorf(T("確認用の GIF が大き過ぎます (%d x %d)。sizes か dirs を減らしてください"), w, h)
	}
	k := min(o.GIFScale, maxGIF/max(w, h))
	var frames []*image.NRGBA
	out := gif.GIF{}
	for mi, mo := range o.motions {
		if mi > 0 && o.Idle == "only" { // 待機の絵はどの動きでも同じ
			break
		}
		cols, delay := gifTiming(first.play(), mo.seconds)
		out.Delay = append(out.Delay, delay...)
		for _, c := range cols {
			im := image.NewNRGBA(image.Rect(0, 0, w, h))
			for v, name := range o.variants {
				f, part := rows[name][0], mi
				if !o.Joined {
					f, part = rows[name][mi], 0
				}
				for d := range o.Dirs {
					x, y := f.at(part, d, c)
					x1, y1 := d%across*cw, (v*down+d/across)*ch
					for i := 0; i < ch; i++ {
						at := f.im.PixOffset(x, y+i)
						copy(im.Pix[im.PixOffset(x1, y1+i):], f.im.Pix[at:at+cw*4])
					}
				}
			}
			frames = append(frames, im)
		}
	}
	back := o.GIFBack
	if back == "" {
		back = "#d6e2ec" // 濃い色も薄い色も見える背景
	}
	return writeGIF(path, frames, out.Delay, k, back)
}
