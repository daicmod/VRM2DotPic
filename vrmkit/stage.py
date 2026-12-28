"""スクリプトから使う窓口。

座標は Blender と同じ Z-up で、キャラクターは VRM のバージョンによらず +Y を向く
(正面から見て +X が画面左 = キャラクターの右半身)。単位はメートル。
"""
import math

import cv2
import numpy as np

from .model import Model
from .render import Renderer
from .xform import qaxis

_AXES = {"X": (1, 0, 0), "Y": (0, 1, 0), "Z": (0, 0, 1)}


class Stage:
    def __init__(self, model, renderer=None):
        self.model = model if isinstance(model, Model) else Model(model)
        if renderer is None:  # OpenGL の準備は遅いので、その間にテクスチャを展開しておく
            self.model.prefetch([m.texture for m in self.model.materials])
        self.renderer = renderer or Renderer()
        self.renderer.set_model(self.model)
        # glTF (Y-up) -> Z-up。1.0 は正面が逆なので 180 度回す
        c = np.array([[1, 0, 0, 0], [0, 0, -1, 0], [0, 1, 0, 0], [0, 0, 0, 1.0]])
        self.to_z = np.diag([-1, -1, 1, 1.0]) @ c if self.model.v1 else c
        self.style = "sprite"
        self.outline = True
        self.camera(0, 2, .8)

    # --- ポーズ -----------------------------------------------------------
    def has(self, name):
        return self.model.has(name)

    def world(self, name):
        """ボーンのワールド行列 (Z-up)"""
        return self.to_z @ self.model.world_of(self.model.bone(name))

    def pos(self, name):
        return self.world(name)[:3, 3]

    def _dir(self, v):
        return self.to_z[:3, :3].T @ np.asarray(v, float)

    def rotate(self, name, axis, deg):
        """ワールド軸 ('X' 'Y' 'Z' かベクトル) まわりに回す。親のボーンから順に呼ぶこと"""
        v = _AXES[axis] if isinstance(axis, str) else axis
        self.model.rotate_world(self.model.bone(name), qaxis(self._dir(v), math.radians(deg)))

    def move(self, name, v):
        self.model.move_world(self.model.bone(name), self._dir(v))

    def scale(self, name, s):
        i = self.model.bone(name)
        self.model.s[i] = self.model.rest_s[i] * s
        self.model.pose_changed()

    def reset(self):
        self.model.reset_pose()

    def expression(self, name, value):
        if name not in {e["name"] for e in self.model.expressions()}:
            raise KeyError(f"表情がありません: {name}")
        self.model.weights[name] = float(value)

    def vertices(self, material=None):
        """現在のポーズの頂点 (N,3)。material を渡すと名前にその文字を含む部分だけ"""
        m, out = self.model, []
        cache = {id(g): m.skinned(g) for g in m.geoms}
        for p in m.prims:
            if material is None or (p.material < len(m.materials) and material in m.materials[p.material].name):
                out.append(cache[id(p.geom)][np.unique(p.indices)])
        v = np.concatenate(out) if out else np.zeros((0, 3))
        return v @ self.to_z[:3, :3].T

    # --- カメラ -----------------------------------------------------------
    def camera(self, az, height, cz, elev=0, center=(0, 0), fov=0):
        """az=0 が正面。height は画面の縦に入る長さ、cz は注視点の高さ。fov>0 で透視投影"""
        a, e = math.radians(az), math.radians(elev)
        d = np.array([math.sin(a) * math.cos(e), math.cos(a) * math.cos(e), math.sin(e)])
        right = np.array([-math.cos(a), math.sin(a), 0])
        self.cam = dict(right=right, up=np.cross(d, right), back=d, target=np.array([*center, cz], float),
                        height=height, fov=fov)
        s = math.radians(az + 40)
        self.light((math.sin(s), math.cos(s), .9))

    def light(self, v):
        """光の来る方向 (Z-up)"""
        self._light = np.asarray(v, float)

    def view_projection(self, aspect):
        """Z-up 座標 -> クリップ空間"""
        c = self.cam
        h = c["height"] / 2
        dist = h / math.tan(math.radians(c["fov"]) / 2) if c["fov"] else 10
        v = np.eye(4)
        v[:3, :3] = c["right"], c["up"], c["back"]
        v[:3, 3] = -v[:3, :3] @ (c["target"] + c["back"] * dist)
        p = np.zeros((4, 4))
        if c["fov"]:
            n, f = max(dist * .05, .01), dist + 20
            p[0, 0], p[1, 1] = dist / h / aspect, dist / h
            p[2, 2], p[2, 3], p[3, 2] = -(f + n) / (f - n), -2 * f * n / (f - n), -1
        else:
            n, f = -10, 30
            p[0, 0], p[1, 1], p[3, 3] = 1 / h / aspect, 1 / h, 1
            p[2, 2], p[2, 3] = -2 / (f - n), -(f + n) / (f - n)
        return p @ v

    def project(self, points, aspect=1):
        """Z-up 座標 -> 画像上の位置 (左上原点, 0..1)"""
        p = np.atleast_2d(np.asarray(points, float))
        q = np.c_[p, np.ones(len(p))] @ self.view_projection(aspect).T
        q = q[:, :2] / q[:, 3:]
        return np.c_[q[:, 0] * .5 + .5, .5 - q[:, 1] * .5]

    # --- 描画 -------------------------------------------------------------
    def render(self, w, h, **kw):
        """(h, w, 4) の RGBA uint8 を返す。read=False なら GPU 上のテクスチャのまま返す"""
        kw.setdefault("style", self.style)
        kw.setdefault("outline", self.outline)
        return self.renderer.draw(self.view_projection(w / h) @ self.to_z, w, h, self._dir(self._light), **kw)

    def save_png(self, path, w, h, **kw):
        kw.setdefault("ssaa", 2)
        a = self.render(w, h, **kw)
        ok, b = cv2.imencode(".png", cv2.cvtColor(a, cv2.COLOR_RGBA2BGRA), [cv2.IMWRITE_PNG_COMPRESSION, 1])
        with open(path, "wb") as f:  # cv2.imwrite は日本語パスに書けない
            f.write(b.tobytes())
