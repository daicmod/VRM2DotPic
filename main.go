// VRM -> ドット絵シート
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
)

const usage = `VRM からドット絵のシートを作る

  vrmdot model.vrm out              1 体。out にシートを保存
  vrmdot a.vrm b.vrm フォルダ out   一括。out\モデル名 にそれぞれ保存 (*.vrm も可)
  vrmdot script --help              台本 (JSON) でモデルを編集する
  vrmdot mcp                        AI エージェント用の MCP サーバー

  内容    --variants normal chibi   --motion walk run jump wave idle bow cheer 踊り.vrma
          --expr 名前=値   --pose pose.json   --config 設定.json   --no-eyes
  大きさ  --sizes 48 64 96 (身長 px、12〜256)   --cell 48x64 (1 コマ。省略すると身長に合わせる)
  向き    --dirs 8 (1 2 4 8 16)   --dirs down left right up (並べる順)   --dirs 0 22.5 45 (角度)
  カメラ  --elev 10 (見下ろす角度 0〜80)   --framing full / bust / face
  配置    --frames 8   --idle first / middle / none / only   --swap (縦横を入れ替え)
          --joined (全部の動きを 1 枚に)   --margin 0   --gap 0   --split (1 コマずつの PNG も)
  GIF     --gif (動く GIF も。動きと向きごとに 1 つ)   --gif-scale 2 (拡大率 1〜8)   --gif-back "#ffffff" (背景。省略すると透明)
  連携    --json (Aseprite 形式)   --prefix 文字
  色      --colors 24   --palette 色.gpl (.hex .png も可)
  まとめ  --preset standard / rpgmaker / side / topdown / quarter / face / 自作.json
  その他  --time (所要時間)   --lang ja / en (表示する言語)`

type args struct {
	inputs []string
	batch  bool
	pose   string
	config string
	expr   []string
	time   bool
	options
}

func parse(in []string) (a args, err error) {
	a.colors, a.eyes, a.sheetSpec = 24, true, standard()
	for i, s := range in { // ほかの指定は、書いた順番によらずプリセットより優先する
		if s == "--preset" {
			if i+1 == len(in) {
				return a, errors.New(T("--preset の名前がありません"))
			}
			if a.sheetSpec, err = findPreset(in[i+1]); err != nil {
				return a, err
			}
		}
	}
	number := func(key, s string, to *int) error {
		n, err := strconv.Atoi(s)
		if err != nil {
			return errors.New(key + T(" は整数で指定してください: ") + s)
		}
		*to = n
		return nil
	}
	key, cell := "", false
	var pos, sizes, dirs []string
	for _, s := range in {
		switch {
		case s == "--no-eyes":
			a.eyes, key = false, ""
		case s == "--time":
			a.time, key = true, ""
		case s == "--swap":
			a.Swap, key = true, ""
		case s == "--joined":
			a.Joined, key = true, ""
		case s == "--split":
			a.Split, key = true, ""
		case s == "--gif":
			a.GIF, key = true, ""
		case s == "--json":
			a.JSON, key = true, ""
		case strings.HasPrefix(s, "--"):
			key = s
		case key == "--variants":
			if s != "normal" && s != "chibi" {
				return a, errors.New(T("--variants は normal か chibi です: ") + s)
			}
			a.variants = append(a.variants, s)
		case key == "--sizes":
			sizes = append(sizes, s)
		case key == "--dirs":
			dirs = append(dirs, s)
		case key == "--cell":
			if a.Cell, err = parseCell(s); err != nil {
				return a, err
			}
			key, cell = "", true
		case key == "--elev":
			if a.Elev, err = strconv.ParseFloat(s, 64); err != nil {
				return a, errors.New(T("--elev は数で指定してください: ") + s)
			}
			key = ""
		case key == "--framing":
			a.Framing, key = s, ""
		case key == "--idle":
			a.Idle, key = s, ""
		case key == "--palette":
			a.Palette, key = s, ""
		case key == "--prefix":
			a.Prefix, key = s, ""
		case key == "--preset":
			key = ""
		case key == "--gif-back":
			if a.GIF, a.GIFBack, key = true, s, ""; s == "none" {
				a.GIFBack = ""
			}
		case key == "--margin", key == "--gap", key == "--frames", key == "--gif-scale":
			to := map[string]*int{"--margin": &a.Margin, "--gap": &a.Gap, "--frames": &a.Frames, "--gif-scale": &a.GIFScale}[key]
			if err = number(key, s, to); err != nil {
				return a, err
			}
			a.GIF = a.GIF || key == "--gif-scale"
			key = ""
		case key == "--colors":
			if a.colors, err = strconv.Atoi(s); err != nil {
				return a, errors.New(T("--colors は数で指定してください: ") + s)
			}
			key = ""
		case key == "--motion":
			mo, err := findMotion(s)
			if err != nil {
				return a, err
			}
			for _, x := range a.motions {
				if x.id == mo.id {
					return a, errors.New(T("同じ名前の動きが 2 つあります: ") + mo.id)
				}
			}
			a.motions = append(a.motions, mo)
		case key == "--expr":
			a.expr = append(a.expr, s)
			key = ""
		case key == "--config":
			a.config, key = s, ""
		case key == "--pose":
			a.pose, key = s, ""
		case key != "":
			return a, errors.New(T("不明な指定です: ") + key)
		default:
			pos = append(pos, s)
		}
	}
	if len(pos) < 2 {
		return a, errors.New(T(usage))
	}
	if a.colors < 6 || a.colors > 64 {
		return a, errors.New(T("色数は 6〜64 にしてください(固定色を 5 色使います)"))
	}
	a.out = pos[len(pos)-1]
	if st, e := os.Stat(a.out); strings.EqualFold(filepath.Ext(a.out), ".vrm") || e == nil && !st.IsDir() {
		return a, errors.New(T("最後には出力先のフォルダを指定してください: ") + a.out)
	}
	if a.inputs, a.batch, err = expand(pos[:len(pos)-1]); err != nil {
		return a, err
	}
	if a.variants == nil {
		a.variants = []string{"normal", "chibi"}
	}
	if a.motions == nil {
		a.motions = []*motion{walk}
	}
	if dirs != nil {
		if a.Dirs, err = parseDirs(dirs); err != nil {
			return a, err
		}
	}
	if sizes != nil {
		if a.Sizes, err = parseSizes(sizes); err != nil {
			return a, err
		}
		if !cell {
			a.Cell = [2]int{} // プリセットのコマは、別の身長には合わない
		}
	} else if cell && a.Cell[1] > 0 {
		a.Sizes = []int{a.fitSize()}
	}
	_, err = a.check(len(a.motions))
	return a, err
}

// フォルダとワイルドカードをファイルの一覧にする。一括モードかどうかも返す
func expand(in []string) (files []string, batch bool, err error) {
	batch = len(in) > 1
	seen := map[string]bool{}
	for _, s := range in {
		found, dir, pattern := []string{s}, "", ""
		if st, e := os.Stat(s); e == nil && st.IsDir() {
			dir, pattern = s, "*.vrm"
		} else if e != nil && strings.ContainsAny(s, "*?") {
			dir, pattern = filepath.Split(s)
		}
		if pattern != "" {
			batch, found = true, nil
			list, e := os.ReadDir(filepath.Clean(dir))
			if e != nil {
				return nil, batch, e
			}
			for _, x := range list { // Windows に合わせて大文字小文字を区別しない
				if ok, _ := filepath.Match(strings.ToLower(pattern), strings.ToLower(x.Name())); ok && !x.IsDir() {
					found = append(found, filepath.Join(dir, x.Name()))
				}
			}
		}
		if len(found) == 0 {
			return nil, batch, errors.New(T("VRM が見つかりません: ") + s)
		}
		for _, f := range found {
			key, _ := filepath.Abs(f)
			if key = strings.ToLower(key); !seen[key] {
				seen[key] = true
				files = append(files, f)
			}
		}
	}
	return
}

// モデルごとの出力フォルダ。同じ名前のモデルがあれば _2, _3 を付けて混ざらないようにする
func outputDirs(files []string, out string) []string {
	used, dirs := map[string]bool{}, make([]string, len(files))
	for i, f := range files {
		stem := strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
		name := stem
		for n := 2; used[strings.ToLower(name)]; n++ {
			name = fmt.Sprintf("%s_%d", stem, n)
		}
		used[strings.ToLower(name)] = true
		dirs[i] = filepath.Join(out, name)
	}
	return dirs
}

func run(a args) error {
	begin := time.Now()
	if a.config != "" {
		if err := loadSettings(a.config); err != nil {
			return err
		}
	}
	var mu sync.Mutex
	timer := func(prefix string) func(string) {
		return func(name string) {
			if a.time {
				mu.Lock()
				fmt.Fprintf(os.Stderr, "%6.0f ms  %s%s\n", time.Since(begin).Seconds()*1000, prefix, name)
				mu.Unlock()
			}
		}
	}
	dirs := []string{a.out}
	laps := []func(string){timer("")}
	if a.batch {
		dirs, laps = outputDirs(a.inputs, a.out), nil
		for _, d := range dirs {
			laps = append(laps, timer(filepath.Base(d)+": "))
		}
	}
	// 解析とテクスチャの展開は、OpenGL の準備や前のモデルの描画と並行に進める (先読みは 1 体分。増やしても速くならず、メモリだけ増える)
	queue := make(chan loaded, 1)
	go func() {
		for i, f := range a.inputs {
			queue <- load(f, laps[i])
		}
	}()
	if err := initHiddenGL(); err != nil {
		return err
	}
	timer("")(T("OpenGL の準備"))
	r, err := newRenderer()
	if err != nil {
		return err
	}
	timer("")(T("シェーダー"))

	var finish sync.WaitGroup
	slots := make(chan bool, 3) // 仕上げ待ちが溜まり過ぎないように
	failed, count := 0, 0
	for i, f := range a.inputs {
		slots <- true
		wait, err := one(r, <-queue, a, dirs[i], laps[i])
		finish.Add(1)
		go func() { // 仕上げを待つ間に次のモデルを描く
			defer finish.Done()
			var files []*sheetFile
			if err == nil {
				files, err = wait()
			}
			<-slots
			mu.Lock()
			defer mu.Unlock()
			count++
			if err != nil {
				failed++
			}
			switch {
			case a.batch && err != nil:
				fmt.Fprintf(os.Stderr, T("[%d/%d] 失敗 %s: %v\n"), count, len(a.inputs), f, err)
			case a.batch:
				fmt.Printf("[%d/%d] %s\n", count, len(a.inputs), dirs[i])
			case err != nil:
				fmt.Fprintln(os.Stderr, err)
			default:
				for _, f := range files {
					fmt.Println(f.path)
				}
			}
		}()
	}
	finish.Wait()
	if a.batch {
		t := time.Since(begin).Seconds()
		fmt.Printf(T("%d 体中 %d 体完了 (%.1f 秒、1 体あたり %.2f 秒)\n"), len(a.inputs), len(a.inputs)-failed, t, t/float64(len(a.inputs)))
	}
	timer("")(T("完了"))
	if failed > 0 {
		return errReported
	}
	return nil
}

var errReported = errors.New("失敗したモデルがあります") // 内容は表示済み

// 1 体を指定どおりに撮影する。返した関数で仕上げの完了を待つ
func one(r *renderer, l loaded, a args, out string, lap func(string)) (wait func() ([]*sheetFile, error), err error) {
	defer func() {
		if e := recover(); e != nil { // おかしなデータで落ちても、残りのモデルは続ける
			err = fmt.Errorf(T("処理できないモデルです: %v"), e)
		}
	}()
	if l.err != nil {
		return nil, l.err
	}
	m := l.m
	a.out = out
	var custom *pose
	if a.pose != "" {
		if custom, err = loadPose(a.pose); err != nil {
			return nil, err
		}
		for k, v := range custom.Expressions {
			m.weights[k] = v
		}
	}
	for _, e := range a.expr {
		i := strings.LastIndex(e, "=")
		v, err := strconv.ParseFloat(e[i+1:], 64)
		if i < 0 || err != nil {
			return nil, errors.New(T("--expr は 名前=値 の形で指定してください: ") + e)
		}
		m.weights[e[:i]] = v
	}
	for k := range m.weights {
		if _, ok := m.expr[k]; !ok {
			return nil, errors.New(T("表情がありません: ") + k)
		}
	}
	if err := r.setModel(m, false); err != nil {
		return nil, err
	}
	lap(T("モデルの転送"))
	return capture(r, m, a.options, custom, lap)
}

var gui string // build.bat が VRMViewer.exe を作るときに "1" にする

func runGUI(path string) error {
	w, err := openWindow("VRMViewer", 1320, 860, false)
	if err != nil {
		return err
	}
	a, err := newApp(w)
	if err != nil {
		return err
	}
	if path != "" {
		a.later(func() { a.open(path) })
	}
	w.loop(a.wait)
	return nil
}

func main() {
	runtime.LockOSThread() // OpenGL は 1 つの OS スレッドからしか使えない
	var err error
	if os.Args, err = chooseLang(os.Args); err != nil && gui == "" {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if gui != "" {
		path := ""
		if len(os.Args) > 1 {
			path = os.Args[1]
		}
		if err := runGUI(path); err != nil {
			win = &window{}
			messageBox(T("起動できませんでした"), err.Error(), 0x10)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && (os.Args[1] == "script" || os.Args[1] == "mcp") {
		err := error(nil)
		if os.Args[1] == "mcp" {
			err = runMCP(os.Stdin, os.Stdout)
		} else {
			err = runScript(os.Args[2:], os.Stdin, os.Stdout)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	a, err := parse(os.Args[1:])
	debug.SetGCPercent(25) // 一括では画像の作業領域が次々に出るので、こまめに掃除する
	if !a.batch {          // 1 体なら一瞬で終わるので、掃除はメモリが増え過ぎたときだけ
		debug.SetGCPercent(-1)
		debug.SetMemoryLimit(2 << 30)
	}
	if err == nil {
		err = run(a)
	}
	if err != nil {
		if err != errReported {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
}
