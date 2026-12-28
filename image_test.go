package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math/rand"
	"testing"
)

// 自前の PNG 展開が標準ライブラリと同じ画素を返すこと
func TestFastPNGMatchesStandard(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for n := 0; n < 60; n++ {
		w, h := 1+r.Intn(300), 1+r.Intn(200)
		im := image.NewNRGBA(image.Rect(0, 0, w, h))
		for i := range im.Pix { // 平坦・階調・雑音を混ぜて、いろいろな圧縮のされ方を通す
			switch n % 4 {
			case 0:
				im.Pix[i] = byte(r.Intn(256))
			case 1:
				im.Pix[i] = byte(i/4%w + i/im.Stride)
			case 2:
				im.Pix[i] = byte(r.Intn(3) * 100)
			}
			if n%8 < 4 && i%4 == 3 {
				im.Pix[i] = 255 // 不透明なら RGB で保存される
			}
		}
		for _, level := range []png.CompressionLevel{png.DefaultCompression, png.NoCompression, png.BestSpeed, png.BestCompression} {
			var b bytes.Buffer
			if err := (&png.Encoder{CompressionLevel: level}).Encode(&b, im); err != nil {
				t.Fatal(err)
			}
			p := fastPNG(b.Bytes())
			if p == nil {
				t.Fatalf("展開できない: %d %dx%d level %d", n, w, h, level)
			}
			if p.w != w || p.h != h || !bytes.Equal(p.rgba, im.Pix) {
				t.Fatalf("画素が違う: %d %dx%d level %d", n, w, h, level)
			}
		}
	}
}

func TestBrokenPNGDoesNotPanic(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	im := image.NewNRGBA(image.Rect(0, 0, 80, 60))
	for i := range im.Pix {
		im.Pix[i] = byte(r.Intn(4) * 60)
	}
	var b bytes.Buffer
	png.Encode(&b, im)
	for n := 0; n < 3000; n++ {
		d := bytes.Clone(b.Bytes())
		for k := 0; k < 1+r.Intn(4); k++ {
			d[33+r.Intn(len(d)-33)] = byte(r.Intn(256))
		}
		fastPNG(d[:len(d)-r.Intn(40)])
	}
}

func TestPaletteFallsBack(t *testing.T) {
	im := image.NewPaletted(image.Rect(0, 0, 9, 7), color.Palette{color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 9, 0, 40}})
	im.Pix[5] = 1
	var b bytes.Buffer
	png.Encode(&b, im)
	p, err := decodeImage(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	want := image.NewNRGBA(im.Rect)
	draw.Draw(want, want.Rect, im, image.Point{}, draw.Src)
	if !bytes.Equal(p.rgba, want.Pix) {
		t.Fatal("パレット画像の画素が違う")
	}
}
