package main

// ウィンドウと標準ダイアログ (Windows API を直接呼ぶ)

import (
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	comdlg, shell, imm = syscall.NewLazyDLL("comdlg32.dll"), syscall.NewLazyDLL("shell32.dll"), syscall.NewLazyDLL("imm32.dll")
	ole, kernel        = syscall.NewLazyDLL("ole32.dll"), syscall.NewLazyDLL("kernel32.dll")
	procs              = map[string]*syscall.LazyProc{}
)

//go:uintptrescapes
func u32(name string, a ...uintptr) uintptr {
	p := procs[name]
	if p == nil {
		p = user.NewProc(name)
		procs[name] = p
	}
	r, _, _ := p.Call(a...)
	return r
}

func wide(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	if err != nil {
		p = new(uint16)
	}
	return p
}

type message struct {
	hwnd    uintptr
	msg     uint32
	wp, lp  uintptr
	time    uint32
	x, y    int32
	private uint32
}
type window struct {
	msg      message // スタックに置くと、移動したときに Windows が古い番地へ書いてしまう
	hwnd, dc uintptr
	w, h     int
	fbo      uint32 // 描き込み先。0 なら画面
	in       input
	high     rune // サロゲートペアの前半
	queue    []func()
	closing  bool
	event    bool   // ボタンやキーなど、まとめずに 1 つずつ描画へ渡す出来事があった
	touched  bool   // 描き直しが必要
	paint    func() // 1 フレーム描く
	drop     func(string)
	painting bool
	scale    float64
}

var win *window

func lo16(v uintptr) float64 { return float64(int16(v)) }
func hi16(v uintptr) float64 { return float64(int16(v >> 16)) }

func wndProc(hwnd, msg, wp, lp uintptr) uintptr {
	w := win
	button := func(i int, down bool) {
		w.in.x, w.in.y = lo16(lp), hi16(lp)
		w.in.shift, w.in.ctrl = wp&4 != 0, wp&8 != 0
		if w.in.down[i] = down; down {
			w.in.pressed[i] = true
			u32("SetCapture", hwnd)
		} else {
			w.in.released[i] = true
			if w.in.down == [3]bool{} {
				u32("ReleaseCapture")
			}
		}
		w.event, w.touched = true, true
	}
	switch msg {
	case 0x0005: // WM_SIZE
		w.w, w.h = int(uint16(lp)), int(uint16(lp>>16))
		w.touched = true
	case 0x000F: // WM_PAINT。大きさの変更中やダイアログの表示中もここから描く
		u32("ValidateRect", hwnd, 0)
		w.frame()
		return 0
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x0024: // WM_GETMINMAXINFO
		p := (*[10]int32)(*(*unsafe.Pointer)(unsafe.Pointer(&lp)))
		p[6], p[7] = int32(900*w.scale), int32(560*w.scale)
	case 0x0010: // WM_CLOSE
		w.closing, w.touched, w.event = true, true, true
		return 0
	case 0x0200:
		w.in.x, w.in.y, w.touched = lo16(lp), hi16(lp), true
		w.in.shift, w.in.ctrl = wp&4 != 0, wp&8 != 0
		return 0
	case 0x0201, 0x0203:
		w.in.double = msg == 0x0203
		button(0, true)
		return 0
	case 0x0202:
		button(0, false)
		return 0
	case 0x0204, 0x0206:
		button(1, true)
		return 0
	case 0x0205:
		button(1, false)
		return 0
	case 0x0207, 0x0209:
		button(2, true)
		return 0
	case 0x0208:
		button(2, false)
		return 0
	case 0x0215: // WM_CAPTURECHANGED。別の窓に奪われたら離したことにする
		if w.in.down != [3]bool{} {
			w.in.released, w.in.down, w.event, w.touched = w.in.down, [3]bool{}, true, true
		}
	case 0x020A:
		w.in.wheel += hi16(wp) / 120
		w.touched = true
		return 0
	case 0x0100, 0x0104: // WM_KEYDOWN, WM_SYSKEYDOWN
		w.in.shift, w.in.ctrl = u32("GetKeyState", 0x10)&0x8000 != 0, u32("GetKeyState", 0x11)&0x8000 != 0
		if msg == 0x0100 {
			w.in.keys = append(w.in.keys, int(wp))
			w.event, w.touched = true, true
			return 0
		}
	case 0x0102: // WM_CHAR。日本語入力の確定文字もここに来る
		r := rune(wp)
		if utf16.IsSurrogate(r) {
			if w.high == 0 {
				w.high = r
				return 0
			}
			r, w.high = utf16.DecodeRune(w.high, r), 0
		}
		if r >= 32 && r != 127 {
			w.in.chars = append(w.in.chars, r)
			w.touched = true
		}
		return 0
	case 0x0233: // WM_DROPFILES
		n, _, _ := shell.NewProc("DragQueryFileW").Call(wp, 0, 0, 0)
		b := make([]uint16, n+1)
		shell.NewProc("DragQueryFileW").Call(wp, 0, uintptr(unsafe.Pointer(&b[0])), n+1)
		shell.NewProc("DragFinish").Call(wp)
		path := syscall.UTF16ToString(b)
		w.later(func() { w.drop(path) })
		return 0
	case 0x02E0: // WM_DPICHANGED
		w.scale, w.touched = float64(uint16(wp))/96, true
		r := *(*[4]int32)(*(*unsafe.Pointer)(unsafe.Pointer(&lp)))
		u32("SetWindowPos", hwnd, 0, uintptr(r[0]), uintptr(r[1]), uintptr(r[2]-r[0]), uintptr(r[3]-r[1]), 0x14)
		return 0
	}
	return u32("DefWindowProcW", hwnd, msg, wp, lp)
}

// フレームを描き終えてから実行する (ダイアログなど、途中で別の描画が走る処理のため)
func (w *window) later(f func()) { w.queue, w.touched = append(w.queue, f), true }

func openWindow(title string, width, height int, hidden bool) (*window, error) {
	user.NewProc("SetProcessDpiAwarenessContext").Call(^uintptr(3)) // モニターごとの拡大率に対応
	ole.NewProc("OleInitialize").Call(0)
	w := &window{scale: 1}
	win = w
	inst, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	class := struct {
		size, style        uint32
		proc               uintptr
		cls, wnd           int32
		inst, icon, cursor uintptr
		back               uintptr
		menu, name         *uint16
		small              uintptr
	}{style: 0x2B, proc: syscall.NewCallback(wndProc), inst: inst, name: wide("VRMViewer")} // OWNDC | DBLCLKS | HREDRAW | VREDRAW
	class.size = uint32(unsafe.Sizeof(class))
	class.cursor = u32("LoadCursorW", 0, 32512)
	class.icon = u32("LoadIconW", 0, 32512)
	if r, _, e := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&class))); r == 0 {
		return nil, e
	}
	if f := user.NewProc("GetDpiForSystem"); f.Find() == nil {
		d, _, _ := f.Call()
		w.scale = float64(d) / 96
	}
	size := func(v int, screen uintptr) uintptr {
		return uintptr(math.Min(float64(v)*w.scale, float64(u32("GetSystemMetrics", screen))*.92))
	}
	const useDefault = 0x80000000
	hwnd, _, e := user.NewProc("CreateWindowExW").Call(0x10, uintptr(unsafe.Pointer(class.name)), uintptr(unsafe.Pointer(wide(title))), 0x02CF0000,
		useDefault, useDefault, size(width, 0), size(height, 1), 0, 0, inst, 0)
	if hwnd == 0 {
		return nil, e
	}
	w.hwnd = hwnd
	if f := user.NewProc("GetDpiForWindow"); f.Find() == nil {
		d, _, _ := f.Call(hwnd)
		w.scale = float64(d) / 96
	}
	if d := syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute"); d.Find() == nil { // 暗いタイトルバー
		on := int32(1)
		d.Call(hwnd, 20, uintptr(unsafe.Pointer(&on)), 4)
	}
	w.dc = u32("GetDC", hwnd)
	if err := initGL(w.dc); err != nil {
		return nil, err
	}
	if !hidden {
		u32("ShowWindow", hwnd, 1)
		u32("SetForegroundWindow", hwnd)
	}
	return w, nil
}

func (w *window) frame() {
	if w.painting || w.paint == nil || w.w < 1 || w.h < 1 {
		return
	}
	w.painting = true
	defer func() { w.painting = false }()
	w.touched = false
	w.paint()
	w.in.pressed, w.in.released, w.in.double, w.in.wheel, w.in.keys, w.in.chars = [3]bool{}, [3]bool{}, false, 0, nil, nil
	if w.fbo == 0 {
		gdiCall("SwapBuffers", w.dc)
	}
}

// wait は次に描くまで待ってよい時間 (ミリ秒)。閉じたら戻る
func (w *window) loop(wait func() uint32) {
	m := &w.msg
	for {
		w.event = false
		for !w.event && u32("PeekMessageW", uintptr(unsafe.Pointer(m)), 0, 0, 0, 1) != 0 {
			if m.msg == 0x12 {
				return
			}
			u32("TranslateMessage", uintptr(unsafe.Pointer(m)))
			// 直前のキーに続く WM_CHAR を同じフレームで受け取る
			u32("DispatchMessageW", uintptr(unsafe.Pointer(m)))
			for m.msg == 0x100 && u32("PeekMessageW", uintptr(unsafe.Pointer(m)), 0, 0x102, 0x102, 1) != 0 {
				u32("DispatchMessageW", uintptr(unsafe.Pointer(m)))
			}
		}
		if t := wait(); w.touched || t == 0 {
			w.frame()
		} else {
			u32("MsgWaitForMultipleObjectsEx", 0, 0, uintptr(t), 0x4FF, 4) // 4: 取り残したメッセージがあればすぐ戻る
			if t != 0xFFFFFFFF {
				w.touched = true
			}
		}
		for len(w.queue) > 0 {
			f := w.queue[0]
			w.queue = w.queue[1:]
			f()
			w.touched = true
		}
	}
}

func (w *window) quit() { u32("PostQuitMessage", 0) }

func (w *window) title(s string) { u32("SetWindowTextW", w.hwnd, uintptr(unsafe.Pointer(wide(s)))) }

// ---- ダイアログ ----

// 種類: 0x10 エラー(OK) / 0x33 はい・いいえ・キャンセル。戻り値は 6 はい 7 いいえ 2 キャンセル
var messageBox = func(title, text string, kind uintptr) int {
	return int(u32("MessageBoxW", win.hwnd, uintptr(unsafe.Pointer(wide(text))), uintptr(unsafe.Pointer(wide(title))), kind))
}

type openFileName struct {
	size             uint32
	owner, inst      uintptr
	filter, custom   *uint16
	maxCustom, index uint32
	file             *uint16
	maxFile          uint32
	fileTitle        *uint16
	maxTitle         uint32
	dir, title       *uint16
	flags            uint32
	offset, ext      uint16
	defExt           *uint16
	data, hook       uintptr
	template         *uint16
	reserved         uintptr
	reserved2, ex    uint32
}

// ファイルを選ぶ。patterns は "*.png;*.jpg" の形。やめたら ""
var chooseFile = func(save bool, title, name, kind, patterns string) string {
	buf := make([]uint16, 4096)
	dir := filepath.Dir(name)
	if !filepath.IsAbs(name) {
		dir = ""
	}
	base := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 {
			return '_'
		}
		return r
	}, filepath.Base(name))
	if name == "" || strings.HasSuffix(name, `\`) {
		base = ""
	}
	copy(buf[:len(buf)-1], utf16.Encode([]rune(base)))
	filter := utf16.Encode([]rune(kind + " (" + patterns + ")\x00" + patterns + "\x00\x00"))
	ext, _, _ := strings.Cut(strings.TrimPrefix(patterns, "*."), ";")
	o := &openFileName{owner: win.hwnd, filter: &filter[0], file: &buf[0], maxFile: uint32(len(buf)), title: wide(title), defExt: wide(ext), flags: 0x80000 | 0x8 | 0x800 | 0x4}
	if dir != "" {
		o.dir = wide(dir)
	}
	o.size = uint32(unsafe.Sizeof(*o))
	fn := "GetOpenFileNameW"
	if save {
		fn = "GetSaveFileNameW"
		o.flags |= 0x2 // 上書きの確認
	} else {
		o.flags |= 0x1000
	}
	r, _, _ := comdlg.NewProc(fn).Call(uintptr(unsafe.Pointer(o)))
	runtime.KeepAlive(o)
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

var chooseFolder = func(title string) string {
	info := &struct {
		owner, root uintptr
		name, title *uint16
		flags       uint32
		fn, param   uintptr
		image       int32
	}{owner: win.hwnd, title: wide(title), flags: 0x51}
	id, _, _ := shell.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(info)))
	if id == 0 {
		return ""
	}
	buf := make([]uint16, 32768)
	shell.NewProc("SHGetPathFromIDListEx").Call(id, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0)
	ole.NewProc("CoTaskMemFree").Call(id)
	return syscall.UTF16ToString(buf)
}

var customColors [16]uint32

var chooseColor = func(c [3]float64) ([3]float64, bool) {
	v := uint32(rgbColor(c))
	cc := &struct {
		size        uint32
		owner, inst uintptr
		result      uint32
		custom      *[16]uint32
		flags       uint32
		data, hook  uintptr
		template    *uint16
	}{owner: win.hwnd, result: v>>24 | v>>8&0xFF00 | v<<8&0xFF0000, custom: &customColors, flags: 3}
	cc.size = uint32(unsafe.Sizeof(*cc))
	r, _, _ := comdlg.NewProc("ChooseColorW").Call(uintptr(unsafe.Pointer(cc)))
	x := cc.result
	return [3]float64{float64(x&255) / 255, float64(x>>8&255) / 255, float64(x>>16&255) / 255}, r != 0
}

func openInExplorer(path string) {
	shell.NewProc("ShellExecuteW").Call(win.hwnd, 0, uintptr(unsafe.Pointer(wide(path))), 0, 0, 1)
}

// ---- クリップボード ----

func setClipboard(s string) {
	if u32("OpenClipboard", win.hwnd) == 0 {
		return
	}
	defer u32("CloseClipboard")
	u32("EmptyClipboard")
	b := append(utf16.Encode([]rune(s)), 0)
	h, _, _ := kernel.NewProc("GlobalAlloc").Call(2, uintptr(len(b)*2))
	if h == 0 {
		return
	}
	p, _, _ := kernel.NewProc("GlobalLock").Call(h)
	copy(unsafe.Slice((*uint16)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), len(b)), b)
	kernel.NewProc("GlobalUnlock").Call(h)
	u32("SetClipboardData", 13, h)
}

func getClipboard() string {
	if u32("OpenClipboard", win.hwnd) == 0 {
		return ""
	}
	defer u32("CloseClipboard")
	h := u32("GetClipboardData", 13)
	if h == 0 {
		return ""
	}
	p, _, _ := kernel.NewProc("GlobalLock").Call(h)
	if p == 0 {
		return ""
	}
	defer kernel.NewProc("GlobalUnlock").Call(h)
	n, _, _ := kernel.NewProc("GlobalSize").Call(h)
	return syscall.UTF16ToString(unsafe.Slice((*uint16)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), n/2))
}

// 日本語入力の変換中の文字をカーソルの位置に出す
func (w *window) placeIME(x, y float64) {
	h, _, _ := imm.NewProc("ImmGetContext").Call(w.hwnd)
	if h == 0 {
		return
	}
	form := struct {
		style uint32
		x, y  int32
		area  [4]int32
	}{style: 2, x: int32(x), y: int32(y)}
	imm.NewProc("ImmSetCompositionWindow").Call(h, uintptr(unsafe.Pointer(&form)))
	imm.NewProc("ImmReleaseContext").Call(w.hwnd, h)
}
