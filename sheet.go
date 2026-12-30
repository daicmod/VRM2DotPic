package main

// シートの指定 (コマの大きさ・向き・カメラ・配置・色) と、その保存

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
)

const (
	maxDirs  = 16
	maxCell  = 512
	maxSheet = 16384 // 画像の一辺。これを超えると GPU やゲームエンジンで開けない
)

// GUI とコマンドで共通の指定。プリセットの JSON もこの形
type sheetSpec struct {
	Sizes    []int     `json:"sizes"`    // 身長 px。上半身・顔では、写す範囲の高さ
	Cell     [2]int    `json:"cell"`     // 1 コマの幅と高さ px。0 なら身長に合わせる
	Dirs     []float64 `json:"dirs"`     // 向き (度) を並べる順に。0 = 正面、90 = 画面の右向き、180 = 後ろ
	Elev     float64   `json:"elev"`     // カメラが見下ろす角度
	Framing  string    `json:"framing"`  // full / bust / face
	Frames   int       `json:"frames"`   // 動きのコマ数 (待機を除く)
	Idle     string    `json:"idle"`     // 待機コマの位置。first / middle / none / only (動きなし)
	Swap     bool      `json:"swap"`     // 横に向き、縦にコマを並べる
	Joined   bool      `json:"joined"`   // すべての動きを 1 枚に
	Margin   int       `json:"margin"`   // 外側の余白
	Gap      int       `json:"gap"`      // コマの間
	JSON     bool      `json:"json"`     // Aseprite 形式の JSON を添える
	Split    bool      `json:"split"`    // 1 コマずつの PNG も書く
	GIF      bool      `json:"gif"`      // 動く GIF も書く
	GIFScale int       `json:"gifScale"` // GIF の拡大率
	GIFBack  string    `json:"gifBack"`  // GIF の背景 "#rrggbb"。空なら透明
	Palette  string    `json:"palette"`  // 色を固定するパレットのファイル
	Prefix   string    `json:"prefix"`   // ファイル名の頭に付ける文字
}

type preset struct {
	id, name string
	spec     sheetSpec
}

func standard() sheetSpec {
	return sheetSpec{Sizes: []int{48, 64, 96}, Dirs: evenDirs(8), Elev: 10, Framing: "full", Frames: 8, Idle: "first", GIFScale: 2}
}

var presets = func() []preset {
	mk := func(id, name string, f func(s *sheetSpec)) preset {
		s := standard()
		f(&s)
		return preset{id, name, s}
	}
	return []preset{
		mk("standard", "標準 (8 方向)", func(s *sheetSpec) {}),
		mk("rpgmaker", "RPGツクール MV / MZ", func(s *sheetSpec) {
			// 3 列 (足・立ち・足) × 下左右上。$ を付けると 1 枚 1 キャラとして扱われる
			s.Sizes, s.Cell, s.Dirs, s.Frames, s.Idle, s.Prefix = []int{42}, [2]int{48, 48}, []float64{0, 270, 90, 180}, 2, "middle", "$"
		}),
		mk("side", "横スクロール (右向き)", func(s *sheetSpec) {
			s.Sizes, s.Dirs, s.Elev, s.Idle, s.Joined, s.JSON = []int{64}, []float64{90}, 0, "none", true, true
		}),
		mk("topdown", "見下ろし (4 方向)", func(s *sheetSpec) {
			s.Sizes, s.Dirs, s.Elev = []int{48}, []float64{0, 270, 90, 180}, 35
		}),
		mk("quarter", "クォータービュー (斜め 4 方向)", func(s *sheetSpec) {
			s.Sizes, s.Dirs, s.Elev = []int{64}, []float64{45, 315, 135, 225}, 30
		}),
		mk("face", "顔アイコン", func(s *sheetSpec) {
			s.Sizes, s.Cell, s.Dirs, s.Elev, s.Framing, s.Idle = []int{88}, [2]int{96, 96}, []float64{0}, 0, "face", "only"
		}),
	}
}()

// 名前かファイルで指定したプリセット
func findPreset(s string) (sheetSpec, error) {
	var ids []string
	for _, p := range presets {
		if p.id == s {
			return p.spec.clone(), nil
		}
		ids = append(ids, p.id)
	}
	if !strings.EqualFold(filepath.Ext(s), ".json") {
		return sheetSpec{}, errors.New(T("プリセットは ") + strings.Join(ids, " ") + T(" か、.json ファイルで指定してください: ") + s)
	}
	b, err := os.ReadFile(s)
	if err != nil {
		return sheetSpec{}, err
	}
	p := standard()
	p.Sizes, p.Dirs = nil, nil // 標準の配列に上書きで読み込まない
	if err = json.Unmarshal(bytes.TrimPrefix(b, []byte("\ufeff")), &p); err != nil {
		return p, fmt.Errorf("%s: %w", s, err)
	}
	if p.Dirs == nil {
		p.Dirs = evenDirs(8)
	}
	if p.Sizes == nil {
		if p.Sizes = standard().Sizes; p.Cell[1] > 0 {
			p.Sizes = []int{p.fitSize()}
		}
	}
	if p.Palette != "" && !filepath.IsAbs(p.Palette) { // プリセットと同じ場所から探す
		p.Palette = filepath.Join(filepath.Dir(s), p.Palette)
	}
	if _, err = p.check(1); err != nil {
		return p, fmt.Errorf("%s: %w", s, err)
	}
	return p, nil
}

func (s sheetSpec) clone() sheetSpec {
	s.Sizes, s.Dirs = slices.Clone(s.Sizes), slices.Clone(s.Dirs)
	return s
}

func (s sheetSpec) framed() bool { return s.Framing != "full" }

// 身長 H のときの 1 コマの大きさ
func (s sheetSpec) cellFor(H int) (w, h int) {
	switch {
	case s.Cell[1] > 0:
		return s.Cell[0], s.Cell[1]
	case s.framed():
		h = int(math.Ceil(float64(H)/.92/2)) * 2
	case H == 64:
		h = 80
	default:
		h = (H*4/3 + 7) / 8 * 8
	}
	return max(16, h), max(16, h)
}

// 指定したコマに合う身長
func (s sheetSpec) fitSize() int {
	if s.framed() {
		return s.Cell[1] * 92 / 100
	}
	return s.Cell[1] * 3 / 4
}

// 足元の下に空ける幅。見下ろすほど、前に出した足が下にはみ出す
func (s sheetSpec) base(H, ch int) int {
	if s.framed() {
		return 0
	}
	return min(4, max(1, ch/12)) + int(math.Round(float64(H)*.18*math.Max(0, math.Sin(radians(s.Elev))-math.Sin(radians(10)))))
}

// 列ごとの動きのコマ番号。-1 は待機
func (s sheetSpec) steps() (out []int) {
	if s.Idle == "first" || s.Idle == "only" {
		out = append(out, -1)
	}
	for i := 0; i < s.Frames && s.Idle != "only"; i++ {
		if s.Idle == "middle" && i == (s.Frames+1)/2 {
			out = append(out, -1)
		}
		out = append(out, i)
	}
	return
}

// 動きの i コマ目の時刻 (0..1)
func (s sheetSpec) time(i int) float64 {
	if s.Idle == "middle" { // 待機が間に入るので、足を開いた瞬間を撮る
		return (float64(i) + .5) / float64(s.Frames)
	}
	return float64(i) / float64(s.Frames)
}

// 指定を確かめ、固定パレットがあれば読む
func (s sheetSpec) check(motions int) (pal []rgb, err error) {
	bad := func(f string, v ...any) ([]rgb, error) { return nil, fmt.Errorf(f, v...) }
	if !slices.Contains([]string{"full", "bust", "face"}, s.Framing) {
		return bad(T("写す範囲は full, bust, face から選んでください: %s"), s.Framing)
	}
	if !slices.Contains([]string{"first", "middle", "none", "only"}, s.Idle) {
		return bad(T("待機コマは first, middle, none, only から選んでください: %s"), s.Idle)
	}
	if s.Frames < 2 || s.Frames > 32 {
		return bad(T("コマ数は 2〜32 にしてください: %d"), s.Frames)
	}
	if !(s.Elev >= 0 && s.Elev <= 80) {
		return bad(T("カメラの角度は 0〜80 にしてください: %g"), s.Elev)
	}
	if s.Margin < 0 || s.Margin > 64 || s.Gap < 0 || s.Gap > 64 {
		return bad(T("余白とすき間は 0〜64 にしてください"))
	}
	if strings.ContainsAny(s.Prefix, `<>:"/\|?*`) {
		return bad(T("ファイル名に使えない文字があります: %s"), s.Prefix)
	}
	if len(s.Dirs) == 0 || len(s.Dirs) > maxDirs {
		return bad(T("向きは 1〜%d 個にしてください"), maxDirs)
	}
	for i, d := range s.Dirs {
		if !(d >= 0 && d < 360) {
			return bad(T("向きは 0 以上 360 未満にしてください: %g"), d)
		}
		if slices.Contains(s.Dirs[:i], d) {
			return bad(T("同じ向きが 2 つあります: %s"), dirName(d))
		}
	}
	if s.Cell != [2]int{} && (min(s.Cell[0], s.Cell[1]) < 16 || max(s.Cell[0], s.Cell[1]) > maxCell) {
		return bad(T("コマの大きさは 16〜%d にしてください: %dx%d"), maxCell, s.Cell[0], s.Cell[1])
	}
	if len(s.Sizes) == 0 {
		return bad(T("身長を指定してください"))
	}
	for _, H := range s.Sizes {
		if H < 12 || H > 256 {
			return bad(T("身長は 12〜256 にしてください: %d"), H)
		}
		cw, ch := s.cellFor(H)
		if room := ch - s.base(H, ch) - 1; H > room {
			return bad(T("身長 %d が高さ %d のコマに入りません (およそ %d まで)"), H, ch, room)
		}
		g := s.grid(H, max(1, motions))
		if w, h := g.size(); w > maxSheet || h > maxSheet || cw*ch*len(g.steps)*len(g.dirs) > 32<<20 {
			return bad(T("シートが大き過ぎます (%d x %d)。身長・コマ数・向き・動きを減らしてください"), w, h)
		}
	}
	if err := s.checkGIF(); err != nil {
		return nil, err
	}
	if s.Palette != "" {
		return loadPalette(s.Palette)
	}
	return nil, nil
}

// ---- 入力の読み取り (コマンドと GUI で共通) ----

func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(" ,、\t　", r) })
}

func parseSizes(in []string) (out []int, err error) {
	for _, s := range in {
		n, e := strconv.Atoi(s)
		if e != nil || n < 12 || n > 256 {
			return nil, errors.New(T("身長は 12〜256 の整数にしてください: ") + s)
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		return nil, errors.New(T("身長を指定してください"))
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// "48x64" か "64"。"auto" と空欄は自動
func parseCell(s string) (c [2]int, err error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || s == "auto" || s == "自動" {
		return
	}
	a, b, two := strings.Cut(strings.ReplaceAll(s, "×", "x"), "x")
	if !two {
		b = a
	}
	w, e1 := strconv.Atoi(strings.TrimSpace(a))
	h, e2 := strconv.Atoi(strings.TrimSpace(b))
	if e1 != nil || e2 != nil || min(w, h) < 16 || max(w, h) > maxCell {
		return c, fmt.Errorf(T("コマの大きさは 48x64 のように、16〜%d で指定してください: %s"), maxCell, s)
	}
	return [2]int{w, h}, nil
}

func evenDirs(n int) (out []float64) {
	if n == 2 {
		return []float64{90, 270} // 横向きの左右
	}
	for i := 0; i < n; i++ {
		out = append(out, 360*float64(i)/float64(n))
	}
	return
}

var dirNames = [8][2]string{{"down", "下"}, {"downright", "右下"}, {"right", "右"}, {"upright", "右上"}, {"up", "上"}, {"upleft", "左上"}, {"left", "左"}, {"downleft", "左下"}}

// 画面のどちらを向くか。ファイル名とタグに使う
func dirName(d float64) string {
	if i := d / 45; i == math.Trunc(i) && i >= 0 && i < 8 {
		return dirNames[int(i)][0]
	}
	return "d" + strconv.FormatFloat(d, 'f', -1, 64)
}

func dirLabel(d float64) string {
	if i := d / 45; i == math.Trunc(i) && i >= 0 && i < 8 {
		if lang != "ja" {
			return dirNames[int(i)][0]
		}
		return dirNames[int(i)][1]
	}
	return strconv.FormatFloat(d, 'f', -1, 64)
}

// 方向の数 (1 2 4 8 16) か、並べる順に名前・角度
func parseDirs(in []string) (out []float64, err error) {
	if len(in) == 1 && slices.Contains([]string{"1", "2", "4", "8", "16"}, in[0]) {
		n, _ := strconv.Atoi(in[0])
		return evenDirs(n), nil
	}
next:
	for _, s := range in {
		for i, n := range dirNames {
			if strings.EqualFold(s, n[0]) || s == n[1] {
				out = append(out, float64(i)*45)
				continue next
			}
		}
		d, e := strconv.ParseFloat(s, 64)
		if e != nil || !(d >= 0 && d < 360) {
			return nil, errors.New(T("向きは 1 2 4 8 16 か、down left right up downright などの名前、0〜359 の角度で指定してください: ") + s)
		}
		out = append(out, d)
	}
	if len(out) == 0 || len(out) > maxDirs {
		return nil, fmt.Errorf(T("向きは 1〜%d 個にしてください"), maxDirs)
	}
	return out, nil
}

// ---- パレット ----

// GIMP の .gpl、1 行 1 色の .hex、使う色を並べた .png
func loadPalette(path string) (out []rgb, err error) {
	seen := map[rgb]bool{}
	add := func(c rgb) {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	fail := func(s string) ([]rgb, error) { return nil, fmt.Errorf("%s: %s", path, s) }
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".png":
		p, err := readImage(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		for i := 0; i < len(p.rgba) && len(out) <= 256; i += 4 {
			if p.rgba[i+3] > 127 {
				add(rgb(p.rgba[i : i+3]))
			}
		}
	case ".gpl", ".hex":
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		lines := strings.Split(strings.TrimPrefix(string(b), "\ufeff"), "\n")
		if ext == ".gpl" {
			if strings.TrimSpace(lines[0]) != "GIMP Palette" {
				return fail(T("GIMP のパレットではありません"))
			}
			lines = lines[1:]
		}
		for _, s := range lines {
			if s = strings.TrimSpace(s); s == "" || s[0] == ';' {
				continue
			}
			if ext == ".hex" {
				n, e := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
				if e != nil || len(strings.TrimPrefix(s, "#")) != 6 {
					return fail(T("色を読めません: ") + s)
				}
				add(rgb{uint8(n >> 16), uint8(n >> 8), uint8(n)})
				continue
			}
			if s[0] == '#' || strings.HasPrefix(s, "Name:") || strings.HasPrefix(s, "Columns:") {
				continue
			}
			var c rgb
			f := strings.Fields(s)
			for i := range c {
				if len(f) < 3 {
					return fail(T("色を読めません: ") + s)
				}
				n, e := strconv.ParseUint(f[i], 10, 8)
				if e != nil {
					return fail(T("色を読めません: ") + s)
				}
				c[i] = uint8(n)
			}
			add(c)
		}
	default:
		return fail(T("パレットは .gpl / .hex / .png で指定してください"))
	}
	if len(out) < 2 || len(out) > 256 {
		return fail(T("パレットは 2〜256 色にしてください"))
	}
	return out, nil
}

func (c rgb) lab() [3]float32 {
	return toLab(float32(c[0])/255, float32(c[1])/255, float32(c[2])/255)
}

// ---- 配置と保存 ----

type grid struct {
	cw, ch, margin, gap int
	swap                bool
	idle                string
	steps               []int
	dirs                []float64
	motions             int // 1 枚に並ぶ動きの数
}

func (s sheetSpec) grid(H, motions int) grid {
	if !s.Joined {
		motions = 1
	}
	cw, ch := s.cellFor(H)
	return grid{cw, ch, s.Margin, s.Gap, s.Swap, s.Idle, s.steps(), s.Dirs, motions}
}

func (g grid) size() (w, h int) {
	x, y := len(g.steps), len(g.dirs)*g.motions
	if g.swap {
		x, y = y, x
	}
	return x*(g.cw+g.gap) - g.gap + 2*g.margin, y*(g.ch+g.gap) - g.gap + 2*g.margin
}

// mo 番目の動きの、d 番目の向き、f 列目のコマの左上
func (g grid) at(mo, d, f int) (x, y int) {
	x, y = f, mo*len(g.dirs)+d
	if g.swap {
		x, y = y, x
	}
	return g.margin + x*(g.cw+g.gap), g.margin + y*(g.ch+g.gap)
}

// 1 周の再生で見せる列の順番
func (g grid) play() (out []int) {
	for f, s := range g.steps {
		if s >= 0 || g.idle != "first" {
			out = append(out, f)
		}
	}
	if g.idle == "middle" { // 足・立ち・足・立ち と往復する
		for f := len(g.steps) - 2; f > 0; f-- {
			out = append(out, f)
		}
	}
	return
}

// 書き出し中のシート 1 枚
type sheetFile struct {
	grid
	path    string
	variant string
	tall    int // 身長 px
	motions []*motion
	pivot   [2]int // 足元 (コマの中の位置)
	im      *image.NRGBA
	left    atomic.Int32 // まだ描き終わっていない動き
	failed  atomic.Bool
}

func newSheetFile(o *options, variant string, H int, motions []*motion) *sheetFile {
	name := fmt.Sprintf("%s%s_%dpx", o.Prefix, variant, H)
	switch {
	case len(motions) > 1:
		name += "_all"
	case motions[0] != walk:
		name += "_" + motions[0].id
	}
	f := &sheetFile{grid: o.grid(H, len(motions)), path: filepath.Join(o.out, name+"_sheet.png"), variant: variant, tall: H, motions: motions}
	w, h := f.size()
	f.im = image.NewNRGBA(image.Rect(0, 0, w, h))
	f.left.Store(int32(len(motions)))
	return f
}

// 出力先がなければ、画像を f.im に残すだけ
func (f *sheetFile) save(o *options) error {
	if o.out == "" {
		return nil
	}
	b, err := encodePNG(f.im)
	if err != nil {
		return err
	}
	if err = os.WriteFile(f.path, b, 0o644); err != nil {
		return err
	}
	if o.JSON {
		if err = f.saveAseprite(); err != nil {
			return err
		}
	}
	if o.Split {
		if err = f.saveFrames(); err != nil {
			return err
		}
	}
	if o.GIF {
		return f.saveGIFs(&o.sheetSpec)
	}
	return nil
}

func (f *sheetFile) saveFrames() error {
	dir := strings.TrimSuffix(f.path, "_sheet.png") + "_frames"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for m, mo := range f.motions {
		for d, az := range f.dirs {
			for c := range f.steps {
				x, y := f.at(m, d, c)
				one := image.NewNRGBA(image.Rect(0, 0, f.cw, f.ch))
				for i := 0; i < f.ch; i++ {
					copy(one.Pix[i*one.Stride:(i+1)*one.Stride], f.im.Pix[f.im.PixOffset(x, y+i):])
				}
				b, err := encodePNG(one)
				if err == nil {
					err = os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s_%s_%02d.png", mo.id, dirName(az), c)), b, 0o644)
				}
				if err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Aseprite の「Export Sprite Sheet」(Array 形式) と同じ形の JSON
func (f *sheetFile) saveAseprite() error {
	type point struct {
		X int `json:"x"`
		Y int `json:"y"`
	}
	type size struct {
		W int `json:"w"`
		H int `json:"h"`
	}
	type box struct {
		point
		size
	}
	type frame struct {
		Filename         string `json:"filename"`
		Frame            box    `json:"frame"`
		Rotated          bool   `json:"rotated"`
		Trimmed          bool   `json:"trimmed"`
		SpriteSourceSize box    `json:"spriteSourceSize"`
		SourceSize       size   `json:"sourceSize"`
		Duration         int    `json:"duration"`
	}
	type tag struct {
		Name      string `json:"name"`
		From      int    `json:"from"`
		To        int    `json:"to"`
		Direction string `json:"direction"`
	}
	type key struct {
		Frame  int   `json:"frame"`
		Bounds box   `json:"bounds"`
		Pivot  point `json:"pivot"`
	}
	type slice struct {
		Name  string `json:"name"`
		Color string `json:"color"`
		Keys  []key  `json:"keys"`
	}
	type meta struct {
		App       string  `json:"app"`
		Version   string  `json:"version"`
		Image     string  `json:"image"`
		Format    string  `json:"format"`
		Size      size    `json:"size"`
		Scale     string  `json:"scale"`
		FrameTags []tag   `json:"frameTags"`
		Slices    []slice `json:"slices"`
	}
	w, h := f.size()
	cell := box{size: size{f.cw, f.ch}}
	out := struct {
		Frames []frame `json:"frames"`
		Meta   meta    `json:"meta"`
	}{Meta: meta{App: "https://github.com/daicmod/VRM2DotPic", Version: "1.0", Image: filepath.Base(f.path), Format: "RGBA8888", Size: size{w, h}, Scale: "1",
		Slices: []slice{{"pivot", "#0000ffff", []key{{0, cell, point{f.pivot[0], f.pivot[1]}}}}}}}
	for m, mo := range f.motions {
		ms := max(1, int(math.Round(mo.seconds*1000/float64(len(f.play())))))
		for d, az := range f.dirs {
			from := len(out.Frames)
			for c := range f.steps {
				x, y := f.at(m, d, c)
				out.Frames = append(out.Frames, frame{fmt.Sprintf("%s_%s_%02d", mo.id, dirName(az), c), box{point{x, y}, cell.size}, false, false, cell, cell.size, ms})
			}
			t := tag{mo.id + "_" + dirName(az), from, len(out.Frames) - 1, "forward"}
			switch f.idle {
			case "middle":
				t.Direction = "pingpong"
			case "first", "only":
				if m == 0 { // 待機の絵はどの動きでも同じなので、名前は 1 回だけ付ける
					out.Meta.FrameTags = append(out.Meta.FrameTags, tag{"stand_" + dirName(az), from, from, "forward"})
				}
				t.From++
			}
			if t.From <= t.To {
				out.Meta.FrameTags = append(out.Meta.FrameTags, t)
			}
		}
	}
	return saveJSON(strings.TrimSuffix(f.path, ".png")+".json", out)
}
