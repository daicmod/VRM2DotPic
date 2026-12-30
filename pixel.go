package main

import (
	"fmt"
	"image"
	"math"
	"math/rand"
	"sync"
)

const (
	scaleK  = 8     // 縮小前の倍率
	samples = 10000 // 減色で色を選ぶときに見るドット数
)

// 目のドットの幅。H は全身の高さ px。小さ過ぎると潰れ、大きければ元の絵の目がきちんと出るので描かない
func eyeWidth(variant string, H float64) int {
	switch {
	case H > 112 || H < 24 || variant != "chibi" && H < 56:
		return 0
	case variant != "chibi" || H < 40:
		return 1
	case H < 56:
		return 2
	case H < 80:
		return 3
	}
	return 4
}

var eyeDots = map[int][]string{4: {"LLLL", "LHLI", "LLLI", "IIJI", ".JJ."}, 3: {"LLL", "HLI", "LLI", "IJ."}, 2: {"LL", "HL", "LI"}, 1: {"L", "L", "I"}}

type rgb [3]uint8

var lash, irisA, irisB, shine = rgb{43, 20, 28}, rgb{140, 78, 46}, rgb{206, 140, 84}, rgb{255, 255, 255}

// 頭身ごとの寸法。正面の待機コマから決める
type shape struct{ g, b, neck, total float64 }

func newShape(variant string, im []byte, eyes [2][2]float64) (shape, error) {
	top, bottom := -1, 0
	for i := 3; i < len(im); i += 4 {
		if im[i] > 127 {
			if top < 0 {
				top = i / 4 / px
			}
			bottom = i/4/px + 1
		}
	}
	if top < 0 {
		return shape{}, fmt.Errorf(T("モデルが画面に映りません"))
	}
	ey := (eyes[0][1] + eyes[1][1]) / 2 * px
	s := shape{g: float64(bottom), b: 1}
	if variant == "chibi" {
		s.b = cfg.ChibiBody
		// 首の高さ: 目からあごまでを頭の大きさから見積もる
		s.neck = (ey - float64(top)) * .62
	}
	s.total = (ey + s.neck - float64(top)) + (s.g-ey-s.neck)*s.b
	return s, nil
}

// 写す範囲の下端を y にする (上半身・顔)
func (s *shape) cut(y float64) {
	s.total -= (s.g - y) * s.b
	s.g = y
}

// 1 枚を身長 H のコマ (幅 cw、高さ ch、下の余白 base) へどう縮めるか
func (s shape) place(eyes [2][2]float64, H, cw, ch, base int) (xs, ys []float32, marks [2][2]float64) {
	C := float64(cw)
	k := float64(H) / s.total
	seam := float64(trunc((eyes[0][1]+eyes[1][1])/2*px + s.neck))
	G := float64(ch - base)
	Y := func(y float64) float64 {
		if y >= seam {
			return G - (s.g-y)*s.b*k
		}
		return G - ((s.g-seam)*s.b+(seam-y))*k
	}
	q := func(v float64) float32 { return float32(math.RoundToEven(v*32) / 32) }
	yc := Y(seam)
	for i := 0; i < cw*scaleK; i++ {
		xs = append(xs, q(((float64(i)+.5)/scaleK-C/2)/k+px/2-.5))
	}
	for i := 0; i < ch*scaleK; i++ {
		t := (float64(i) + .5) / scaleK
		if t >= yc {
			ys = append(ys, q(s.g-(G-t)/(s.b*k)-.5))
		} else {
			ys = append(ys, q(seam-(yc-t)/k-.5))
		}
	}
	for i, e := range eyes {
		marks[i] = [2]float64{C/2 + (e[0]*px-px/2)*k, Y(e[1] * px)}
	}
	return
}

type cell struct {
	x0, y0, w, h int
	rgb          []float32
	on           []bool
	idx          []int16
}

var gauss = func() (k [9]float32) {
	sum := 0.
	for i := range k {
		sum += math.Exp(-float64((i-4)*(i-4)) / 2)
	}
	for i := range k {
		k[i] = float32(math.Exp(-float64((i-4)*(i-4))/2) / sum)
	}
	return
}()

// 縮小済みの 1 コマ (乗算済み) を切り出し、軽くシャープをかける
func sharpen(at []float32, cw, ch, cols, col, row int) cell {
	stride := cw * cols
	px4 := func(x, y int) []float32 { o := ((row*ch+y)*stride + col*cw + x) * 4; return at[o : o+4 : o+4] }
	x0, y0, x1, y1 := cw, ch, -1, -1
	for y := 0; y < ch; y++ {
		for x := 0; x < cw; x++ {
			if px4(x, y)[3] > 0 {
				x0, x1, y0, y1 = min(x0, x), max(x1, x), min(y0, y), max(y1, y)
			}
		}
	}
	if x1 < 0 {
		return cell{}
	}
	x0, y0, x1, y1 = max(0, x0-1), max(0, y0-1), min(cw, x1+2), min(ch, y1+2) // 縁取りの分だけ余白を残す
	c := cell{x0: x0, y0: y0, w: x1 - x0, h: y1 - y0}
	c.rgb, c.on, c.idx = make([]float32, c.w*c.h*3), make([]bool, c.w*c.h), make([]int16, c.w*c.h)
	mirror := func(v, size int) int { // 端は折り返す
		if v < 0 {
			return -v
		}
		if v >= size {
			return 2*size - 2 - v
		}
		return v
	}
	tmp := make([]float32, (c.h+8)*c.w*4) // 横方向にぼかした中間結果
	for y := -4; y < c.h+4; y++ {
		for x := 0; x < c.w; x++ {
			var s [4]float32
			for i, g := range gauss {
				p := px4(mirror(x0+x+i-4, cw), mirror(y0+y, ch))
				s[0] += g * p[0]
				s[1] += g * p[1]
				s[2] += g * p[2]
				s[3] += g * p[3]
			}
			copy(tmp[((y+4)*c.w+x)*4:], s[:])
		}
	}
	for y := 0; y < c.h; y++ {
		for x := 0; x < c.w; x++ {
			p := px4(x0+x, y0+y)
			if p[3] <= .5 {
				continue
			}
			i := y*c.w + x
			c.on[i] = true
			var s [4]float32
			for k, g := range gauss {
				t := tmp[((y+k)*c.w+x)*4:]
				s[0] += g * t[0]
				s[1] += g * t[1]
				s[2] += g * t[2]
				s[3] += g * t[3]
			}
			var v [3]float32
			for k := range v {
				a := p[k] / p[3]
				v[k] = unit32(a + .35*(a-s[k]/max(s[3], 1e-4)))
			}
			lum := (v[0] + v[1] + v[2]) / 3
			for k := range v {
				c.rgb[i*3+k] = unit32(lum + (v[k]-lum)*1.2)
			}
		}
	}
	return c
}

func unit32(v float32) float32 { return max(0, min(1, v)) }

// sRGB (0..1) -> Lab。べき乗は表引きにする
const tabN = 4096

var linTab, cbrtTab = func() (a, b [tabN + 2]float32) {
	for i := range a {
		v := float64(i) / tabN
		a[i] = float32(toLinear(v))
		if v > 216./24389 {
			b[i] = float32(math.Cbrt(v))
		} else {
			b[i] = float32(v*(24389./27)/116 + 16./116)
		}
	}
	return
}()

func lookup(t *[tabN + 2]float32, v float32) float32 {
	v = unit32(v) * tabN
	i := int(v)
	return t[i] + (t[i+1]-t[i])*(v-float32(i))
}

func toLab(r, g, b float32) [3]float32 {
	r, g, b = lookup(&linTab, r), lookup(&linTab, g), lookup(&linTab, b)
	x := lookup(&cbrtTab, (.412453*r+.357580*g+.180423*b)/.950456)
	y := lookup(&cbrtTab, .212671*r+.715160*g+.072169*b)
	z := lookup(&cbrtTab, (.019334*r+.119193*g+.950227*b)/1.088754)
	return [3]float32{116*y - 16, 500 * (x - y), 200 * (y - z)}
}

func fromLab(c [3]float32) rgb {
	fy := (float64(c[0]) + 16) / 116
	f := func(t float64) float64 {
		if t > 6./29 {
			return t * t * t
		}
		return (116*t - 16) / (24389. / 27)
	}
	x, y, z := f(fy+float64(c[1])/500)*.950456, f(fy), f(fy-float64(c[2])/200)*1.088754
	var o rgb
	for i, v := range [3]float64{3.240479*x - 1.53715*y - .498535*z, -.969256*x + 1.875991*y + .041556*z, .055648*x - .204043*y + 1.057311*z} {
		o[i] = uint8(math.RoundToEven(clamp(toSRGB(clamp(v, 0, 1)), 0, 1) * 255))
	}
	return o
}

func nearestColor(p [3]float32, cen [][3]float32) (int, float32) {
	best, bd := 0, float32(math.MaxFloat32)
	for i := range cen {
		a, b, c := p[0]-cen[i][0], p[1]-cen[i][1], p[2]-cen[i][2]
		if d := a*a + b*b + c*c; d < bd {
			best, bd = i, d
		}
	}
	return best, bd
}

// k-means を 4 通りの初期値で同時に走らせ、一番誤差の小さい配色を選ぶ
func palette(lab [][3]float32, k int) [][3]float32 {
	r := rand.New(rand.NewSource(1))
	pick := lab
	if len(lab) > samples {
		pick = make([][3]float32, samples)
		for i, j := range r.Perm(len(lab))[:samples] {
			pick[i] = lab[j]
		}
	}
	k = min(k, len(pick))
	var cens [4][][3]float32
	var errs [4]float64
	var wg sync.WaitGroup
	for t := range cens {
		wg.Add(1)
		go func() { defer wg.Done(); cens[t], errs[t] = kmeans(pick, k, rand.New(rand.NewSource(int64(t+1)))) }()
	}
	wg.Wait()
	best := 0
	for t := range errs {
		if errs[t] < errs[best] {
			best = t
		}
	}
	return cens[best]
}

func kmeans(pts [][3]float32, k int, r *rand.Rand) ([][3]float32, float64) {
	// k-means++: 候補を 3 つ引き、誤差が一番減るものを採る
	cen := [][3]float32{pts[r.Intn(len(pts))]}
	dist, sum := make([]float32, len(pts)), 0.
	for i, p := range pts {
		_, dist[i] = nearestColor(p, cen)
		sum += float64(dist[i])
	}
	trial, best := make([]float32, len(pts)), make([]float32, len(pts))
	for len(cen) < k {
		bs, bc := math.MaxFloat64, 0
		for t := 0; t < 3; t++ {
			x, c := r.Float64()*sum, len(pts)-1
			for i, d := range dist {
				if x -= float64(d); x <= 0 {
					c = i
					break
				}
			}
			s := 0.
			for i, p := range pts {
				a, b, q := p[0]-pts[c][0], p[1]-pts[c][1], p[2]-pts[c][2]
				trial[i] = min(dist[i], a*a+b*b+q*q)
				s += float64(trial[i])
			}
			if s < bs {
				bs, bc = s, c
				trial, best = best, trial
			}
		}
		dist, best = best, dist
		sum = bs
		cen = append(cen, pts[bc])
	}
	for iter := 0; ; iter++ {
		acc, cnt := make([][3]float64, k), make([]int, k)
		total, far, fd := 0., 0, float32(-1)
		for i, p := range pts {
			c, d := nearestColor(p, cen)
			total += float64(d)
			if d > fd {
				far, fd = i, d
			}
			cnt[c]++
			for a := range p {
				acc[c][a] += float64(p[a])
			}
		}
		shift := 0.
		next := make([][3]float32, k)
		for c := range next {
			if cnt[c] == 0 { // 空いた色は一番外れた点に割り当てる
				next[c] = pts[far]
			} else {
				for a := range next[c] {
					next[c][a] = float32(acc[c][a] / float64(cnt[c]))
				}
			}
			s := 0.
			for a := range next[c] {
				d := float64(next[c][a] - cen[c][a])
				s += d * d
			}
			shift = math.Max(shift, s)
		}
		if iter >= 60 || shift <= .1*.1 {
			return cen, total
		}
		cen = next
	}
}

type options struct {
	sheetSpec
	out      string
	variants []string
	motions  []*motion
	colors   int
	fixed    []rgb   // 指定されたパレット。なければ colors 色を自動で選ぶ
	zoom     float64 // 全身が、写した範囲の何倍の高さか
	eyes     bool
	tint     [3]float64
	line     [3]uint8
	bigHead  bool // モデル自体が低頭身。目を大きく描く
}

// 最初の動きで選んだ色。ほかの動きはこれを待って使う
type sharedPalette struct {
	ready  chan bool
	once   sync.Once
	colors [][3]float32
}

// 減色・縁取り・目の描き込みをして、シートの mo 番目の動きの場所に描く
func build(variant string, H int, file *sheetFile, mo int, at []float32, marks [][][2][2]float64, o options, shared *sharedPalette, first bool) error {
	if first {
		defer shared.once.Do(func() { close(shared.ready) }) // 失敗しても、待っている側を止めない
	}
	eyes := variant
	if o.bigHead {
		eyes = "chibi"
	}
	line, cols, rows := rgb(o.line), len(marks), len(file.dirs)
	cells := make([]cell, cols*rows)
	var wg sync.WaitGroup
	for f := 0; f < cols; f++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for d := 0; d < rows; d++ {
				cells[f*rows+d] = sharpen(at, file.cw, file.ch, cols, f, d)
			}
		}()
	}
	wg.Wait()
	var lab [][3]float32
	for _, c := range cells {
		for i, on := range c.on {
			if on {
				lab = append(lab, toLab(c.rgb[i*3], c.rgb[i*3+1], c.rgb[i*3+2]))
			}
		}
	}
	if len(lab) == 0 {
		return fmt.Errorf(T("モデルが画面に映りません"))
	}
	if first && o.fixed == nil {
		shared.colors = palette(lab, o.colors-5)
		shared.once.Do(func() { close(shared.ready) })
	}
	<-shared.ready
	cen := shared.colors
	if len(cen) == 0 {
		return fmt.Errorf(T("色を決められませんでした"))
	}
	pal := make([]rgb, len(cen))
	for i := range cen {
		pal[i] = fromLab(cen[i])
	}
	snap := func(c rgb) rgb { return c } // 縁取りや目の色
	if o.fixed != nil {
		pal = o.fixed
		snap = func(c rgb) rgb { i, _ := nearestColor(c.lab(), cen); return pal[i] }
		line = snap(line)
	}
	mix := func(c rgb) (r rgb) {
		for i := range c {
			r[i] = uint8(math.RoundToEven(float64(c[i]) * o.tint[i]))
		}
		return
	}
	dots := map[rune]rgb{'L': snap(lash), 'H': snap(shine), 'I': snap(mix(irisA)), 'J': snap(mix(irisB))}
	im, tall := file.im, float64(H)*o.zoom
	base := 0
	for n, c := range cells {
		f, d := n/rows, n%rows
		ox, oy := file.at(mo, d, f)
		start := base
		for _, on := range c.on {
			base += b2i(on)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			paint(im, c, lab[start:], cen, pal, line, ox, oy)
			w := eyeWidth(eyes, tall)
			side := math.Remainder(file.dirs[d], 360) // 正面からの角度。右向きが正
			turn := math.Abs(side)
			if w == 0 || !o.eyes || turn > 100 {
				return
			}
			E := marks[f][d][:]
			far := math.NaN()
			l, r := E[0], E[1]
			if l[0] > r[0] {
				l, r = r, l
			}
			switch {
			case turn >= 85:
				E = [][2]float64{{(E[0][0] + E[1][0]) / 2, E[0][1]}}
			case turn >= 60 && side > 0: // 奥の目はほとんど隠れる
				E = [][2]float64{l}
			case turn >= 60:
				E = [][2]float64{r}
			case turn >= 30 && side > 0:
				far = r[0]
			case turn >= 30:
				far = l[0]
			}
			for _, e := range E {
				ww := w
				if e[0] == far || turn >= 60 {
					ww = max(1, w-1)
				}
				st := eyeDots[ww]
				x0 := int(math.RoundToEven(e[0] - float64(ww)/2))
				y0 := int(math.RoundToEven(e[1] - float64(len(st))/2 + tall/80))
				for j, row := range st {
					for i, ch := range row {
						x, y := x0+i-c.x0, y0+j-c.y0
						if q, ok := dots[ch]; ok && x >= 0 && y >= 0 && x < c.w && y < c.h && c.on[y*c.w+x] {
							set(im, ox+x0+i, oy+y0+j, q)
						}
					}
				}
			}
		}()
	}
	wg.Wait()
	return nil
}

func set(im *image.NRGBA, x, y int, c rgb) {
	i := y*im.Stride + x*4
	im.Pix[i], im.Pix[i+1], im.Pix[i+2], im.Pix[i+3] = c[0], c[1], c[2], 255
}

func paint(im *image.NRGBA, c cell, lab [][3]float32, cen [][3]float32, pal []rgb, line rgb, ox, oy int) {
	n := 0
	for i, on := range c.on {
		c.idx[i] = -1
		if on {
			k, _ := nearestColor(lab[n], cen)
			c.idx[i] = int16(k)
			n++
		}
	}
	at := func(x, y int) int16 {
		if x < 0 || y < 0 || x >= c.w || y >= c.h {
			return -1
		}
		return c.idx[y*c.w+x]
	}
	for y := 0; y < c.h; y++ {
		for x := 0; x < c.w; x++ {
			v := at(x, y)
			X, Y := ox+c.x0+x, oy+c.y0+y
			if v < 0 {
				if at(x-1, y) >= 0 || at(x+1, y) >= 0 || at(x, y-1) >= 0 || at(x, y+1) >= 0 {
					set(im, X, Y, line)
				}
				continue
			}
			var count [256]uint8 // 孤立ドットは周囲で一番多い色にする
			alone := true
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if q := at(x+dx, y+dy); q >= 0 && (dx != 0 || dy != 0) {
						count[q]++
						alone = alone && q != v
					}
				}
			}
			if alone {
				top := uint8(0)
				for q, k := range count {
					if k > top {
						v, top = int16(q), k
					}
				}
			}
			set(im, X, Y, pal[v])
		}
	}
}
