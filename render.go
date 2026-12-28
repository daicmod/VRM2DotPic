package main

import (
	"slices"
	"sort"
	"strings"
	"unsafe"
)

const vertSrc = `#version 330
uniform mat4 u_vp; uniform sampler2D u_joints; uniform float u_outline; uniform vec4 u_uv;
in vec3 in_pos; in vec3 in_nrm; in vec2 in_tex; in vec4 in_joint; in vec4 in_weight;
out vec3 v_nrm; out vec2 v_uv;
mat4 joint(float f){ int i=int(f+.5);
  return transpose(mat4(texelFetch(u_joints,ivec2(0,i),0),texelFetch(u_joints,ivec2(1,i),0),
                        texelFetch(u_joints,ivec2(2,i),0),vec4(0,0,0,1))); }
void main(){
  mat4 m=joint(in_joint.x)*in_weight.x+joint(in_joint.y)*in_weight.y
        +joint(in_joint.z)*in_weight.z+joint(in_joint.w)*in_weight.w;
  v_nrm=normalize(mat3(m)*in_nrm);
  v_uv=in_tex*u_uv.zw+u_uv.xy;
  gl_Position=u_vp*vec4((m*vec4(in_pos,1)).xyz+v_nrm*u_outline,1);
}`

// u_style: 0=MToon 1=ドット絵用の陰影 2=テクスチャのみ 3=輪郭線。u_alpha: 0=不透明 1=切り抜き 2=半透明
const fragSrc = `#version 330
uniform sampler2D u_base, u_shadetex, u_emitex; uniform int u_style, u_alpha, u_unlit;
uniform vec4 u_color; uniform vec3 u_shade, u_emissive, u_light, u_line; uniform vec2 u_range;
uniform float u_cutoff, u_threshold;
in vec3 v_nrm; in vec2 v_uv; out vec4 o;
void main(){
  vec4 t=texture(u_base,v_uv)*u_color;
  if(u_alpha==1){ if(t.a<=u_cutoff) discard; t.a=1.; }
  else if(u_alpha==0) t.a=1.;
  else if(t.a<.002) discard;
  vec3 n=normalize(v_nrm); if(!gl_FrontFacing) n=-n;
  float d=dot(n,u_light);
  vec3 c=t.rgb;
  if(u_style==3) c=u_line;
  else if(u_style==1){ if(u_unlit==0 && d<=u_threshold) c*=u_shade; }
  else if(u_style==0){
    float k=clamp((d-u_range.x)/max(u_range.y-u_range.x,1e-4),0.,1.);
    c=mix(u_shade*texture(u_shadetex,v_uv).rgb,c,k)+u_emissive*texture(u_emitex,v_uv).rgb;
  }
  o=vec4(c*t.a,t.a);
}`
const lineVert = `#version 330
uniform mat4 u_vp; in vec3 in_pos; out float v; void main(){ gl_Position=u_vp*vec4(in_pos.xy,0,1); v=in_pos.z; }`
const lineFrag = `#version 330
in float v; out vec4 o; void main(){ o=vec4(vec3(v),1); }`
const quadSrc = `#version 330
void main(){ gl_Position=vec4(gl_VertexID==1?3:-1,gl_VertexID==2?3:-1,0,1); }`
const postSrc = `#version 330
uniform sampler2D u_src; uniform int u_n; out vec4 o;
void main(){
  vec4 s=vec4(0); ivec2 p=ivec2(gl_FragCoord.xy)*u_n;
  for(int y=0;y<u_n;y++) for(int x=0;x<u_n;x++) s+=texelFetch(u_src,p+ivec2(x,y),0);
  s/=float(u_n*u_n);
  vec3 c=clamp(s.rgb/max(s.a,1e-5),0.,1.);
  c=mix(c*12.92,1.055*pow(max(c,vec3(1e-6)),vec3(1./2.4))-.055,step(.0031308,c));
  o=vec4(c,s.a);
}`
const cellSrc = `#version 330
uniform sampler2D u_src, u_x, u_y; uniform int u_k; uniform ivec2 u_at; out vec4 o;
ivec2 size;
vec4 px(ivec2 p){
  if(p.x<0||p.y<0||p.x>=size.x||p.y>=size.y) return vec4(0);
  vec4 c=texelFetch(u_src,ivec2(p.x,size.y-1-p.y),0); return vec4(c.rgb*c.a,c.a); }
void main(){
  size=textureSize(u_src,0); ivec2 p=(ivec2(gl_FragCoord.xy)-u_at)*u_k; vec4 s=vec4(0);
  for(int j=0;j<u_k;j++){
    float y=texelFetch(u_y,ivec2(p.y+j,0),0).r; int y0=int(floor(y)); float v=y-float(y0);
    if(y0<-1||y0>=size.y) continue;
    for(int i=0;i<u_k;i++){
      float x=texelFetch(u_x,ivec2(p.x+i,0),0).r; int x0=int(floor(x)); float u=x-float(x0);
      s+=mix(mix(px(ivec2(x0,y0)),px(ivec2(x0+1,y0)),u),mix(px(ivec2(x0,y0+1)),px(ivec2(x0+1,y0+1)),u),v);
    } }
  o=s/float(u_k*u_k);
}`

const superSize = 3 // ドット絵用に何倍で描いて縮めるか

const (
	styleMToon = iota
	styleSprite
	styleTexture
	styleLine
)

func contains(s string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

type drawItem struct {
	vao, count uintptr
	geom, mat  int // mat = -1 は材質なし
	id         partID
}
type geomGPU struct {
	vbo     uint32 // 位置と法線。表情で変わる
	joints  texture
	weights []float64
	version int
}
type texGPU struct {
	texture
	src  any // 元のデータ。差し替わったら送り直す
	objs *group
}

// 画面表示用の描き込み先
type surface struct {
	w, h     int
	big, out texture
	bigFBO   uint32
	outFBO   uint32
	objs     group
}
type renderer struct {
	m                      *model
	mesh, post, cell, line *program
	bigTex, frame, white   texture
	bigFBO, frameFBO, quad uint32
	grid                   uint32
	objs                   group // 今のモデルの分
	geoms                  []geomGPU
	items                  []drawItem
	tex                    map[int]texGPU
	vp                     mat4
	light                  vec3
	surf                   surface
}

func newRenderer() (r *renderer, err error) {
	r = &renderer{}
	if r.mesh, err = newProgram(vertSrc, fragSrc, "in_pos", "in_nrm", "in_tex", "in_joint", "in_weight"); err != nil {
		return
	}
	if r.post, err = newProgram(quadSrc, postSrc); err != nil {
		return
	}
	if r.cell, err = newProgram(quadSrc, cellSrc); err != nil {
		return
	}
	if r.line, err = newProgram(lineVert, lineFrag, "in_pos"); err != nil {
		return
	}
	var g []float32
	for i := -10; i <= 10; i++ {
		c, x := float32(.05), float32(i)/5
		if i == 0 {
			c = .15
		}
		g = append(g, x, -2, c, x, 2, c, -2, x, c, 2, x, c)
	}
	r.grid = gen(glGenVertexArrays)
	glBindVertexArray.call(uintptr(r.grid))
	buffer(arrayBuf, len(g)*4, unsafe.Pointer(&g[0]))
	glEnableVertexAttrib.call(0)
	glVertexAttribPointer.call(0, 3, floatT, 0, 12, 0)
	glPixelStorei.call(0x0CF5, 1)
	glPixelStorei.call(0x0D05, 1)
	r.quad = gen(glGenVertexArrays)
	r.bigTex = newTexture(px*superSize, px*superSize, rgba16f, rgbaFmt, floatT, nearest, nil)
	r.frame = newTexture(px, px, rgba8, rgbaFmt, ubyteT, nearest, nil)
	w := [4]byte{255, 255, 255, 255}
	r.white = newTexture(1, 1, rgba8, rgbaFmt, ubyteT, nearest, unsafe.Pointer(&w))
	if r.bigFBO, err = newFBO(r.bigTex, true); err != nil {
		return
	}
	r.frameFBO, err = newFBO(r.frame, false)
	return
}

func buffer(target uintptr, size int, data unsafe.Pointer) {
	glBindBuffer.call(target, uintptr(gen(glGenBuffers)))
	glBufferData.call(target, uintptr(size), uintptr(data), 0x88E4)
}

// モデルを GPU へ送る。all なら MToon 表示に要るテクスチャも読む
func (r *renderer) setModel(m *model, all bool) error {
	r.objs.release()
	for _, t := range r.tex {
		t.objs.release()
	}
	r.m, r.items, r.geoms, r.tex = m, nil, nil, map[int]texGPU{}
	defer recordTo(&r.objs)()
	for gi := range m.geoms {
		g := &m.geoms[gi]
		n := len(g.pos) / 3
		v := make([]float32, 0, n*10)
		for i := 0; i < n; i++ {
			v = append(append(append(v, g.uv[i*2:i*2+2]...), g.joints[i*4:i*4+4]...), g.weights[i*4:i*4+4]...)
		}
		q := geomGPU{vbo: gen(glGenBuffers), joints: newTexture(3, len(m.jointMatrices(g)), rgba32f, rgbaFmt, floatT, nearest, nil)}
		glBindBuffer.call(arrayBuf, uintptr(q.vbo))
		glBufferData.call(arrayBuf, uintptr(n*24), 0, 0x88E8)
		static := gen(glGenBuffers)
		glBindBuffer.call(arrayBuf, uintptr(static))
		glBufferData.call(arrayBuf, uintptr(len(v)*4), uintptr(unsafe.Pointer(&v[0])), 0x88E4)
		for _, p := range m.prims {
			if p.geom != gi || len(p.indices) == 0 {
				continue
			}
			vao := gen(glGenVertexArrays)
			glBindVertexArray.call(uintptr(vao))
			attr := func(i, size, stride, off int) {
				glEnableVertexAttrib.call(uintptr(i))
				glVertexAttribPointer.call(uintptr(i), uintptr(size), floatT, 0, uintptr(stride), uintptr(off))
			}
			glBindBuffer.call(arrayBuf, uintptr(q.vbo))
			attr(0, 3, 24, 0)
			attr(1, 3, 24, 12)
			glBindBuffer.call(arrayBuf, uintptr(static))
			attr(2, 2, 40, 0)
			attr(3, 4, 40, 8)
			attr(4, 4, 40, 24)
			buffer(indexBuf, len(p.indices)*4, unsafe.Pointer(&p.indices[0]))
			r.items = append(r.items, drawItem{uintptr(vao), uintptr(len(p.indices)), gi, p.material, p.id})
		}
		r.geoms = append(r.geoms, q)
	}
	r.upload()
	return r.syncTextures(all)
}

// 新しくなった画像だけを送り直す
func (r *renderer) syncTextures(all bool) error {
	m := r.m
	need := map[int]bool{}
	for _, x := range m.materials {
		need[x.image] = true
		if all {
			need[x.shadeImg], need[x.emitImg] = true, true
		}
	}
	delete(need, -1)
	source := func(i int) any {
		if p := m.images[i]; p != nil {
			return p
		}
		return &m.view(m.j.Images[i].BufferView)[0]
	}
	for i := range need {
		if t, ok := r.tex[i]; ok && t.src == source(i) {
			delete(need, i)
		} else {
			m.prefetch(i, func(string) {})
		}
	}
	for i := range need {
		p, err := m.pixelsOf(i)
		if err != nil {
			return err
		}
		if t, ok := r.tex[i]; ok {
			t.objs.release()
		}
		t := texGPU{src: source(i), objs: new(group)}
		back := recordTo(t.objs)
		t.texture = newTexture(p.w, p.h, srgb8a8, rgbaFmt, ubyteT, mipLinear, unsafe.Pointer(&p.rgba[0]))
		glGenerateMipmap.call(tex2D)
		glTexParameteri.call(tex2D, 0x84FE, 8) // 異方性フィルタ
		back()
		r.tex[i] = t
	}
	return nil
}

// 姿勢と表情を GPU へ送る。変えたあとに 1 回呼ぶ
func (r *renderer) upload() {
	for gi := range r.m.geoms {
		g, q := &r.m.geoms[gi], &r.geoms[gi]
		if w := r.m.morphWeights(g.mesh); q.weights == nil || q.version != r.m.version || !slices.Equal(w, q.weights) {
			q.version = r.m.version
			q.weights = append(make([]float64, 0, len(w)+1), w...)
			pos, nrm := r.m.morphed(g)
			v := make([]float32, 0, len(pos)*2)
			for i := 0; i < len(pos); i += 3 {
				v = append(append(v, pos[i:i+3]...), nrm[i:i+3]...)
			}
			glBindBuffer.call(arrayBuf, uintptr(q.vbo))
			glBufferData.call(arrayBuf, uintptr(len(v)*4), uintptr(unsafe.Pointer(&v[0])), 0x88E8)
		}
		jm := r.m.jointMatrices(g)
		f := make([]float32, 0, len(jm)*12)
		for _, a := range jm {
			for i := 0; i < 3; i++ {
				f = append(f, float32(a[i][0]), float32(a[i][1]), float32(a[i][2]), float32(a[i][3]))
			}
		}
		q.joints.write(rgbaFmt, floatT, unsafe.Pointer(&f[0]))
	}
}

func target(id uint32, x, y, w, h int) {
	glBindFramebuffer.call(fbo, uintptr(id))
	glViewport.call(uintptr(x), uintptr(y), uintptr(w), uintptr(h))
}

// 今の描き込み先にモデルを描く
func (r *renderer) scene(style int, outline, grid bool) {
	glDepthMask.call(1)
	glClearColor.call(0, 0, 0, 0)
	glClear.call(0x4100)
	glEnable.call(0x0B71)
	glEnable.call(0x0BE2)
	glDepthFunc.call(0x0203)
	glBlendFunc.call(1, 0x0303)
	m := r.m
	vp := r.vp.mul(m.toZ).f32()
	if grid {
		z := r.vp.f32()
		r.line.use()
		glUniformMatrix4.call(r.line.loc("u_vp"), 1, 0, uintptr(unsafe.Pointer(&z[0])))
		glBindVertexArray.call(uintptr(r.grid))
		glDrawArrays.call(1, 0, 84)
	}
	p := r.mesh
	p.use()
	glUniformMatrix4.call(p.loc("u_vp"), 1, 0, uintptr(unsafe.Pointer(&vp[0])))
	l := m.toZ.dirT(r.light).unit()
	p.float("u_light", l[0], l[1], l[2])
	p.float("u_threshold", cfg.ShadeLimit)
	p.int("u_joints", 0)
	p.int("u_base", 1)
	p.int("u_shadetex", 2)
	p.int("u_emitex", 3)
	bind := func(img, unit int) {
		if t, ok := r.tex[img]; ok {
			t.use(unit)
		} else {
			r.white.use(unit)
		}
	}
	type entry struct {
		drawItem
		x            material
		blend, unlit bool
	}
	var items []entry
	for _, it := range r.items {
		if m.hidden[it.id] {
			continue
		}
		e := entry{drawItem: it, x: material{color: [4]float64{1, 1, 1, 1}, shade: [3]float64{1, 1, 1}, uv: [4]float64{0, 0, 1, 1}, cutoff: .5, lo: -.5, hi: .5, image: -1, shadeImg: -1, emitImg: -1, double: true}}
		if it.mat >= 0 && it.mat < len(m.materials) {
			e.x = m.materials[it.mat]
			e.unlit, e.blend = contains(e.x.name, "Eye", "Mouth", "Face"), contains(e.x.name, "Iris", "Highlight")
		}
		if style != styleSprite {
			e.blend = e.x.blend
		}
		items = append(items, e)
	}
	sort.SliceStable(items, func(i, j int) bool { // 不透明 -> 半透明、同じ中では renderQueue 順
		if items[i].blend != items[j].blend {
			return items[j].blend
		}
		return items[i].x.queue < items[j].x.queue
	})
	for _, e := range items {
		r.geoms[e.geom].joints.use(0)
		bind(e.x.image, 1)
		alpha := 0
		if e.blend {
			alpha = 2
		} else if style == styleSprite || e.x.mask {
			alpha = 1
		}
		p.int("u_style", style)
		p.int("u_alpha", alpha)
		p.int("u_unlit", b2i(e.unlit))
		p.float("u_outline", 0)
		p.float("u_color", e.x.color[:]...)
		p.float("u_uv", e.x.uv[:]...)
		p.float("u_cutoff", e.x.cutoff)
		if style == styleSprite {
			p.float("u_shade", cfg.Shade[:]...)
		} else {
			bind(e.x.shadeImg, 2)
			bind(e.x.emitImg, 3)
			p.float("u_shade", e.x.shade[:]...)
			p.float("u_emissive", e.x.emissive[:]...)
			p.float("u_range", e.x.lo, e.x.hi)
		}
		glDepthMask.call(uintptr(b2i(!e.blend)))
		if style == styleSprite || e.x.double {
			glDisable.call(0x0B44)
		} else {
			glEnable.call(0x0B44)
			glCullFace.call(0x0405)
		}
		glBindVertexArray.call(e.vao)
		glDrawElements.call(4, e.count, 0x1405, 0)
		if style == styleMToon && outline && e.x.lineWidth > 0 && !e.blend {
			glEnable.call(0x0B44)
			glCullFace.call(0x0404)
			p.int("u_style", styleLine)
			p.float("u_outline", e.x.lineWidth)
			p.float("u_line", e.x.line[:]...)
			glDrawElements.call(4, e.count, 0x1405, 0)
		}
	}
	glDepthMask.call(1)
	glDisable.call(0x0B71)
	glDisable.call(0x0BE2)
	glDisable.call(0x0B44)
}

// src を n 分の 1 に縮め、sRGB にして今の描き込み先へ
func (r *renderer) resolve(src texture, n int) {
	r.post.use()
	src.use(0)
	r.post.int("u_src", 0)
	r.post.int("u_n", n)
	r.fill()
}

// ドット絵用に 1 枚描いて r.frame に置く
func (r *renderer) draw() {
	target(r.bigFBO, 0, 0, px*superSize, px*superSize)
	r.scene(styleSprite, false, false)
	target(r.frameFBO, 0, 0, px, px)
	r.resolve(r.bigTex, superSize)
}

// 画面表示用に描く。背景は透明
func (r *renderer) drawView(w, h, style int, outline, grid bool) (texture, error) {
	const n = 2
	s := &r.surf
	if s.w != w || s.h != h {
		s.objs.release()
		defer recordTo(&s.objs)()
		s.w, s.h = w, h
		s.big = newTexture(w*n, h*n, rgba16f, rgbaFmt, floatT, nearest, nil)
		s.out = newTexture(w, h, rgba8, rgbaFmt, ubyteT, nearest, nil)
		var err error
		if s.bigFBO, err = newFBO(s.big, true); err == nil {
			s.outFBO, err = newFBO(s.out, false)
		}
		if err != nil {
			s.w = 0
			return texture{}, err
		}
	}
	target(s.bigFBO, 0, 0, w*n, h*n)
	r.scene(style, outline, grid)
	target(s.outFBO, 0, 0, w, h)
	r.resolve(s.big, n)
	return s.out, nil
}

func (r *renderer) fill() {
	glBindVertexArray.call(uintptr(r.quad))
	glDrawArrays.call(4, 0, 3)
}

// 直前に描いた画像を上の行から順に返す
func (r *renderer) readFrame() []byte { return r.frame.pixels() }

func (t texture) pixels() []byte {
	b, out, row := make([]byte, t.w*t.h*4), make([]byte, t.w*t.h*4), t.w*4
	t.read(ubyteT, unsafe.Pointer(&b[0]))
	for y := 0; y < t.h; y++ {
		copy(out[y*row:(y+1)*row], b[(t.h-1-y)*row:])
	}
	return out
}

// 全コマを GPU 上に敷き詰めておき、最後に 1 回で読み出す
type atlas struct {
	cw, ch     int // 1 コマの大きさ
	cols, rows int
	tex        texture
	fbo        uint32
	mapX, mY   texture
	marks      [][][2][2]float64 // 列・向きごとの瞳の位置
}

func newAtlas(cw, ch, cols, rows int) (*atlas, error) {
	a := &atlas{cw: cw, ch: ch, cols: cols, rows: rows, tex: newTexture(cw*cols, ch*rows, rgba32f, rgbaFmt, floatT, nearest, nil)}
	for i := 0; i < cols; i++ {
		a.marks = append(a.marks, make([][2][2]float64, rows))
	}
	a.mapX = newTexture(cw*scaleK, 1, r32f, redFmt, floatT, nearest, nil)
	a.mY = newTexture(ch*scaleK, 1, r32f, redFmt, floatT, nearest, nil)
	var err error
	a.fbo, err = newFBO(a.tex, false)
	glClearColor.call(0, 0, 0, 0)
	glClear.call(0x4000)
	return a, err
}

func (r *renderer) put(a *atlas, col, row int, xs, ys []float32) {
	if xs != nil {
		a.mapX.write(redFmt, floatT, unsafe.Pointer(&xs[0]))
	}
	a.mY.write(redFmt, floatT, unsafe.Pointer(&ys[0]))
	target(a.fbo, col*a.cw, row*a.ch, a.cw, a.ch)
	r.cell.use()
	r.frame.use(0)
	a.mapX.use(1)
	a.mY.use(2)
	r.cell.int("u_src", 0)
	r.cell.int("u_x", 1)
	r.cell.int("u_y", 2)
	r.cell.int("u_k", scaleK)
	r.cell.int("u_at", col*a.cw, row*a.ch)
	r.fill()
}

func (a *atlas) read() []float32 {
	b := make([]float32, a.cw*a.ch*a.cols*a.rows*4)
	a.tex.read(floatT, unsafe.Pointer(&b[0]))
	return b
}
