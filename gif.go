package main

// 動く GIF の書き出し。動きと向きごとに 1 つ作る

import (
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const maxGIF = 2048 // 拡大したあとの一辺

func (s sheetSpec) checkGIF() error {
	if s.GIFScale < 1 || s.GIFScale > 8 {
		return fmt.Errorf(T("GIF の拡大率は 1〜8 にしてください: %d"), s.GIFScale)
	}
	if s.GIFBack != "" {
		if _, err := parseColor(s.GIFBack); err != nil {
			return fmt.Errorf(T("GIF の背景の%w"), err)
		}
	}
	for _, H := range s.Sizes {
		if w, h := s.cellFor(H); s.GIF && max(w, h)*s.GIFScale > maxGIF {
			return fmt.Errorf(T("GIF が大き過ぎます (%d x %d)。拡大率を %d 以下にしてください"), w*s.GIFScale, h*s.GIFScale, maxGIF/max(w, h))
		}
	}
	return nil
}

func (f *sheetFile) saveGIFs(s *sheetSpec) error {
	dir := strings.TrimSuffix(f.path, "_sheet.png") + "_gif"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for m, mo := range f.motions {
		name, seconds := mo.id, mo.seconds
		if f.idle == "only" { // 待機の絵はどの動きでも同じ
			if m > 0 {
				break
			}
			name = "stand"
		}
		for d, az := range f.dirs {
			if err := f.saveGIF(filepath.Join(dir, name+"_"+dirName(az)+".gif"), m, d, seconds, s); err != nil {
				return err
			}
		}
	}
	return nil
}

func (f *sheetFile) saveGIF(path string, m, d int, seconds float64, s *sheetSpec) error {
	cols, delay := gifTiming(f.play(), seconds)
	var frames []*image.NRGBA
	for _, c := range cols {
		x, y := f.at(m, d, c)
		frames = append(frames, f.im.SubImage(image.Rect(x, y, x+f.cw, y+f.ch)).(*image.NRGBA))
	}
	return writeGIF(path, frames, delay, s.GIFScale, s.GIFBack)
}

// 同じ大きさのコマを k 倍に拡大して書く。back が空なら背景は透明
func writeGIF(path string, frames []*image.NRGBA, delay []int, k int, back string) error {
	pal, index := gifColors(frames, back)
	w, h := frames[0].Rect.Dx(), frames[0].Rect.Dy()
	size := image.Rect(0, 0, w*k, h*k)
	out := gif.GIF{Delay: delay, Config: image.Config{ColorModel: pal, Width: size.Dx(), Height: size.Dy()}}
	if len(frames) == 1 {
		out.LoopCount = -1
	}
	for _, im := range frames {
		p := image.NewPaletted(size, pal)
		for y := 0; y < h; y++ {
			row := p.Pix[y*k*p.Stride : (y*k+1)*p.Stride]
			for x := 0; x < w; x++ {
				q := im.Pix[y*im.Stride+x*4:]
				if q[3] < 128 {
					continue // 0 番が背景
				}
				i := index[rgb(q[:3])]
				for n := range k {
					row[x*k+n] = i
				}
			}
			for n := 1; n < k; n++ {
				copy(p.Pix[(y*k+n)*p.Stride:], row)
			}
		}
		out.Image = append(out.Image, p)
		way := byte(gif.DisposalNone)
		if back == "" { // 透明なら、前のコマを消してから描く
			way = gif.DisposalBackground
		}
		out.Disposal = append(out.Disposal, way)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err = gif.EncodeAll(f, &out); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// 見せる列と、それぞれの表示時間 (1/100 秒)。端数は隣のコマに回して、1 周の長さを保つ。
// 0.02 秒より短いコマは多くのソフトが 0.1 秒に延ばしてしまうので、間引く
func gifTiming(play []int, seconds float64) (cols, delay []int) {
	total := max(2, int(math.Round(seconds*100)))
	last := 0
	for i, c := range play {
		at := int(math.Round(float64(total*i) / float64(len(play))))
		if i > 0 {
			if at-last < 2 || total-at < 2 {
				continue
			}
			delay = append(delay, at-last)
		}
		cols, last = append(cols, c), at
	}
	return cols, append(delay, min(total-last, math.MaxUint16))
}

// 使う色の一覧。0 番は背景。GIF は 256 色までなので、入り切らない色は近い色で代える
func gifColors(frames []*image.NRGBA, back string) (color.Palette, map[rgb]uint8) {
	count := map[rgb]int{}
	for _, im := range frames {
		for y := 0; y < im.Rect.Dy(); y++ {
			row := im.Pix[y*im.Stride:]
			for x := 0; x < im.Rect.Dx(); x++ {
				if q := row[x*4 : x*4+4]; q[3] >= 128 {
					count[rgb(q[:3])]++
				}
			}
		}
	}
	var list []rgb
	for c := range count {
		list = append(list, c)
	}
	slices.SortFunc(list, func(a, b rgb) int { // 多い順。同じなら色の順にして、結果を毎回同じにする
		if n := count[b] - count[a]; n != 0 {
			return n
		}
		return slices.Compare(a[:], b[:])
	})
	pal, index := color.Palette{color.RGBA{}}, map[rgb]uint8{}
	if back != "" {
		c, _ := parseColor(back)
		pal[0] = color.RGBA{uint8(math.Round(c[0] * 255)), uint8(math.Round(c[1] * 255)), uint8(math.Round(c[2] * 255)), 255}
	}
	kept := list[:min(len(list), 255)]
	for i, c := range list {
		if i < len(kept) {
			pal = append(pal, color.RGBA{c[0], c[1], c[2], 255})
			index[c] = uint8(i + 1)
			continue
		}
		near, a := float32(math.Inf(1)), c.lab()
		for j, k := range kept {
			b := k.lab()
			if e := (a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2]); e < near {
				near, index[c] = e, uint8(j+1)
			}
		}
	}
	return pal, index
}
