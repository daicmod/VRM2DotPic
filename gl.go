package main

// OpenGL を Windows API から直接呼ぶ (cgo も外部ライブラリも不要)

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

type proc uintptr

//go:uintptrescapes
func (p proc) call(a ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(uintptr(p), a...)
	return r
}

var gl = map[string]*proc{}

func reg(name string) *proc { p := new(proc); gl[name] = p; return p }

var (
	glGetString, glGetError, glEnable, glDisable  = reg("glGetString"), reg("glGetError"), reg("glEnable"), reg("glDisable")
	glViewport, glClear, glClearColor             = reg("glViewport"), reg("glClear"), reg("glClearColor")
	glDepthFunc, glDepthMask, glBlendFunc         = reg("glDepthFunc"), reg("glDepthMask"), reg("glBlendFunc")
	glGenTextures, glBindTexture, glTexParameteri = reg("glGenTextures"), reg("glBindTexture"), reg("glTexParameteri")
	glTexImage2D, glTexSubImage2D, glGetTexImage  = reg("glTexImage2D"), reg("glTexSubImage2D"), reg("glGetTexImage")
	glDrawArrays, glDrawElements, glPixelStorei   = reg("glDrawArrays"), reg("glDrawElements"), reg("glPixelStorei")
	glActiveTexture, glGenerateMipmap             = reg("glActiveTexture"), reg("glGenerateMipmap")
	glGenFramebuffers, glBindFramebuffer          = reg("glGenFramebuffers"), reg("glBindFramebuffer")
	glFramebufferTexture2D, glCheckFramebuffer    = reg("glFramebufferTexture2D"), reg("glCheckFramebufferStatus")
	glGenRenderbuffers, glBindRenderbuffer        = reg("glGenRenderbuffers"), reg("glBindRenderbuffer")
	glRenderbufferStorage, glFramebufferRender    = reg("glRenderbufferStorage"), reg("glFramebufferRenderbuffer")
	glGenVertexArrays, glBindVertexArray          = reg("glGenVertexArrays"), reg("glBindVertexArray")
	glGenBuffers, glBindBuffer, glBufferData      = reg("glGenBuffers"), reg("glBindBuffer"), reg("glBufferData")
	glVertexAttribPointer, glEnableVertexAttrib   = reg("glVertexAttribPointer"), reg("glEnableVertexAttribArray")
	glCreateShader, glShaderSource, glCompile     = reg("glCreateShader"), reg("glShaderSource"), reg("glCompileShader")
	glGetShaderiv, glGetShaderInfoLog             = reg("glGetShaderiv"), reg("glGetShaderInfoLog")
	glCreateProgram, glAttachShader, glLink       = reg("glCreateProgram"), reg("glAttachShader"), reg("glLinkProgram")
	glGetProgramiv, glUseProgram                  = reg("glGetProgramiv"), reg("glUseProgram")
	glBindAttribLocation, glGetUniformLocation    = reg("glBindAttribLocation"), reg("glGetUniformLocation")
	glUniform1i, glUniform2i, glUniform1fv        = reg("glUniform1i"), reg("glUniform2i"), reg("glUniform1fv")
	glCullFace, glScissor, glReadPixels           = reg("glCullFace"), reg("glScissor"), reg("glReadPixels")
	glUniform2fv, glBlendFuncSeparate             = reg("glUniform2fv"), reg("glBlendFuncSeparate")
	glUniform3fv, glUniform4fv, glUniformMatrix4  = reg("glUniform3fv"), reg("glUniform4fv"), reg("glUniformMatrix4fv")
)

const (
	tex2D, rgbaFmt, redFmt, ubyteT, floatT      = 0x0DE1, 0x1908, 0x1903, 0x1401, 0x1406
	rgba8, srgb8a8, rgba16f, rgba32f, r32f      = 0x8058, 0x8C43, 0x881A, 0x8814, 0x822E
	fbo, rbo, arrayBuf, indexBuf                = 0x8D40, 0x8D41, 0x8892, 0x8893
	nearest, linearF, mipLinear, repeat, clampE = 0x2600, 0x2601, 0x2703, 0x2901, 0x812F
)

var user, gdi, ogl = syscall.NewLazyDLL("user32.dll"), syscall.NewLazyDLL("gdi32.dll"), syscall.NewLazyDLL("opengl32.dll")

// 見えない窓で OpenGL を使えるようにする (コマンド用)
func initHiddenGL() error {
	class, _ := syscall.UTF16PtrFromString("STATIC")
	wnd, _, e := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 1, 1, 0, 0, 0, 0)
	if wnd == 0 {
		return fmt.Errorf("CreateWindowEx: %w", e)
	}
	dc, _, _ := user.NewProc("GetDC").Call(wnd)
	return initGL(dc)
}

// 窓の DC で OpenGL を使えるようにする。呼び出し元は OS スレッドを固定しておくこと
func initGL(dc uintptr) error {
	if err := ogl.Load(); err != nil {
		return err
	}
	pfd := [40]byte{0: 40, 2: 1, 4: 0x25, 9: 32} // DRAW_TO_WINDOW | SUPPORT_OPENGL | DOUBLEBUFFER, 32bit
	f, _, _ := gdi.NewProc("ChoosePixelFormat").Call(dc, uintptr(unsafe.Pointer(&pfd)))
	if r, _, e := gdi.NewProc("SetPixelFormat").Call(dc, f, uintptr(unsafe.Pointer(&pfd))); r == 0 {
		return fmt.Errorf("SetPixelFormat: %w", e)
	}
	rc, _, _ := ogl.NewProc("wglCreateContext").Call(dc)
	if r, _, e := ogl.NewProc("wglMakeCurrent").Call(dc, rc); r == 0 {
		return fmt.Errorf("wglMakeCurrent: %w", e)
	}
	get := ogl.NewProc("wglGetProcAddress")
	for name, p := range gl {
		b, _ := syscall.BytePtrFromString(name)
		a, _, _ := get.Call(uintptr(unsafe.Pointer(b)))
		if a <= 3 || a == ^uintptr(0) { // 1.1 の関数は DLL から直接取る
			q := ogl.NewProc(name)
			if q.Find() != nil {
				return errors.New(T("OpenGL 3.3 以上が必要です (") + name + T(" がありません)"))
			}
			a = q.Addr()
		}
		*p = proc(a)
	}
	if a, _, _ := get.Call(uintptr(unsafe.Pointer(syscall.StringBytePtr("wglSwapIntervalEXT")))); a > 3 {
		proc(a).call(1) // 画面の書き換えに合わせる
	}
	return nil
}

// GPU 上に作った物の組。まとめて片付けられるようにする
type group []struct {
	del *proc
	id  uint32
}

var into = new(group) // いま作った物を記録する先

// 以後に作る物を g に記録する。返した関数で元に戻す
func recordTo(g *group) func() { old := into; into = g; return func() { into = old } }

func (g *group) release() {
	for _, c := range *g {
		id := c.id
		c.del.call(1, uintptr(unsafe.Pointer(&id)))
	}
	*g = nil
}

var deleter = map[*proc]*proc{glGenTextures: reg("glDeleteTextures"), glGenFramebuffers: reg("glDeleteFramebuffers"),
	glGenRenderbuffers: reg("glDeleteRenderbuffers"), glGenVertexArrays: reg("glDeleteVertexArrays"), glGenBuffers: reg("glDeleteBuffers")}

func gen(p *proc) uint32 {
	var id uint32
	p.call(1, uintptr(unsafe.Pointer(&id)))
	*into = append(*into, struct {
		del *proc
		id  uint32
	}{deleter[p], id})
	return id
}

type texture struct {
	id   uint32
	w, h int
}

func newTexture(w, h, internal, format, kind, filter int, data unsafe.Pointer) texture {
	t := texture{gen(glGenTextures), w, h}
	glActiveTexture.call(0x84C0 + 7) // 作業用のユニット
	glBindTexture.call(tex2D, uintptr(t.id))
	glTexParameteri.call(tex2D, 0x2801, uintptr(filter))
	glTexParameteri.call(tex2D, 0x2800, uintptr(min(filter, linearF)))
	glTexImage2D.call(tex2D, 0, uintptr(internal), uintptr(w), uintptr(h), 0, uintptr(format), uintptr(kind), uintptr(data))
	return t
}

func (t texture) use(unit int) {
	glActiveTexture.call(uintptr(0x84C0 + unit))
	glBindTexture.call(tex2D, uintptr(t.id))
}

func (t texture) write(format, kind int, data unsafe.Pointer) {
	t.use(7)
	glTexSubImage2D.call(tex2D, 0, 0, 0, uintptr(t.w), uintptr(t.h), uintptr(format), uintptr(kind), uintptr(data))
}

func (t texture) read(kind int, data unsafe.Pointer) {
	t.use(7)
	glGetTexImage.call(tex2D, 0, rgbaFmt, uintptr(kind), uintptr(data))
}

func newFBO(t texture, depth bool) (uint32, error) {
	id := gen(glGenFramebuffers)
	glBindFramebuffer.call(fbo, uintptr(id))
	glFramebufferTexture2D.call(fbo, 0x8CE0, tex2D, uintptr(t.id), 0)
	if depth {
		r := gen(glGenRenderbuffers)
		glBindRenderbuffer.call(rbo, uintptr(r))
		glRenderbufferStorage.call(rbo, 0x81A6, uintptr(t.w), uintptr(t.h))
		glFramebufferRender.call(fbo, 0x8D00, rbo, uintptr(r))
	}
	if s := glCheckFramebuffer.call(fbo); s != 0x8CD5 {
		return 0, fmt.Errorf(T("描画先を作れません (0x%x)"), s)
	}
	return id, nil
}

type program struct {
	id   uint32
	locs map[string]uintptr
}

func newProgram(vert, frag string, attribs ...string) (*program, error) {
	p := &program{uint32(glCreateProgram.call()), map[string]uintptr{}}
	log := make([]byte, 2048)
	for kind, src := range map[uintptr]string{0x8B31: vert, 0x8B30: frag} {
		s := glCreateShader.call(kind)
		b, _ := syscall.BytePtrFromString(src)
		list := []*byte{b}
		glShaderSource.call(s, 1, uintptr(unsafe.Pointer(&list[0])), 0)
		glCompile.call(s)
		var ok int32
		glGetShaderiv.call(s, 0x8B81, uintptr(unsafe.Pointer(&ok)))
		if ok == 0 {
			glGetShaderInfoLog.call(s, 2048, 0, uintptr(unsafe.Pointer(&log[0])))
			return nil, errors.New(T("シェーダー: ") + string(log))
		}
		glAttachShader.call(uintptr(p.id), s)
	}
	for i, a := range attribs {
		b, _ := syscall.BytePtrFromString(a)
		glBindAttribLocation.call(uintptr(p.id), uintptr(i), uintptr(unsafe.Pointer(b)))
	}
	glLink.call(uintptr(p.id))
	var ok int32
	glGetProgramiv.call(uintptr(p.id), 0x8B82, uintptr(unsafe.Pointer(&ok)))
	if ok == 0 {
		return nil, errors.New(T("シェーダーを結合できません"))
	}
	return p, nil
}

func (p *program) use() { glUseProgram.call(uintptr(p.id)) }

func (p *program) loc(name string) uintptr {
	l, ok := p.locs[name]
	if !ok {
		b, _ := syscall.BytePtrFromString(name)
		l = uintptr(int32(glGetUniformLocation.call(uintptr(p.id), uintptr(unsafe.Pointer(b)))))
		p.locs[name] = l
	}
	return l
}

func (p *program) int(name string, v ...int) {
	if len(v) == 2 {
		glUniform2i.call(p.loc(name), uintptr(v[0]), uintptr(v[1]))
	} else {
		glUniform1i.call(p.loc(name), uintptr(v[0]))
	}
}

func (p *program) float(name string, v ...float64) {
	f := make([]float32, len(v))
	for i := range v {
		f[i] = float32(v[i])
	}
	fn := map[int]*proc{1: glUniform1fv, 2: glUniform2fv, 3: glUniform3fv, 4: glUniform4fv}[len(v)]
	fn.call(p.loc(name), 1, uintptr(unsafe.Pointer(&f[0])))
}
