"""moderngl によるオフスクリーン描画。GUI もスクリプトもこれ 1 つを使う"""
from concurrent.futures import ThreadPoolExecutor

import moderngl
import numpy as np

from .xform import linear

VERT = """
#version 330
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
}"""
# u_style: 0=MToon 1=ドット絵用トゥーン 2=テクスチャのみ 3=輪郭線
FRAG = """
#version 330
uniform sampler2D u_base, u_shadetex, u_emitex;
uniform int u_style, u_alpha; uniform bool u_unlit;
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
  else if(u_style==1){ if(!u_unlit && d<=u_threshold) c*=u_shade; }
  else if(u_style==0){
    float k=clamp((d-u_range.x)/max(u_range.y-u_range.x,1e-4),0.,1.);
    c=mix(u_shade*texture(u_shadetex,v_uv).rgb,c,k)+u_emissive*texture(u_emitex,v_uv).rgb;
  }
  o=vec4(c*t.a,t.a);
}"""
QUAD = "#version 330\nvoid main(){ gl_Position=vec4(gl_VertexID==1?3:-1,gl_VertexID==2?3:-1,0,1); }"
# リニア乗算済み -> 縮小 -> sRGB 8bit
POST = """
#version 330
uniform sampler2D u_src; uniform int u_n; uniform vec4 u_bg; out vec4 o;
void main(){
  vec4 s=vec4(0); ivec2 p=ivec2(gl_FragCoord.xy)*u_n;
  for(int y=0;y<u_n;y++) for(int x=0;x<u_n;x++) s+=texelFetch(u_src,p+ivec2(x,y),0);
  s/=float(u_n*u_n);
  vec3 c=clamp(s.rgb/max(s.a,1e-5),0.,1.);
  c=mix(c*12.92,1.055*pow(max(c,vec3(1e-6)),vec3(1./2.4))-.055,step(.0031308,c));
  o=vec4(mix(c,mix(u_bg.rgb,c,s.a),u_bg.a),mix(s.a,1.,u_bg.a));
}"""
LINE_V = """
#version 330
uniform mat4 u_vp; in vec3 in_pos; in vec3 in_col; out vec3 c;
void main(){ gl_Position=u_vp*vec4(in_pos,1); c=in_col; }"""
LINE_F = "#version 330\nin vec3 c; out vec4 o; void main(){ o=vec4(c,1); }"

STYLES = {"mtoon": 0, "sprite": 1, "texture": 2}


def sprite_rule(name):
    """ドット絵用トゥーンでの扱い: (陰を付けない, 半透明のまま重ねる)"""
    return any(k in name for k in ("Eye", "Mouth", "Face")), any(k in name for k in ("Iris", "Highlight"))


def _set(prog, **kw):
    for k, v in kw.items():
        if k in prog:  # 最適化で消えた uniform は無視
            prog[k].value = v


class Renderer:
    def __init__(self):
        self.ctx = moderngl.create_context(standalone=True, require=330)
        c = self.ctx
        self.prog = c.program(VERT, FRAG)
        self.post = c.program(QUAD, POST)
        self.quad = c.vertex_array(self.post, [])
        self.line = c.program(LINE_V, LINE_F)
        self.white = c.texture((1, 1), 4, b"\xff" * 4)
        self.model = None
        self.targets = {}
        self.sprite_rule = sprite_rule
        self.sprite_shade = (.50, .40, .58)   # リニア
        self.sprite_threshold = -.05
        self._grid()

    def _grid(self):
        v = []
        for i in range(-10, 11):
            col = (.23,) * 3 if i else (.42,) * 3
            x = i / 5
            v += [(x, 0, -2, *col), (x, 0, 2, *col), (-2, 0, x, *col), (2, 0, x, *col)]
        self.grid = self.ctx.vertex_array(
            self.line, [(self.ctx.buffer(np.array(v, "f4").tobytes()), "3f 3f", "in_pos", "in_col")])

    # --- モデルの転送 -----------------------------------------------------
    def set_model(self, model):
        self._release_model()
        self.model, c = model, self.ctx
        self.tex, self.tex_src, self._decoded = {}, {}, {}
        self.gpu, self.vaos, self._own = {}, [], []
        for g in model.geoms:
            n = len(g.pos)
            dyn = c.buffer(reserve=n * 24, dynamic=True)
            st = c.buffer(np.c_[g.uv, g.joints, g.weights].astype("f4").tobytes())
            jt = c.texture((3, len(model.joint_matrices(g))), 4, dtype="f4")
            jt.filter = moderngl.NEAREST, moderngl.NEAREST
            self.gpu[id(g)] = [dyn, jt, None]
            self._own += [dyn, st, jt]
            for p in model.prims:
                if p.geom is g:
                    ib = c.buffer(p.indices.tobytes())
                    va = c.vertex_array(self.prog, [(dyn, "3f 3f", "in_pos", "in_nrm"),
                                                    (st, "2f 4f 4f", "in_tex", "in_joint", "in_weight")], ib)
                    self._own += [ib, va]
                    self.vaos.append((p, va))

    def _release_model(self):
        if self.model:
            for o in self._own + list(self.tex.values()):
                o.release()
        self.model = None

    def _texture(self, index):
        m = self.model
        if index is None:
            return self.white
        im = m.image_of(index)
        if im is None:
            return self.white
        src = m.image_bytes(im)
        if self.tex_src.get(im) is not src:
            if im in self.tex:
                self.tex[im].release()
            a = self._decoded.pop(im, None) or m.image(im)
            t = self.ctx.texture(a.size, 4, a.tobytes(), internal_format=0x8C43)  # SRGB8_ALPHA8
            t.build_mipmaps()
            t.filter = moderngl.LINEAR_MIPMAP_LINEAR, moderngl.LINEAR
            t.anisotropy = 8
            self.tex[im], self.tex_src[im] = t, src
        return self.tex[im]

    def _preload(self, indices):
        """未読み込みのテクスチャをまとめて並列に展開する"""
        m = self.model
        need = {im for t in indices if t is not None for im in [m.image_of(t)]
                if im is not None and self.tex_src.get(im) is not m.image_bytes(im)}
        if len(need) > 1:
            with ThreadPoolExecutor(4) as ex:
                self._decoded = dict(zip(need, ex.map(m.image, need)))

    def _update(self):
        m = self.model
        for g in m.geoms:
            dyn, jt, last = self.gpu[id(g)]
            w = m.morph_weights(g.mesh)
            key = w.tobytes()
            if key != last:
                p, n = g.morphed(w)
                dyn.write(np.c_[p, n].astype("f4").tobytes())
                self.gpu[id(g)][2] = key
            jt.write(m.joint_matrices(g)[:, :3].astype("f4").tobytes())

    def _target(self, w, h, ssaa, samples):
        key = w, h, ssaa, samples
        if key not in self.targets:
            if len(self.targets) >= 3:  # ウィンドウサイズ変更で溜まらないように
                for o in self.targets.pop(next(iter(self.targets))):
                    o.release()
            c, s = self.ctx, (w * ssaa, h * ssaa)
            cr, dr = c.renderbuffer(s, 4, samples=samples, dtype="f2"), c.depth_renderbuffer(s, samples=samples)
            tex, out = c.texture(s, 4, dtype="f2"), c.renderbuffer((w, h), 4)
            self.targets[key] = (c.framebuffer([cr], dr), c.framebuffer([tex]), c.framebuffer([out]), tex, cr, dr, out)
        return self.targets[key][:4]

    # --- 描画 -------------------------------------------------------------
    def draw(self, vp, w, h, light, style="mtoon", outline=True, background=None, grid=False, ssaa=1, samples=4):
        """vp: glTF 座標からクリップ空間への 4x4。(h,w,4) uint8 sRGB (非乗算アルファ) を返す"""
        c = self.ctx
        limit = c.info["GL_MAX_RENDERBUFFER_SIZE"]
        while ssaa > 1 and max(w, h) * ssaa > limit:
            ssaa -= 1
        ms, resolved, final, tex = self._target(w, h, ssaa, min(samples, c.max_samples))
        ms.use()
        ms.clear(0, 0, 0, 0, depth=1)
        vpb = np.asarray(vp, "f4").T.tobytes()
        c.enable(moderngl.DEPTH_TEST | moderngl.BLEND)
        c.depth_func = "<="
        c.blend_func = moderngl.ONE, moderngl.ONE_MINUS_SRC_ALPHA
        if grid:
            self.line["u_vp"].write(vpb)
            c.disable(moderngl.CULL_FACE)
            self.grid.render(moderngl.LINES)
        if self.model:
            self._update()
            self._draw_model(ms, vpb, light, STYLES[style], outline)
        ms.depth_mask = True
        c.copy_framebuffer(resolved, ms)
        final.use()
        c.disable(moderngl.DEPTH_TEST | moderngl.BLEND | moderngl.CULL_FACE)
        tex.use(0)
        _set(self.post, u_src=0, u_n=ssaa, u_bg=(*background, 1) if background else (0, 0, 0, 0))
        self.quad.render(moderngl.TRIANGLES, vertices=3)
        a = np.frombuffer(final.read(components=4, alignment=1), np.uint8).reshape(h, w, 4)
        return a[::-1].copy()

    def _draw_model(self, fbo, vpb, light, style, outline):
        m, c, pr = self.model, self.ctx, self.prog
        pr["u_vp"].write(vpb)
        light = np.asarray(light, float)
        _set(pr, u_joints=0, u_base=1, u_shadetex=2, u_emitex=3, u_threshold=self.sprite_threshold,
             u_light=tuple(light / np.linalg.norm(light)))
        items = []
        for k, (p, va) in enumerate(self.vaos):
            if (p.mesh, p.index) in m.hidden:
                continue
            mt = m.materials[p.material] if p.material < len(m.materials) else None
            unlit, blend = self.sprite_rule(mt.name) if mt else (False, False)
            if style != 1:
                blend = bool(mt) and mt.alpha_mode == "BLEND"
            items.append((blend, mt.queue if mt else 0, k, p, va, mt, unlit))
        self._preload([t for x in items if x[5] for t in ([x[5].texture] if style else
                       [x[5].texture, x[5].shade_texture, x[5].emissive_texture])])
        items.sort(key=lambda x: x[:3])  # 不透明 -> 半透明、同じ中では renderQueue 順
        for blend, _, _, p, va, mt, unlit in items:
            self.gpu[id(p.geom)][1].use(0)
            self._texture(mt.texture if mt else None).use(1)
            col = mt.color if mt else (1, 1, 1, 1)
            alpha = 2 if blend else 1 if style == 1 or (mt and mt.alpha_mode == "MASK") else 0
            _set(pr, u_style=style, u_alpha=alpha, u_unlit=unlit, u_outline=0., u_uv=mt.uv if mt else (0, 0, 1, 1),
                 u_color=(*linear(col[:3]).tolist(), col[3]), u_cutoff=mt.cutoff if mt else .5)
            if style == 1:
                _set(pr, u_shade=self.sprite_shade)
            elif style == 0 and mt:
                self._texture(mt.shade_texture).use(2)
                self._texture(mt.emissive_texture).use(3)
                _set(pr, u_shade=tuple(linear(mt.shade_color).tolist()), u_emissive=mt.emissive, u_range=mt.shade_range)
            fbo.depth_mask = not blend
            if style == 1 or mt is None or mt.double_sided:
                c.disable(moderngl.CULL_FACE)
            else:
                c.enable(moderngl.CULL_FACE)
                c.cull_face = "back"
            va.render()
            if style == 0 and outline and mt and mt.outline_width > 0 and not blend:
                c.enable(moderngl.CULL_FACE)
                c.cull_face = "front"
                _set(pr, u_style=3, u_outline=mt.outline_width, u_line=tuple(linear(mt.outline_color).tolist()))
                va.render()
