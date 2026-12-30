package main

// 自前の GUI 部品。毎フレーム全部を描き直す方式 (immediate mode)

import (
	"math"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

type rect struct{ x, y, w, h float64 }

func (r rect) has(x, y float64) bool { return x >= r.x && y >= r.y && x < r.x+r.w && y < r.y+r.h }
func (r rect) inset(d float64) rect  { return rect{r.x + d, r.y + d, r.w - 2*d, r.h - 2*d} }
func (r rect) and(o rect) rect {
	x, y := math.Max(r.x, o.x), math.Max(r.y, o.y)
	return rect{x, y, math.Max(0, math.Min(r.x+r.w, o.x+o.w)-x), math.Max(0, math.Min(r.y+r.h, o.y+o.h)-y)}
}

// 左から w だけ切り取る
func (r *rect) cut(w float64) rect { a := rect{r.x, r.y, w, r.h}; r.x += w; r.w -= w; return a }

// n 等分した列
func (r rect) cols(n int, gap float64) []rect {
	out, w := make([]rect, n), (r.w-gap*float64(n-1))/float64(n)
	for i := range out {
		out[i] = rect{r.x + float64(i)*(w+gap), r.y, w, r.h}
	}
	return out
}

type tone uint32 // 0xRRGGBBAA

const (
	cBack   tone = 0x1E2026FF
	cPanel  tone = 0x272A32FF
	cField  tone = 0x1A1C21FF
	cButton tone = 0x393E4AFF
	cHover  tone = 0x474E5DFF
	cLine   tone = 0x454B58FF
	cText   tone = 0xE6E9EFFF
	cDim    tone = 0x9AA2B1FF
	cOff    tone = 0x666D7AFF
	cAccent tone = 0x4C8DFFFF
	cPick   tone = 0x2F4C7DFF
	cView   tone = 0x30333BFF
	cClear  tone = 0
)

func rgbColor(c [3]float64) tone {
	v := tone(255)
	for i := range c {
		v |= tone(clamp(c[i], 0, 1)*255+.5) << (24 - 8*i)
	}
	return v
}

type input struct {
	x, y                    float64
	down, pressed, released [3]bool // 左, 右, 中
	double, shift, ctrl     bool
	wheel                   float64
	keys                    []int
	chars                   []rune
}

// ---- 描画 ----

const uiVert = `#version 330
uniform vec2 u_size; in vec2 in_pos; in vec4 in_a; in vec4 in_b; in vec4 in_color;
out vec4 a; out vec4 b; out vec4 c;
void main(){ gl_Position=vec4(in_pos.x/u_size.x*2.-1.,1.-in_pos.y/u_size.y*2.,0,1); a=in_a; b=in_b; c=in_color; }`

// b.w: 0=角丸の四角 (a.xy=中心からの位置 a.zw=半分の大きさ b.x=丸み b.y=枠の太さ) 1=文字 2=画像
const uiFrag = `#version 330
uniform sampler2D u_tex; in vec4 a; in vec4 b; in vec4 c; out vec4 o;
void main(){
  o=c;
  if(b.w>1.5) o*=texture(u_tex,a.xy);
  else if(b.w>.5) o.a*=texture(u_tex,a.xy).r;
  else {
    vec2 q=abs(a.xy)-a.zw+b.x;
    float d=length(max(q,0.))+min(max(q.x,q.y),0.)-b.x;
    float k=clamp(.5-d,0.,1.);
    if(b.y>0.) k*=clamp(d+b.y+.5,0.,1.);
    o.a*=k;
  }
}`

type vertex struct {
	x, y  float32
	a, b  [4]float32
	color [4]uint8
}
type batch struct {
	tex      uint32
	clip     rect
	from, to int
}
type glyphKey struct {
	r    rune
	bold bool
}
type glyph struct {
	u, v, w, h float32 // 文字画像の中の位置 (画素)
	adv        float64
}

const glyphSize = 1024

type ui struct {
	in      input
	w, h    float64
	k       float64 // 画面の拡大率 (96dpi で 1)
	prog    *program
	vao     uint32
	vbo     uint32
	verts   []vertex
	batches []batch
	clip    rect

	font      [2]uintptr
	dc        uintptr
	bits      []uint8
	bitW      int
	bitH      int
	glyphs    map[glyphKey]glyph
	atlas     texture
	fontGroup group
	gx, gy    int
	line      float64 // 行の高さ
	fullAtlas bool

	at           rect // これから部品を置く場所 (幅は固定、下へ進む)
	active       string
	focus        string
	buf          []rune
	caret        int
	mark         int // 選択の反対側の端
	flush        bool
	nextTab      bool
	again        bool // もう 1 フレーム描く
	scroll       map[string]float64
	extent       map[string]float64
	grab         float64
	menu         []menuItem
	menuAt       rect
	menuNew      bool
	inMenu       bool
	tip          string
	caretXY      [2]float64
	seen         map[string][2]rect // 自動テスト用: 部品の位置と、見えている範囲
	short, drawn map[string]bool    // 自動テスト用: 入り切らなかった文字と、描いた文字
	focusSeen    bool
}

type menuItem struct {
	text, key string
	on        bool
	do        func()
}

func newUI() (*ui, error) {
	u := &ui{scroll: map[string]float64{}, extent: map[string]float64{}}
	var err error
	if u.prog, err = newProgram(uiVert, uiFrag, "in_pos", "in_a", "in_b", "in_color"); err != nil {
		return nil, err
	}
	u.vao, u.vbo = gen(glGenVertexArrays), gen(glGenBuffers)
	glBindVertexArray.call(uintptr(u.vao))
	glBindBuffer.call(arrayBuf, uintptr(u.vbo))
	stride := unsafe.Sizeof(vertex{})
	for i, a := range [][4]uintptr{{2, floatT, 0, 0}, {4, floatT, 0, 8}, {4, floatT, 0, 24}, {4, ubyteT, 1, 40}} {
		glEnableVertexAttrib.call(uintptr(i))
		glVertexAttribPointer.call(uintptr(i), a[0], a[1], a[2], stride, a[3])
	}
	return u, nil
}

var gdiCall = func() func(name string, a ...uintptr) uintptr {
	cache := map[string]*syscall.LazyProc{}
	return func(name string, a ...uintptr) uintptr {
		p := cache[name]
		if p == nil {
			p = gdi.NewProc(name)
			cache[name] = p
		}
		r, _, _ := p.Call(a...)
		return r
	}
}()

func (u *ui) setScale(k float64) {
	if u.k == k {
		return
	}
	u.k = k
	for i, weight := range []uintptr{400, 600} {
		if u.font[i] != 0 {
			gdiCall("DeleteObject", u.font[i])
		}
		name, _ := syscall.UTF16PtrFromString(uiFont())
		size := int32(-math.Round(14 * k))
		u.font[i], _, _ = gdi.NewProc("CreateFontW").Call(uintptr(size), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 4, 0, uintptr(unsafe.Pointer(name)))
	}
	if u.dc != 0 {
		gdiCall("DeleteDC", u.dc)
	}
	u.dc = gdiCall("CreateCompatibleDC", 0)
	u.bitW, u.bitH = int(48*k), int(28*k)
	head := struct {
		size          uint32
		w, h          int32
		planes, depth uint16
		rest          [6]uint32
	}{size: 40, w: int32(u.bitW), h: -int32(u.bitH), planes: 1, depth: 32}
	var bits unsafe.Pointer
	bmp, _, _ := gdi.NewProc("CreateDIBSection").Call(u.dc, uintptr(unsafe.Pointer(&head)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	u.bits = unsafe.Slice((*uint8)(bits), u.bitW*u.bitH*4)
	gdiCall("SelectObject", u.dc, bmp)
	gdiCall("SetTextColor", u.dc, 0xFFFFFF)
	gdiCall("SetBkMode", u.dc, 1)
	u.line = math.Round(20 * k)
	u.resetGlyphs()
}

func (u *ui) resetGlyphs() {
	u.fontGroup.release()
	defer recordTo(&u.fontGroup)()
	u.glyphs, u.gx, u.gy = map[glyphKey]glyph{}, 1, 1
	u.atlas = newTexture(glyphSize, glyphSize, 0x8229, redFmt, ubyteT, linearF, nil)
}

func (u *ui) glyph(r rune, bold bool) glyph {
	key := glyphKey{r, bold}
	if g, ok := u.glyphs[key]; ok {
		return g
	}
	s := utf16.Encode([]rune{r})
	f := 0
	if bold {
		f = 1
	}
	gdiCall("SelectObject", u.dc, u.font[f])
	var size [2]int32
	gdi.NewProc("GetTextExtentPoint32W").Call(u.dc, uintptr(unsafe.Pointer(&s[0])), uintptr(len(s)), uintptr(unsafe.Pointer(&size)))
	clear(u.bits)
	const pad = 2 // はみ出す字形のため
	gdi.NewProc("TextOutW").Call(u.dc, pad, 0, uintptr(unsafe.Pointer(&s[0])), uintptr(len(s)))
	gdiCall("GdiFlush")
	w, h := min(int(size[0])+2*pad, u.bitW), min(int(size[1]), u.bitH)
	g := glyph{w: float32(w), h: float32(h), adv: float64(size[0])}
	if u.gx+w+1 > glyphSize {
		u.gx, u.gy = 1, u.gy+u.bitH+1
	}
	if u.gy+u.bitH+1 > glyphSize {
		u.fullAtlas = true // 次のフレームで作り直す
		return g
	}
	b := make([]uint8, max(1, w*h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			b[y*w+x] = u.bits[(y*u.bitW+x)*4+1]
		}
	}
	g.u, g.v = float32(u.gx), float32(u.gy)
	if w > 0 && h > 0 {
		u.atlas.use(7)
		glTexSubImage2D.call(tex2D, 0, uintptr(u.gx), uintptr(u.gy), uintptr(w), uintptr(h), redFmt, ubyteT, uintptr(unsafe.Pointer(&b[0])))
	}
	u.gx += w + 1
	u.glyphs[key] = g
	return g
}

func (u *ui) begin(w, h int) {
	u.w, u.h, u.verts, u.batches = float64(w), float64(h), u.verts[:0], u.batches[:0]
	u.clip, u.tip, u.again, u.focusSeen = rect{0, 0, u.w, u.h}, "", false, false
	if u.fullAtlas {
		u.fullAtlas = false
		u.resetGlyphs()
		u.again = true
	}
}

func (u *ui) quad(tex uint32, p [4][2]float64, a [4][4]float32, b [4]float32, c tone) {
	if n := len(u.batches); n == 0 || u.batches[n-1].clip != u.clip || tex != 0 && u.batches[n-1].tex != 0 && u.batches[n-1].tex != tex {
		u.batches = append(u.batches, batch{tex, u.clip, len(u.verts), len(u.verts)})
	} else if tex != 0 {
		u.batches[n-1].tex = tex
	}
	col := [4]uint8{uint8(c >> 24), uint8(c >> 16), uint8(c >> 8), uint8(c)}
	for _, i := range [6]int{0, 1, 2, 2, 1, 3} {
		u.verts = append(u.verts, vertex{float32(p[i][0]), float32(p[i][1]), a[i], b, col})
	}
	u.batches[len(u.batches)-1].to = len(u.verts)
}

func corners(r rect) [4][2]float64 {
	return [4][2]float64{{r.x, r.y}, {r.x + r.w, r.y}, {r.x, r.y + r.h}, {r.x + r.w, r.y + r.h}}
}

// 角丸の四角。border > 0 なら枠だけ
func (u *ui) box(r rect, c tone, radius, border float64) {
	if c&255 == 0 || r.w <= 0 || r.h <= 0 {
		return
	}
	hw, hh := r.w/2, r.h/2
	var a [4][4]float32
	p := corners(r.inset(-1))
	for i := range a {
		a[i] = [4]float32{float32(p[i][0] - r.x - hw), float32(p[i][1] - r.y - hh), float32(hw), float32(hh)}
	}
	u.quad(0, p, a, [4]float32{float32(math.Min(radius, math.Min(hw, hh))), float32(border)}, c)
}

func (u *ui) segment(x0, y0, x1, y1, width float64, c tone) {
	dx, dy := x1-x0, y1-y0
	l := math.Hypot(dx, dy)
	if l < .5 {
		return
	}
	dx, dy = dx/l, dy/l
	hw, hh := l/2+width/2, width/2
	var p [4][2]float64
	var a [4][4]float32
	for i, s := range [4][2]float64{{-1, -1}, {1, -1}, {-1, 1}, {1, 1}} {
		s[0] *= hw + 1
		s[1] *= hh + 1
		p[i] = [2]float64{(x0+x1)/2 + s[0]*dx - s[1]*dy, (y0+y1)/2 + s[0]*dy + s[1]*dx}
		a[i] = [4]float32{float32(s[0]), float32(s[1]), float32(hw), float32(hh)}
	}
	u.quad(0, p, a, [4]float32{float32(hh)}, c)
}

func (u *ui) dot(x, y, r float64, c tone) { u.box(rect{x - r, y - r, r * 2, r * 2}, c, r, 0) }

// 画像の一部 (0..1) を描く
func (u *ui) image(t texture, r rect, u0, v0, u1, v1 float64) {
	a := [4][4]float32{{float32(u0), float32(v0)}, {float32(u1), float32(v0)}, {float32(u0), float32(v1)}, {float32(u1), float32(v1)}}
	u.quad(t.id, corners(r), a, [4]float32{0, 0, 0, 2}, 0xFFFFFFFF)
}

func (u *ui) width(s string, bold bool) (w float64) {
	for _, r := range s {
		w += u.glyph(r, bold).adv
	}
	return
}

func (u *ui) text(x, y float64, s string, c tone, bold bool) float64 {
	if u.drawn != nil {
		u.drawn[s] = true
	}
	x, y = math.Round(x), math.Round(y)
	for _, r := range s {
		g := u.glyph(r, bold)
		if g.w > 0 && r != ' ' && r != '　' {
			var a [4][4]float32
			for i, k := range [4][2]float32{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
				a[i] = [4]float32{(g.u + g.w*k[0]) / glyphSize, (g.v + g.h*k[1]) / glyphSize}
			}
			u.quad(u.atlas.id, corners(rect{x - 2, y, float64(g.w), float64(g.h)}), a, [4]float32{0, 0, 0, 1}, c)
		}
		x += g.adv
	}
	return x
}

// 幅に収まらない分は … にする
func (u *ui) fit(s string, w float64) string {
	if u.width(s, false) <= w {
		return s
	}
	if u.short != nil {
		u.short[s] = true
	}
	x, dots := 0., u.glyph('…', false).adv
	for i, r := range s {
		if x += u.glyph(r, false).adv; x+dots > w {
			return s[:i] + "…"
		}
	}
	return s
}

func (u *ui) label(r rect, s string, c tone) {
	u.text(r.x, r.y+(r.h-u.line)/2, u.fit(s, r.w), c, false)
}

func (u *ui) center(r rect, s string, c tone) {
	s = u.fit(s, r.w)
	u.text(r.x+(r.w-u.width(s, false))/2, r.y+(r.h-u.line)/2, s, c, false)
}

func (u *ui) end() {
	glDisable.call(0x0B71)
	glDisable.call(0x0B44)
	glEnable.call(0x0BE2)
	glEnable.call(0x0C11)
	glBlendFuncSeparate.call(0x0302, 0x0303, 1, 0x0303)
	u.prog.use()
	u.prog.int("u_tex", 0)
	u.prog.float("u_size", u.w, u.h)
	glBindVertexArray.call(uintptr(u.vao))
	glBindBuffer.call(arrayBuf, uintptr(u.vbo))
	if len(u.verts) > 0 {
		glBufferData.call(arrayBuf, uintptr(len(u.verts))*unsafe.Sizeof(vertex{}), uintptr(unsafe.Pointer(&u.verts[0])), 0x88E0)
	}
	for _, b := range u.batches {
		if b.clip.w < 1 || b.clip.h < 1 {
			continue
		}
		x, y := math.Floor(b.clip.x), math.Floor(b.clip.y)
		w, h := math.Ceil(b.clip.x+b.clip.w)-x, math.Ceil(b.clip.y+b.clip.h)-y
		glScissor.call(uintptr(int(x)), uintptr(int(u.h-y-h)), uintptr(int(w)), uintptr(int(h)))
		glActiveTexture.call(0x84C0)
		glBindTexture.call(tex2D, uintptr(b.tex))
		glDrawArrays.call(4, uintptr(b.from), uintptr(b.to-b.from))
	}
	glDisable.call(0x0C11)
	glDisable.call(0x0BE2)
}

// ---- 部品 ----

// 下へ h 進めて、その行の範囲を返す。h は 96dpi での値
func (u *ui) row(h float64) rect {
	r := rect{u.at.x, u.at.y, u.at.w, math.Round(h * u.k)}
	u.at.y += r.h + math.Round(4*u.k)
	return r
}

func (u *ui) gap(h float64) { u.at.y += math.Round(h * u.k) }

func (u *ui) hot(r rect) bool {
	return (len(u.menu) == 0 || u.inMenu) && u.clip.has(u.in.x, u.in.y) && r.has(u.in.x, u.in.y)
}

func (u *ui) note(id string, r rect) {
	if u.seen != nil {
		u.seen[id] = [2]rect{r, u.clip}
	}
}

// 押して離したら true
func (u *ui) click(id string, r rect) bool {
	u.note(id, r)
	if u.in.pressed[0] && u.active == "" && u.hot(r) { // 重なっていれば先に描いた方
		u.active = id
	}
	return u.in.released[0] && u.active == id && u.hot(r)
}

func (u *ui) heading(s string) {
	u.gap(4)
	r := u.row(22)
	u.text(r.x, r.y, s, cText, true)
	u.box(rect{r.x, r.y + r.h - 1, r.w, 1}, cLine, 0, 0)
	u.gap(2)
}

// 折り返しのある文章
func (u *ui) para(s string, c tone) {
	for _, part := range strings.Split(s, "\n") {
		from, word, x := 0, 0, 0.
		flush := func(to int) {
			r := u.row(16)
			u.text(r.x, r.y-2*u.k, part[from:to], c, false)
			from, x = to, 0
		}
		for i, ch := range part {
			a := u.glyph(ch, false).adv
			if ch >= 0x2E80 { // 日本語はどこでも折り返せる
				word = i
			}
			if x+a > u.at.w {
				at := i
				if word > from {
					at = word
				}
				flush(at)
				x = u.width(part[at:i], false)
			}
			if x += a; ch == ' ' {
				word = i + 1
			}
		}
		flush(len(part))
	}
	u.gap(4)
}

func (u *ui) button(id string, r rect, s string, enabled bool) bool {
	return u.toggle(id, r, s, false, enabled)
}

func (u *ui) toggle(id string, r rect, s string, on, enabled bool) bool {
	s, _, _ = strings.Cut(s, "##")
	back, fore := cButton, cText
	if on {
		back = cAccent
	}
	clicked := enabled && u.click(id, r)
	if !enabled {
		fore = cOff
	} else if u.hot(r) && !on {
		back = cHover
		if u.active == id {
			back = cPick
		}
	}
	u.box(r, back, 4*u.k, 0)
	u.center(r.inset(3*u.k), s, fore)
	return clicked
}

func (u *ui) check(id string, r rect, s string, v *bool) bool {
	hit := u.click(id, r)
	if hit {
		*v = !*v
	}
	s0 := math.Round(16 * u.k)
	b := rect{r.x, math.Round(r.y + (r.h-s0)/2), s0, s0}
	if *v {
		u.box(b, cAccent, 3*u.k, 0)
		x, y := b.x, b.y
		u.segment(x+.25*s0, y+.52*s0, x+.43*s0, y+.7*s0, 1.8*u.k, 0xFFFFFFFF)
		u.segment(x+.43*s0, y+.7*s0, x+.76*s0, y+.32*s0, 1.8*u.k, 0xFFFFFFFF)
	} else {
		u.box(b, cField, 3*u.k, 0)
		c := cLine
		if u.hot(r) {
			c = cDim
		}
		u.box(b, c, 3*u.k, 1)
	}
	u.label(rect{r.x + s0 + 6*u.k, r.y, r.w - s0 - 6*u.k, r.h}, s, cText)
	return hit
}

func (u *ui) selection() (int, int) { return min(u.caret, u.mark), max(u.caret, u.mark) }

func (u *ui) insert(s []rune) {
	a, b := u.selection()
	u.buf = append(append(append([]rune{}, u.buf[:a]...), s...), u.buf[b:]...)
	u.caret = a + len(s)
	u.mark = u.caret
}

// 1 行の文字入力。確定 (Enter・Tab・外をクリック) すると true。live なら打つたびに true
func (u *ui) edit(id string, r rect, value, hint string, live bool) (string, bool) {
	u.note(id, r)
	pad := 6 * u.k
	inner := rect{r.x + pad, r.y, r.w - 2*pad, r.h}
	pick := func(x float64) int {
		for i, ch := range u.buf {
			if a := u.glyph(ch, false).adv; x < a/2 {
				return i
			} else {
				x -= a
			}
		}
		return len(u.buf)
	}
	done := false
	if u.nextTab && u.focus == "" {
		u.focus, u.nextTab = id, false
		u.buf = []rune(value)
		u.caret, u.mark = len(u.buf), 0
	}
	if u.in.pressed[0] {
		if u.hot(r) {
			first := u.focus != id
			if first {
				u.focus, u.buf = id, []rune(value)
			}
			u.active = id
			u.caret = pick(u.in.x - inner.x)
			if u.mark = u.caret; first || u.in.double {
				u.caret, u.mark = len(u.buf), 0
				u.active = ""
			}
		} else if u.focus == id {
			done = true
		}
	} else if u.active == id && u.in.down[0] {
		u.caret = pick(u.in.x - inner.x)
	}
	if u.focus != id {
		u.box(r, cField, 4*u.k, 0)
		c := cLine
		if u.hot(r) {
			c = cDim
		}
		u.box(r, c, 4*u.k, 1)
		if value == "" {
			u.label(inner, hint, cOff)
		} else {
			u.label(inner, value, cText)
		}
		return value, false
	}
	u.focusSeen = true
	changed := false
	for _, k := range u.in.keys {
		a, b := u.selection()
		move := func(to int) {
			u.caret = max(0, min(len(u.buf), to))
			if !u.in.shift {
				u.mark = u.caret
			}
		}
		switch {
		case k == 0x0D:
			done = true
		case k == 0x09:
			done, u.nextTab, u.again = true, true, true
			u.in.keys = nil // 次の欄がもう一度受け取らないように
		case k == 0x1B:
			u.focus, u.again = "", true
			return value, false
		case k == 0x25 && !u.in.shift && a != b:
			move(a)
		case k == 0x27 && !u.in.shift && a != b:
			move(b)
		case k == 0x25:
			move(u.caret - 1)
		case k == 0x27:
			move(u.caret + 1)
		case k == 0x24:
			move(0)
		case k == 0x23:
			move(len(u.buf))
		case k == 0x08 || k == 0x2E:
			if a == b {
				if k == 0x08 {
					u.mark = max(0, a-1)
				} else {
					u.mark = min(len(u.buf), a+1)
				}
			}
			u.insert(nil)
			changed = true
		case u.in.ctrl && k == 'A':
			u.mark, u.caret = 0, len(u.buf)
		case u.in.ctrl && (k == 'C' || k == 'X') && a != b:
			setClipboard(string(u.buf[a:b]))
			if k == 'X' {
				u.insert(nil)
				changed = true
			}
		case u.in.ctrl && k == 'V':
			u.insert([]rune(strings.Map(func(r rune) rune {
				if r < 32 {
					return -1
				}
				return r
			}, getClipboard())))
			changed = true
		}
	}
	if !u.in.ctrl && len(u.in.chars) > 0 {
		u.insert(u.in.chars)
		changed = true
	}
	u.box(r, cField, 4*u.k, 0)
	u.box(r, cAccent, 4*u.k, 1)
	old := u.clip
	u.clip = u.clip.and(inner.inset(-2))
	caret := u.width(string(u.buf[:u.caret]), false)
	x := inner.x - math.Max(0, caret-inner.w+2) // 長い文字列はカーソルが見えるようにずらす
	if a, b := u.selection(); a != b {
		x0, x1 := u.width(string(u.buf[:a]), false), u.width(string(u.buf[:b]), false)
		u.box(rect{x + x0, r.y + 4*u.k, x1 - x0, r.h - 8*u.k}, cPick, 0, 0)
	}
	u.text(x, r.y+(r.h-u.line)/2, string(u.buf), cText, false)
	u.box(rect{math.Round(x + caret), r.y + 5*u.k, math.Max(1, math.Round(u.k)), r.h - 10*u.k}, cText, 0, 0)
	u.caretXY = [2]float64{x + caret, r.y}
	u.clip = old
	if done || u.flush {
		u.focus, u.again = "", true
		return string(u.buf), true
	}
	if live && changed {
		return string(u.buf), true
	}
	return value, false
}

// 名前・つまみ・数値の 1 行。変わったら true
func (u *ui) slider(id, name string, v, lo, hi float64, digits int, enabled bool) (float64, bool) {
	return u.wideSlider(id, name, v, lo, hi, lo, hi, digits, enabled)
}

// つまみは lo..hi、数値の入力は least..most まで受け付ける
func (u *ui) wideSlider(id, name string, v, lo, hi, least, most float64, digits int, enabled bool) (float64, bool) {
	r := u.row(24)
	lab := r.cut(math.Round(math.Min(120*u.k, r.w*.32)))
	num := rect{r.x + r.w - 58*u.k, r.y + u.k, 58 * u.k, r.h - 2*u.k}
	r.w -= 68 * u.k
	r.x += 6 * u.k
	c := cText
	if !enabled {
		c = cOff
	}
	u.label(lab, name, c)
	if u.hot(lab) && u.width(name, false) > lab.w {
		u.tip = name
	}
	round := math.Pow(10, float64(digits))
	was, x0, w := v, r.x+6*u.k, r.w-12*u.k
	u.note(id, rect{x0, r.y, w, r.h})
	if enabled {
		if u.in.pressed[0] && u.hot(r) {
			u.active = id
		}
		if u.active == id && u.in.down[0] {
			v = math.Round((lo+clamp((u.in.x-x0)/w, 0, 1)*(hi-lo))*round) / round
		}
	}
	y, track := r.y+r.h/2, 4*u.k
	u.box(rect{x0, y - track/2, w, track}, cField, track/2, 0)
	x := x0 + clamp((v-lo)/(hi-lo), 0, 1)*w
	zero := x0 + clamp(-lo/(hi-lo), 0, 1)*w
	if enabled {
		u.box(rect{math.Min(x, zero), y - track/2, math.Abs(x - zero), track}, cAccent, track/2, 0)
		size := 6.
		if u.hot(r) || u.active == id {
			size = 7
		}
		u.dot(x, y, size*u.k, cText)
		if s, ok := u.edit(id+"#", num, strconv.FormatFloat(v, 'f', digits, 64), "", false); ok {
			if n, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil && n == n {
				v = clamp(n, least, most)
			}
		}
	} else {
		u.box(num, cLine, 4*u.k, 1)
	}
	return v, math.Abs(v-was) > 1e-9 && strconv.FormatFloat(v, 'f', digits, 64) != strconv.FormatFloat(was, 'f', digits, 64)
}

// 縦に長い内容をスクロールできるようにする。返した関数で閉じる
func (u *ui) scrollArea(id string, r rect) func() {
	oldAt, oldClip := u.at, u.clip
	bar := 10 * u.k
	total, off := u.extent[id], u.scroll[id]
	most := math.Max(0, total-r.h)
	if most > 0 && u.hot(r) && u.in.wheel != 0 {
		off -= u.in.wheel * 72 * u.k
		u.in.wheel = 0
	}
	if most > 0 {
		long := math.Max(24*u.k, r.h*r.h/total)
		track := rect{r.x + r.w - bar, r.y, bar, r.h}
		thumb := func() rect { return rect{track.x + 3*u.k, r.y + off/most*(r.h-long), bar - 4*u.k, long} }
		if u.in.pressed[0] && u.hot(track) {
			u.active = id
			if t := thumb(); u.in.y >= t.y && u.in.y < t.y+t.h {
				u.grab = u.in.y - t.y
			} else {
				u.grab = long / 2
			}
		}
		if u.active == id && u.in.down[0] {
			off = (u.in.y - u.grab - r.y) / (r.h - long) * most
		}
		off = clamp(off, 0, most)
		c := cLine
		if u.hot(track) || u.active == id {
			c = cDim
		}
		u.box(thumb(), c, 3*u.k, 0)
	}
	off = math.Round(clamp(off, 0, most))
	u.scroll[id] = off
	u.clip = u.clip.and(rect{r.x, r.y, r.w - bar, r.h})
	start := r.y - off
	u.at = rect{r.x, start, r.w - bar - 2*u.k, r.h}
	return func() {
		if n := u.at.y - start; math.Abs(n-total) > .5 {
			u.extent[id], u.again = n, true
		}
		u.at, u.clip = oldAt, oldClip
	}
}

// 選べる一覧。draw で 1 行の中身を描く。選び直されたらその番号、なければ -1
func (u *ui) list(id string, r rect, n, selected int, draw func(i int, r rect)) int {
	u.box(r, cField, 4*u.k, 0)
	end := u.scrollArea(id, r.inset(3*u.k))
	hit := -1
	gap := math.Round(4 * u.k)
	for i := 0; i < n; i++ {
		q := u.row(24)
		u.at.y -= gap
		if q.y+q.h < r.y || q.y > r.y+r.h {
			continue
		}
		key := id + strconv.Itoa(i)
		if i == selected {
			u.box(q, cPick, 3*u.k, 0)
		} else if u.hot(q) {
			u.box(q, cButton, 3*u.k, 0)
		}
		draw(i, rect{q.x + 6*u.k, q.y, q.w - 8*u.k, q.h})
		if u.active != id && u.click(key, q) {
			hit = i
		}
	}
	end()
	return hit
}

// 一覧の i 番目が見えるようにする
func (u *ui) reveal(id string, h float64, i int) {
	row := math.Round(24 * u.k)
	y := float64(i) * row
	u.scroll[id] = clamp(u.scroll[id], y+row-h, y)
}

// at の下 (入らなければ上) に選択肢を出す
func (u *ui) openMenu(at rect, items []menuItem) {
	u.menu, u.menuAt, u.menuNew = items, at, true
	u.scroll["menu"] = 0
	u.again = true
}

func (u *ui) drawMenu() (do func()) {
	if len(u.menu) == 0 {
		return
	}
	if u.menuNew { // 開くきっかけになったクリックでは反応しない
		u.menuNew = false
		return
	}
	u.inMenu = true
	defer func() { u.inMenu = false }()
	h, w := math.Round(26*u.k), u.menuAt.w
	for _, m := range u.menu {
		w = math.Max(w, u.width(m.text, false)+u.width(m.key, false)+64*u.k)
	}
	full := h*float64(len(u.menu)) + 8*u.k
	r := rect{math.Max(0, math.Min(u.menuAt.x, u.w-w-4*u.k)), u.menuAt.y + u.menuAt.h + 2*u.k, w, math.Min(full, u.h*.7)}
	if r.y+r.h > u.h {
		r.y = math.Max(0, u.menuAt.y-r.h-2*u.k)
	}
	u.box(r.inset(-3*u.k), 0x00000050, 8*u.k, 0)
	u.box(r, cPanel, 6*u.k, 0)
	u.box(r, cLine, 6*u.k, 1)
	end := u.scrollArea("menu", rect{r.x, r.y + 4*u.k, r.w, r.h - 8*u.k})
	for i, m := range u.menu {
		q := rect{r.x + 4*u.k, u.at.y, r.w - 8*u.k, h}
		u.at.y += h
		if u.hot(q) {
			u.box(q, cPick, 4*u.k, 0)
		}
		if m.on {
			u.dot(q.x+11*u.k, q.y+q.h/2, 3.5*u.k, cAccent)
		}
		u.label(rect{q.x + 22*u.k, q.y, q.w - 22*u.k, q.h}, m.text, cText)
		u.text(q.x+q.w-u.width(m.key, false)-8*u.k, q.y+(q.h-u.line)/2, m.key, cDim, false)
		if u.click("menu"+strconv.Itoa(i), q) {
			do = m.do
		}
	}
	end()
	esc := false
	for _, k := range u.in.keys {
		esc = esc || k == 0x1B
	}
	if do != nil || esc || (u.in.pressed[0] || u.in.pressed[1]) && !r.has(u.in.x, u.in.y) {
		u.menu, u.again = nil, true
		u.active = ""
	}
	return
}

func (u *ui) drawTip() {
	if u.tip != "" && !u.in.down[0] {
		w := u.width(u.tip, false) + 16*u.k
		r := rect{math.Max(0, math.Min(u.in.x+12*u.k, u.w-w)), math.Min(u.in.y+18*u.k, u.h-28*u.k), w, 26 * u.k}
		u.box(r, cField, 4*u.k, 0)
		u.box(r, cLine, 4*u.k, 1)
		u.center(r, u.tip, cText)
	}
}
