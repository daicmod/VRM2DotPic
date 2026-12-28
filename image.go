package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"math/bits"
)

type pixels struct {
	w, h int
	rgba []byte
}

func decodeImage(data []byte) (*pixels, error) {
	if p := fastPNG(data); p != nil {
		return p, nil
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := im.Bounds()
	n := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(n, n.Rect, im, b.Min, draw.Src)
	return &pixels{b.Dx(), b.Dy(), n.Pix}, nil
}

func (p *pixels) image() image.Image {
	return &image.NRGBA{Pix: p.rgba, Stride: p.w * 4, Rect: image.Rect(0, 0, p.w, p.h)}
}

func encodePNG(im image.Image) ([]byte, error) {
	var b bytes.Buffer
	err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, im)
	return b.Bytes(), err
}

// 8bit RGB/RGBA の普通の PNG 専用。標準ライブラリより速く、展開と差分復元を別スレッドで進める。
// 対象外・異常時は nil (標準ライブラリに任せる)
func fastPNG(d []byte) *pixels {
	if len(d) < 33 || string(d[:8]) != "\x89PNG\r\n\x1a\n" {
		return nil
	}
	w, h := int(binary.BigEndian.Uint32(d[16:])), int(binary.BigEndian.Uint32(d[20:]))
	bpp := map[byte]int{2: 3, 6: 4}[d[25]]
	if d[24] != 8 || bpp == 0 || d[28] != 0 || w <= 0 || h <= 0 || w > 1<<15 || h > 1<<15 {
		return nil
	}
	var z []byte
	for at := 8; at+12 <= len(d); {
		n := int(binary.BigEndian.Uint32(d[at:]))
		if n < 0 || at+12+n > len(d) {
			return nil
		}
		switch string(d[at+4 : at+8]) {
		case "IDAT":
			z = append(z, d[at+8:at+8+n]...)
		case "tRNS":
			return nil
		}
		at += 12 + n
	}
	if len(z) < 6 {
		return nil
	}
	line := w*bpp + 1
	raw := make([]byte, line*h+16)
	ready := make(chan int, h/32+4)
	var err error
	go func() {
		defer close(ready)
		err = inflate(raw, line*h, z[2:], func(n int) { ready <- n / line })
	}()
	out := make([]byte, w*h*4)
	done, zero := 0, make([]byte, w*4)
	ok := true
	for n := range ready {
		for ; done < n && ok; done++ {
			prev := zero
			if done > 0 {
				prev = out[(done-1)*w*4 : done*w*4]
			}
			ok = unfilter(out[done*w*4:(done+1)*w*4], prev, raw[done*line:(done+1)*line], bpp)
		}
	}
	if err != nil || !ok || done != h {
		return nil
	}
	return &pixels{w, h, out}
}

// 1 行の差分を戻して RGBA にする
func unfilter(cur, up, src []byte, bpp int) bool {
	kind := src[0]
	src = src[1:]
	n := len(cur) / 4
	up = up[:len(cur)]
	if kind > 4 {
		return false
	}
	if bpp == 4 {
		src = src[:len(cur)]
		switch kind {
		case 0:
			copy(cur, src)
			return true
		case 1:
			var a, b, c, d byte
			for i := 0; i+4 <= len(cur); i += 4 {
				a, b, c, d = a+src[i], b+src[i+1], c+src[i+2], d+src[i+3]
				cur[i], cur[i+1], cur[i+2], cur[i+3] = a, b, c, d
			}
			return true
		case 2: // 8 バイトまとめて足す
			i := 0
			for ; i+8 <= len(cur); i += 8 {
				x, y := binary.LittleEndian.Uint64(src[i:]), binary.LittleEndian.Uint64(up[i:])
				const m = 0x7f7f7f7f7f7f7f7f
				binary.LittleEndian.PutUint64(cur[i:], ((x&m)+(y&m))^((x^y)&^m))
			}
			for ; i < len(cur); i++ {
				cur[i] = src[i] + up[i]
			}
			return true
		}
	}
	for ch := 0; ch < 4; ch++ {
		if ch >= bpp {
			for i := 3; i < len(cur); i += 4 {
				cur[i] = 255
			}
			break
		}
		var a, c int // 左, 左上
		for x, i, j := 0, ch, ch; x < n; x, i, j = x+1, i+4, j+bpp {
			b, p := int(up[i]), 0
			switch kind {
			case 1:
				p = a
			case 2:
				p = b
			case 3:
				p = (a + b) >> 1
			case 4:
				pa, pb := b-c, a-c
				pc := pa + pb
				if pa < 0 {
					pa = -pa
				}
				if pb < 0 {
					pb = -pb
				}
				if pc < 0 {
					pc = -pc
				}
				p = c
				if pb <= pc {
					p = b
				}
				if pa <= pb && pa <= pc {
					p = a
				}
			}
			v := src[j] + byte(p)
			cur[i] = v
			a, c = int(v), b
		}
	}
	return true
}

// ---- inflate。出力の大きさが分かっている前提で一気に展開する ----

var errDeflate = errors.New("deflate")

const fastBits = 11

type huff struct {
	fast  [1 << fastBits]uint16 // 記号<<4 | 長さ。0 は長い符号
	count [16]int
	syms  [320]uint16
}

func (h *huff) build(lens []byte) bool {
	h.count = [16]int{}
	for _, l := range lens {
		h.count[l]++
	}
	h.count[0] = 0
	var next, offs [17]int
	code, left := 0, 1
	for l := 1; l < 16; l++ {
		left = left<<1 - h.count[l]
		if left < 0 {
			return false
		}
		code = (code + h.count[l-1]) << 1
		next[l] = code
		offs[l+1] = offs[l] + h.count[l]
	}
	clear(h.fast[:])
	for s, l := range lens {
		if l == 0 {
			continue
		}
		h.syms[offs[l]] = uint16(s)
		offs[l]++
		c := next[l]
		next[l]++
		if l <= fastBits {
			for i := int(bits.Reverse16(uint16(c)) >> (16 - l)); i < 1<<fastBits; i += 1 << l {
				h.fast[i] = uint16(s)<<4 | uint16(l)
			}
		}
	}
	return true
}

func (h *huff) slow(b uint64) (sym, n int) {
	code, first, index := 0, 0, 0
	for l := 1; l < 16; l++ {
		code |= int(b & 1)
		b >>= 1
		c := h.count[l]
		if code-c < first {
			return int(h.syms[index+code-first]), l
		}
		index += c
		first = (first + c) << 1
		code <<= 1
	}
	return -1, 0
}

var lenBase = [32]int{3, 4, 5, 6, 7, 8, 9, 10, 11, 13, 15, 17, 19, 23, 27, 31, 35, 43, 51, 59, 67, 83, 99, 115, 131, 163, 195, 227, 258}
var lenBits = [32]uint{0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 4, 4, 4, 4, 5, 5, 5, 5}
var distBase = [32]int{1, 2, 3, 4, 5, 7, 9, 13, 17, 25, 33, 49, 65, 97, 129, 193, 257, 385, 513, 769, 1025, 1537, 2049, 3073, 4097, 6145, 8193, 12289, 16385, 24577}
var distBits = [32]uint{0, 0, 0, 0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 7, 7, 8, 8, 9, 9, 10, 10, 11, 11, 12, 12, 13, 13}

// out は size より 16 バイト以上長いこと (まとめ書きのはみ出し用)
func inflate(out []byte, size int, src []byte, progress func(int)) error {
	in := append(append(make([]byte, 0, len(src)+16), src...), make([]byte, 16)...)
	end := len(src) + 8
	var hold uint64
	var nb uint
	pos, o, told := 0, 0, 0
	lit, dist := new(huff), new(huff)
	order := [19]int{16, 17, 18, 0, 8, 7, 9, 6, 10, 5, 11, 4, 12, 3, 13, 2, 14, 1, 15}
	fill := func() bool { // 56 ビット以上ためる
		if pos > end {
			return false
		}
		hold |= binary.LittleEndian.Uint64(in[pos:]) << nb
		pos += int(63-nb) >> 3
		nb |= 56
		return true
	}
	take := func(n uint) int {
		v := int(hold & (1<<n - 1))
		hold >>= n
		nb -= n
		return v
	}
	for last := false; !last; {
		if !fill() {
			return errDeflate
		}
		last = take(1) == 1
		var lens [320]byte
		nl, nd := 288, 30
		switch take(2) {
		case 0:
			take(nb & 7)
			pos -= int(nb >> 3)
			hold, nb = 0, 0
			if pos+4 > len(src) {
				return errDeflate
			}
			n := int(binary.LittleEndian.Uint16(in[pos:]))
			pos += 4
			if pos+n > len(src) || o+n > size {
				return errDeflate
			}
			copy(out[o:], in[pos:pos+n])
			pos, o = pos+n, o+n
			continue
		case 1:
			for i := range lens[:288] {
				lens[i] = [...]byte{8, 9, 7, 8}[b2i(i >= 144)+b2i(i >= 256)+b2i(i >= 280)]
			}
			for i := 288; i < 318; i++ {
				lens[i] = 5
			}
		case 2:
			nl, nd = take(5)+257, take(5)+1
			nc := take(4) + 4
			var cl [19]byte
			for i := 0; i < nc; i++ {
				if !fill() {
					return errDeflate
				}
				cl[order[i]] = byte(take(3))
			}
			if !lit.build(cl[:]) {
				return errDeflate
			}
			for i := 0; i < nl+nd; {
				if !fill() {
					return errDeflate
				}
				e := lit.fast[hold&(1<<fastBits-1)]
				if e == 0 {
					return errDeflate
				}
				take(uint(e & 15))
				s, v, n := int(e>>4), byte(0), 1
				switch s {
				case 16:
					if i == 0 {
						return errDeflate
					}
					v, n = lens[i-1], 3+take(2)
				case 17:
					n = 3 + take(3)
				case 18:
					n = 11 + take(7)
				default:
					v = byte(s)
				}
				if i+n > nl+nd {
					return errDeflate
				}
				for ; n > 0; n-- {
					lens[i] = v
					i++
				}
			}
		default:
			return errDeflate
		}
		if !lit.build(lens[:nl]) || !dist.build(lens[nl:nl+nd]) {
			return errDeflate
		}
		for {
			if pos > end {
				return errDeflate
			}
			hold |= binary.LittleEndian.Uint64(in[pos:]) << nb
			pos += int(63-nb) >> 3
			nb |= 56
			e := lit.fast[hold&(1<<fastBits-1)]
			s, n := int(e>>4), uint(e&15)
			// 1 回の補充で文字 3 つまで続けて読める
			for k := 0; k < 2 && n != 0 && s < 256 && o < size; k++ {
				out[o] = byte(s)
				o++
				hold >>= n
				nb -= n
				e = lit.fast[hold&(1<<fastBits-1)]
				s, n = int(e>>4), uint(e&15)
			}
			if n == 0 {
				var l int
				s, l = lit.slow(hold)
				if s < 0 {
					return errDeflate
				}
				n = uint(l)
			}
			hold >>= n
			nb -= n
			if s < 256 {
				if o >= size {
					return errDeflate
				}
				out[o] = byte(s)
				o++
				continue
			}
			if s == 256 {
				break
			}
			s -= 257
			if s > 28 {
				return errDeflate
			}
			if nb < 48 {
				if pos > end {
					return errDeflate
				}
				hold |= binary.LittleEndian.Uint64(in[pos:]) << nb
				pos += int(63-nb) >> 3
				nb |= 56
			}
			b := lenBits[s]
			length := lenBase[s] + int(hold&(1<<b-1))
			hold >>= b
			nb -= b
			e = dist.fast[hold&(1<<fastBits-1)]
			s, n = int(e>>4), uint(e&15)
			if n == 0 {
				var l int
				s, l = dist.slow(hold)
				if s < 0 {
					return errDeflate
				}
				n = uint(l)
			}
			hold >>= n
			nb -= n
			if s > 29 {
				return errDeflate
			}
			b = distBits[s]
			d := distBase[s] + int(hold&(1<<b-1))
			hold >>= b
			nb -= b
			if d > o || o+length > size {
				return errDeflate
			}
			if d >= 8 {
				for i := 0; i < length; i += 8 {
					binary.LittleEndian.PutUint64(out[o+i:], binary.LittleEndian.Uint64(out[o+i-d:]))
				}
			} else {
				for i := 0; i < length; i++ {
					out[o+i] = out[o+i-d]
				}
			}
			o += length
			if o-told > size/64 {
				told = o
				progress(o)
			}
		}
	}
	if o != size {
		return errDeflate
	}
	progress(o)
	return nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
