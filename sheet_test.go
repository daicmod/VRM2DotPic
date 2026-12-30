package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestSheetArguments(t *testing.T) {
	d := t.TempDir()
	in := filepath.Join(d, "a.vrm")
	must(t, os.WriteFile(in, nil, 0o644))
	try := func(s string) (args, error) { return parse(append([]string{in, filepath.Join(d, "o")}, words(s)...)) }
	a, err := try("")
	if err != nil || !reflect.DeepEqual(a.sheetSpec, standard()) {
		t.Error("標準", a.sheetSpec, err)
	}
	// ほかの指定はプリセットより優先し、順番によらない
	for _, s := range []string{"--dirs 上 left 22.5 --preset rpgmaker --cell 40x64", "--preset rpgmaker --cell 40x64 --dirs up 左 22.5"} {
		a, err = try(s)
		if err != nil || !slices.Equal(a.Dirs, []float64{180, 270, 22.5}) || a.Cell != [2]int{40, 64} || a.Sizes[0] != 48 || a.Idle != "middle" || a.Prefix != "$" {
			t.Error(s, a.sheetSpec, err)
		}
	}
	if a, err = try("--preset rpgmaker --sizes 64"); err != nil || a.Cell != [2]int{} {
		t.Error("身長だけ変える", a.sheetSpec, err)
	}
	for _, s := range []string{"--sizes 300", "--sizes x", "--sizes 60 --cell 48", "--cell 8", "--cell 48x", "--dirs 400", "--dirs sideways", "--dirs up up", "--elev 90", "--elev NaN",
		"--framing leg", "--idle last", "--frames 1", "--frames 33", "--margin -1", "--gap 99", "--prefix a/b", "--preset none", "--preset", "--palette none.gpl", "--sizes 256 --cell 512 --dirs 16 --frames 32", "--shape 3",
		"--gif-scale 0", "--gif-scale 9", "--gif-scale x", "--gif-back red", "--gif --cell 512 --gif-scale 5"} {
		if _, err := try(s); err == nil {
			t.Error("エラーになるべき: ", s)
		}
	}
	if a, err = try("--gif"); err != nil || !a.GIF || a.GIFScale != 2 || a.GIFBack != "" {
		t.Error("GIF", a.sheetSpec, err)
	}
	if a, err = try("--gif-scale 4 --gif-back #102030"); err != nil || !a.GIF || a.GIFScale != 4 || a.GIFBack != "#102030" {
		t.Error("GIF の指定", a.sheetSpec, err)
	}
	for _, p := range presets {
		if _, err := p.spec.check(7); err != nil {
			t.Error(p.id, err)
		}
		f := filepath.Join(d, p.id+".json")
		must(t, saveJSON(f, p.spec))
		if s, err := findPreset(f); err != nil || !reflect.DeepEqual(s, p.spec) {
			t.Error("保存して開くと変わる", p.id, s, err)
		}
	}
	f := filepath.Join(d, "x.json")
	must(t, os.WriteFile(filepath.Join(d, "c.hex"), []byte("000000\nffffff\n"), 0o644))
	must(t, os.WriteFile(f, []byte(`{"cell":[32,32],"dirs":[90],"palette":"c.hex"}`), 0o644))
	if s, err := findPreset(f); err != nil || s.Sizes[0] != 24 || len(s.Dirs) != 1 || s.Frames != 8 || s.Palette != filepath.Join(d, "c.hex") {
		t.Error("一部だけ書いたプリセット", s, err)
	}
}

func TestPaletteFiles(t *testing.T) {
	d := t.TempDir()
	want := []rgb{{1, 2, 3}, {255, 128, 0}, {9, 9, 9}}
	im := image.NewNRGBA(image.Rect(0, 0, 4, 1))
	for i, c := range want {
		set(im, i, 0, c)
	}
	b, err := encodePNG(im)
	must(t, err)
	for name, s := range map[string]string{"a.gpl": "GIMP Palette\r\nName: x\r\nColumns: 3\r\n# memo\r\n  1   2   3\tInk\r\n255 128 0\r\n9 9 9 gray\r\n1 2 3\r\n",
		"b.hex": "\ufeff010203\n#FF8000\n\n090909\n", "c.png": string(b)} {
		f := filepath.Join(d, name)
		must(t, os.WriteFile(f, []byte(s), 0o644))
		if got, err := loadPalette(f); err != nil || !slices.Equal(got, want) {
			t.Error(name, got, err)
		}
	}
	for name, s := range map[string]string{"a.gpl": "1 2 3\n4 5 6\n", "b.gpl": "GIMP Palette\n1 2\n3 4 5\n", "c.gpl": "GIMP Palette\n1 2 300\n", "d.hex": "12345\n", "e.hex": "zzzzzz\n000000", "f.hex": "000000\n", "g.png": "x", "h.txt": "000000\nffffff"} {
		f := filepath.Join(d, "bad"+name)
		must(t, os.WriteFile(f, []byte(s), 0o644))
		if _, err := loadPalette(f); err == nil {
			t.Error("エラーになるべき: ", name)
		}
	}
}

// コマが重ならず、画像からはみ出さないこと
func TestGrid(t *testing.T) {
	for _, swap := range []bool{false, true} {
		for _, idle := range []string{"first", "middle", "none", "only"} {
			s := standard()
			s.Cell, s.Swap, s.Idle, s.Joined, s.Margin, s.Gap, s.Frames = [2]int{20, 30}, swap, idle, true, 3, 2, 3
			g := s.grid(20, 2)
			w, h := g.size()
			seen, area := map[[2]int]bool{}, 0
			for m := 0; m < 2; m++ {
				for d := range g.dirs {
					for f := range g.steps {
						x, y := g.at(m, d, f)
						if seen[[2]int{x, y}] || x < 3 || y < 3 || x+20 > w-3 || y+30 > h-3 || (x-3)%22 != 0 || (y-3)%32 != 0 {
							t.Fatal("位置", swap, idle, x, y, w, h)
						}
						seen[[2]int{x, y}] = true
						area += 22 * 32
					}
				}
			}
			if (w-4)*(h-4) != area {
				t.Error("大きさ", w, h, area)
			}
		}
	}
	s := standard()
	s.Frames, s.Idle = 2, "middle"
	if g := s.grid(48, 1); !slices.Equal(g.steps, []int{0, -1, 1}) || !slices.Equal(g.play(), []int{0, 1, 2, 1}) || s.time(0) != .25 {
		t.Error("ツクールの並び", g.steps, g.play())
	}
}

func readGIF(t *testing.T, path string) *gif.GIF {
	t.Helper()
	b, err := os.ReadFile(path)
	must(t, err)
	x, err := gif.DecodeAll(bytes.NewReader(b))
	must(t, err)
	return x
}

func TestGIFTiming(t *testing.T) {
	for n := 1; n <= 62; n++ {
		play := make([]int, n)
		for i := range play {
			play[i] = i
		}
		for _, sec := range []float64{.001, .3, .6, .9, 1.1, 2.4} {
			cols, delay := gifTiming(play, sec)
			sum := 0
			for _, d := range delay {
				if sum += d; d < 2 {
					t.Fatal("短過ぎるコマ", n, sec, delay)
				}
			}
			if len(cols) != len(delay) || cols[0] != 0 || !slices.IsSorted(cols) || sum != max(2, int(sec*100+.5)) {
				t.Fatal("時間", n, sec, cols, delay)
			}
			if sec*100/float64(n) >= 3 && len(cols) != n {
				t.Error("間引き過ぎ", n, sec, len(cols))
			}
		}
	}
}

// 256 色のパレットでも、背景と合わせて 256 色に収める
func TestGIFManyColors(t *testing.T) {
	s := standard()
	s.Cell, s.Dirs, s.Frames, s.Idle, s.GIF, s.GIFScale = [2]int{20, 20}, evenDirs(1), 2, "none", true, 1
	f := &sheetFile{grid: s.grid(12, 1), motions: []*motion{walk}}
	w, h := f.size()
	f.im = image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < 300; i++ {
		set(f.im, i%20, i/20, rgb{uint8(i), uint8(i / 256 * 90), 40})
	}
	for _, back := range []string{"", "#ffffff"} {
		s.GIFBack = back
		p := filepath.Join(t.TempDir(), "a.gif")
		must(t, f.saveGIF(p, 0, 0, .9, &s))
		x := readGIF(t, p)
		for i := 0; i < 300; i++ {
			c, want := color.NRGBAModel.Convert(x.Image[0].At(i%20, i/20)).(color.NRGBA), f.im.NRGBAAt(i%20, i/20)
			if c.A != 255 || max(int(c.R)-int(want.R), int(want.R)-int(c.R)) > 60 {
				t.Fatal("色", i, c, want)
			}
		}
	}
}

// 実際に撮影して確かめる (testRender から呼ぶ)
func testSheets(t *testing.T, r *renderer) {
	m := open(t, sample)
	must(t, r.setModel(m, false))
	quiet := func(string) {}
	shoot := func(s sheetSpec, motions ...*motion) ([]*sheetFile, options) {
		t.Helper()
		o := options{sheetSpec: s, out: t.TempDir(), variants: []string{"chibi"}, motions: motions, colors: 24, eyes: true}
		wait, err := capture(r, m, o, nil, quiet)
		must(t, err)
		f, err := wait()
		must(t, err)
		return f, o
	}
	image1 := func(f *sheetFile) *pixels {
		t.Helper()
		p, err := readImage(f.path)
		must(t, err)
		if w, h := f.size(); p.w != w || p.h != h {
			t.Fatal("シートの大きさ", p.w, p.h, w, h)
		}
		return p
	}
	cut := func(p *pixels, g grid, mo, d, f int) (b []byte) {
		x, y := g.at(mo, d, f)
		for i := 0; i < g.ch; i++ {
			b = append(b, p.rgba[((y+i)*p.w+x)*4:((y+i)*p.w+x+g.cw)*4]...)
		}
		return
	}
	// 並べ方を変えても、同じ向き・同じコマは同じ絵になる
	s := standard()
	s.Sizes, s.Dirs, s.Frames = []int{48}, evenDirs(4), 2
	a, _ := shoot(s, walk, motions[2])
	s.Swap, s.Joined, s.Margin, s.Gap, s.JSON, s.Split = true, true, 5, 3, true, true
	b, o := shoot(s, walk, motions[2])
	if len(a) != 2 || len(b) != 1 || filepath.Base(b[0].path) != "chibi_48px_all_sheet.png" {
		t.Fatal("枚数", len(a), len(b))
	}
	joined := image1(b[0])
	var js struct {
		Frames []struct {
			Filename string
			Frame    struct{ X, Y, W, H int }
			Duration int
		}
		Meta struct {
			FrameTags []struct {
				Name     string
				From, To int
			}
			Slices []struct {
				Keys []struct{ Pivot struct{ X, Y int } }
			}
		}
	}
	raw, err := os.ReadFile(strings.TrimSuffix(b[0].path, ".png") + ".json")
	must(t, err)
	must(t, json.Unmarshal(raw, &js))
	n := 0
	for mo := range a {
		p := image1(a[mo])
		for d := range s.Dirs {
			for f := 0; f < 3; f++ {
				one := cut(joined, b[0].grid, mo, d, f)
				if !slices.Equal(cut(p, a[mo].grid, 0, d, f), one) {
					t.Fatal("絵が違う", mo, d, f)
				}
				x, y := b[0].at(mo, d, f)
				if q := js.Frames[n]; q.Frame.X != x || q.Frame.Y != y || q.Frame.W != 64 {
					t.Error("JSON の位置", q)
				}
				k, err := readImage(filepath.Join(o.out, "chibi_48px_all_frames", js.Frames[n].Filename+".png"))
				if err != nil || !slices.Equal(k.rgba, one) {
					t.Error("1 コマの PNG", err)
				}
				n++
			}
		}
	}
	names := map[string]bool{}
	for _, x := range js.Meta.FrameTags {
		if names[x.Name] || x.From > x.To || x.To >= n {
			t.Error("タグ", x)
		}
		names[x.Name] = true
	}
	if n != len(js.Frames) || !names["walk_left"] || !names["jump_up"] || !names["stand_down"] || len(names) != 12 {
		t.Error("JSON", n, len(js.Frames), names)
	}
	if p := js.Meta.Slices[0].Keys[0].Pivot; p.X != 32 || p.Y < 50 || p.Y > 62 {
		t.Error("足元", p)
	}
	// GIF は、シートの同じコマを拡大したものになる
	for _, back := range []string{"", "#ff00ff"} {
		s = standard()
		s.Sizes, s.Dirs, s.Frames, s.Joined, s.Gap, s.GIF, s.GIFScale, s.GIFBack = []int{48}, evenDirs(4), 4, true, 2, true, 3, back
		g, o := shoot(s, walk, motions[2])
		sheet := image1(g[0])
		for mi, mo := range g[0].motions {
			for d, az := range s.Dirs {
				x := readGIF(t, filepath.Join(o.out, "chibi_48px_all_gif", mo.id+"_"+dirName(az)+".gif"))
				sum := 0
				for i, p := range x.Image {
					sum += x.Delay[i]
					want := cut(sheet, g[0].grid, mi, d, g[0].play()[i])
					if p.Rect != image.Rect(0, 0, 64*3, 64*3) {
						t.Fatal("GIF の大きさ", p.Rect)
					}
					for q := 0; q < 64*3*64*3; q++ {
						c := color.NRGBAModel.Convert(p.At(q%192, q/192)).(color.NRGBA)
						w := want[(q/192/3*64+q%192/3)*4:]
						ok := c == color.NRGBA{w[0], w[1], w[2], 255}
						if w[3] == 0 {
							ok = back == "" && c.A == 0 || back != "" && c == color.NRGBA{255, 0, 255, 255}
						}
						if !ok {
							t.Fatal("GIF の絵が違う", mo.id, dirName(az), i, q, c, w[:4])
						}
					}
				}
				if len(x.Image) != 4 || sum != int(mo.seconds*100+.5) || x.LoopCount != 0 {
					t.Error("GIF の時間", mo.id, len(x.Image), x.Delay, x.LoopCount)
				}
			}
		}
	}
	s = standard()
	s.Sizes, s.Dirs, s.Idle, s.GIF = []int{48}, evenDirs(1), "only", true
	_, o = shoot(s, walk)
	if x := readGIF(t, filepath.Join(o.out, "chibi_48px_gif", "stand_down.gif")); len(x.Image) != 1 {
		t.Error("待機だけの GIF", len(x.Image))
	}
	// 指定した色しか使わない
	hex := filepath.Join(t.TempDir(), "p.hex")
	must(t, os.WriteFile(hex, []byte("1a1c2c\n5d275d\nb13e53\nef7d57\nffcd75\nf4f4f4\n94b0c2\n566c86\n"), 0o644))
	pal, err := loadPalette(hex)
	must(t, err)
	s = standard()
	s.Sizes, s.Palette = []int{64}, hex
	c, _ := shoot(s, walk)
	used := map[rgb]bool{}
	p := image1(c[0])
	for i := 0; i < len(p.rgba); i += 4 {
		if q := rgb(p.rgba[i : i+3]); p.rgba[i+3] > 0 {
			used[q] = true
			if !slices.Contains(pal, q) {
				t.Fatal("パレットにない色", q)
			}
		}
	}
	if len(used) < 5 {
		t.Error("色が少な過ぎる", used)
	}
	// どのプリセットでも、全コマに絵があり、全身なら端で切れない
	for _, x := range presets {
		files, _ := shoot(x.spec, walk, motions[1])
		for _, f := range files {
			p := image1(f)
			for mo := range f.motions {
				for d := range f.dirs {
					for k := range f.steps {
						b, on, edge := cut(p, f.grid, mo, d, k), 0, 0
						for i := 3; i < len(b); i += 4 {
							if q := i / 4; b[i] > 0 {
								on++
								if q%f.cw == 0 || q%f.cw == f.cw-1 || q < f.cw || q/f.cw == f.ch-1 {
									edge++
								}
							}
						}
						if on < f.cw*f.ch/20 || x.spec.Framing == "full" && edge > 0 {
							t.Error("コマがおかしい", x.id, f.path, dirName(f.dirs[d]), k, on, edge)
						}
					}
				}
			}
		}
	}
}
