"""VRM モデル (0.x / 1.0)。

JSON を唯一の正とし、編集は JSON と bufferView に直接書き込む。
ポーズ・表情の値・体型スケールは「状態」として別に持ち、保存時に体型だけを焼き込む。
座標は glTF のまま (右手系 Y-up)。0.x は -Z、1.0 は +Z が正面。
"""
import copy
import io
import json

from concurrent.futures import ThreadPoolExecutor

import cv2
import numpy as np
from PIL import Image

from .gltf import Glb, VrmError
from .material import Material
from .xform import matq, qinv, qmul, qnorm, trs

BONES = ("hips spine chest upperChest neck head leftEye rightEye jaw "
         "leftShoulder leftUpperArm leftLowerArm leftHand rightShoulder rightUpperArm rightLowerArm rightHand "
         "leftUpperLeg leftLowerLeg leftFoot leftToes rightUpperLeg rightLowerLeg rightFoot rightToes").split()
FINGERS = [s + f + p for s in ("left", "right") for f in ("Thumb", "Index", "Middle", "Ring", "Little")
           for p in ("Metacarpal", "Proximal", "Intermediate", "Distal")]
# 体型スライダー: 表示名 -> 拡大するボーン
BODY_PARTS = {"全身": ["hips"], "頭": ["head"], "腕": ["leftUpperArm", "rightUpperArm"],
              "手": ["leftHand", "rightHand"], "脚": ["leftUpperLeg", "rightUpperLeg"], "足": ["leftFoot", "rightFoot"]}


_pool = ThreadPoolExecutor(4, "decode")


def decode_rgba(data):
    """画像ファイルのバイト列 -> RGBA uint8 配列"""
    # 普通の PNG は cv2 で開く (GIL を離すので並列に展開できる)。パレットや 16bit などは PIL に任せる
    if data[:4] == b"\x89PNG" and data[24] == 8 and data[25] in (2, 6) and b"tRNS" not in data[:4096]:
        a = cv2.imdecode(np.frombuffer(data, np.uint8), cv2.IMREAD_UNCHANGED)
        if a is not None and a.dtype == np.uint8 and a.ndim == 3:
            return cv2.cvtColor(a, cv2.COLOR_BGRA2RGBA if a.shape[2] == 4 else cv2.COLOR_BGR2RGBA)
    return np.array(Image.open(io.BytesIO(data)).convert("RGBA"))


class Geometry:
    """頂点バッファ。同じ POSITION を使うプリミティブ同士で共有する"""

    def __init__(self, glb, mesh, node, skin, prim):
        a = prim["attributes"]
        self.mesh, self.node, self.skin, self.src = mesh, node, skin, prim
        self.pos = glb.read(a["POSITION"]).astype(np.float32)
        n = len(self.pos)
        self.nrm = glb.read(a["NORMAL"]).astype(np.float32) if "NORMAL" in a else np.tile(np.float32([0, 1, 0]), (n, 1))
        self.uv = glb.read(a["TEXCOORD_0"]).astype(np.float32) if "TEXCOORD_0" in a else np.zeros((n, 2), np.float32)
        if skin is not None and "JOINTS_0" in a:
            self.joints = glb.read(a["JOINTS_0"]).astype(np.int32)
            w = glb.read(a["WEIGHTS_0"]).astype(np.float32)
            self.weights = w / np.maximum(w.sum(1, keepdims=True), 1e-8)
        else:
            self.skin = None
            self.joints = np.zeros((n, 4), np.int32)
            self.weights = np.tile(np.float32([1, 0, 0, 0]), (n, 1))
        t = prim.get("targets", [])
        self.dpos = [glb.read(x["POSITION"]).astype(np.float32) if "POSITION" in x else None for x in t]
        self.dnrm = [glb.read(x["NORMAL"]).astype(np.float32) if "NORMAL" in x else None for x in t]

    def morphed(self, weights):
        p, n = self.pos, self.nrm
        for i in np.flatnonzero(np.abs(weights[:len(self.dpos)]) > 1e-5):
            if self.dpos[i] is not None:
                p = p + weights[i] * self.dpos[i]
            if self.dnrm[i] is not None:
                n = n + weights[i] * self.dnrm[i]
        return p, n


class Prim:
    def __init__(self, geom, mesh, index, material, indices):
        self.geom, self.mesh, self.index, self.material, self.indices = geom, mesh, index, material, indices


class Model:
    def __init__(self, path):
        self.path = str(path)
        self.glb = Glb.load(path)
        ext = self.json.get("extensions", {})
        self.v1 = "VRMC_vrm" in ext
        if not self.v1 and "VRM" not in ext:
            raise VrmError("VRM 拡張が見つかりません (通常の GLB には対応していません)")
        self._read_nodes()
        self._read_meshes()
        self.pose_changed()
        self.weights = {}      # 表情名 -> 0..1
        self.raw_morphs = {}   # (mesh, index) -> 値。表情に加算する
        self.body = {}         # BODY_PARTS の名前 -> 倍率
        self.hidden = set()    # 非表示にした (mesh, prim)
        self._decoding = {}    # 画像番号 -> (元のバイト列, 展開中の Future)
        self._floor = float(self.vertices()[:, 1].min())

    @property
    def json(self):
        return self.glb.json

    @property
    def vrm(self):
        return self.json["extensions"]["VRMC_vrm" if self.v1 else "VRM"]

    # --- 骨 ---------------------------------------------------------------
    def _read_nodes(self):
        nodes = self.json["nodes"]
        n = len(nodes)
        self.names = [x.get("name", f"node{i}") for i, x in enumerate(nodes)]
        self.children = [x.get("children", []) for x in nodes]
        self.parent = [-1] * n
        for i, c in enumerate(self.children):
            for k in c:
                self.parent[k] = i
        self.order, stack = [], [i for i in range(n) if self.parent[i] < 0]
        while stack:
            i = stack.pop()
            self.order.append(i)
            stack += self.children[i]
        depth = [0] * n
        for i in self.order:
            if self.parent[i] >= 0:
                depth[i] = depth[self.parent[i]] + 1
        self.levels = []
        for d in range(1, max(depth) + 1):
            idx = np.array([i for i in range(n) if depth[i] == d])
            self.levels.append((idx, np.array(self.parent)[idx]))
        self.rest_t, self.rest_q, self.rest_s = np.zeros((n, 3)), np.zeros((n, 4)), np.ones((n, 3))
        for i, x in enumerate(nodes):
            if "matrix" in x:
                m = np.array(x["matrix"], float).reshape(4, 4).T
                self.rest_t[i], self.rest_q[i] = m[:3, 3], matq(m)
                self.rest_s[i] = np.linalg.norm(m[:3, :3], axis=0)
            else:
                self.rest_t[i] = x.get("translation", (0, 0, 0))
                self.rest_q[i] = qnorm(x.get("rotation", (0, 0, 0, 1)))
                self.rest_s[i] = x.get("scale", (1, 1, 1))
        self.t, self.q, self.s = self.rest_t.copy(), self.rest_q.copy(), self.rest_s.copy()
        hb = self.vrm["humanoid"]["humanBones"]
        if self.v1:
            self.human = {k: v["node"] for k, v in hb.items()}
        else:
            self.human = {b["bone"]: b["node"] for b in hb if b.get("node", -1) >= 0}

    def bone(self, name):
        """ヒューマノイド名 (leftUpperArm) かノード名 (J_Bip_L_UpperArm) から番号を得る"""
        if isinstance(name, (int, np.integer)):
            return int(name)
        if name in self.human:
            return self.human[name]
        if name in self.names:
            return self.names.index(name)
        raise KeyError(f"ボーンがありません: {name}")

    def has(self, name):
        return name in self.human or name in self.names

    def pose_changed(self):
        self._world = None

    def local(self, i):
        return trs(self.t[i], self.q[i], self.s[i])

    def world(self):
        """全ノードのワールド行列 (N,4,4)"""
        if self._world is None:
            x, y, z, w = self.q.T
            m = np.zeros((len(self.names), 4, 4))
            m[:, 0, 0], m[:, 0, 1], m[:, 0, 2] = 1 - 2 * (y * y + z * z), 2 * (x * y - z * w), 2 * (x * z + y * w)
            m[:, 1, 0], m[:, 1, 1], m[:, 1, 2] = 2 * (x * y + z * w), 1 - 2 * (x * x + z * z), 2 * (y * z - x * w)
            m[:, 2, 0], m[:, 2, 1], m[:, 2, 2] = 2 * (x * z - y * w), 2 * (y * z + x * w), 1 - 2 * (x * x + y * y)
            m[:, :3, :3] *= self.s[:, None]
            m[:, :3, 3], m[:, 3, 3] = self.t, 1
            for idx, par in self.levels:  # 同じ深さのボーンはまとめて計算できる
                m[idx] = m[par] @ m[idx]
            self._world = m
        return self._world

    def world_of(self, i):
        """1 ノードだけのワールド行列。全体が未計算なら親をたどるだけで済ませる"""
        if self._world is not None:
            return self._world[i]
        m = self.local(i)
        while self.parent[i] >= 0:
            i = self.parent[i]
            m = self.local(i) @ m
        return m

    def world_q(self, i):
        q = self.q[i]
        while self.parent[i] >= 0:
            i = self.parent[i]
            q = qmul(self.q[i], q)
        return q

    def rotate_world(self, i, q):
        """ワールド空間の回転 q を、ボーンの根元を中心に加える"""
        p = self.parent[i]
        pq = self.world_q(p) if p >= 0 else np.array([0, 0, 0, 1.0])
        self.q[i] = qnorm(qmul(qmul(qinv(pq), qmul(q, pq)), self.q[i]))
        self.pose_changed()

    def move_world(self, i, v):
        p = self.parent[i]
        m = self.world_of(p)[:3, :3] if p >= 0 else np.eye(3)
        self.t[i] += np.linalg.solve(m, np.asarray(v, float))
        self.pose_changed()

    def reset_pose(self):
        self.t[:], self.q[:], self.s[:] = self.rest_t, self.rest_q, self.rest_s
        self.pose_changed()

    # 初期姿勢からの相対回転 (GUI とポーズ保存用)
    def rel_q(self, i):
        return qmul(qinv(self.rest_q[i]), self.q[i])

    def set_rel_q(self, i, q):
        self.q[i] = qnorm(qmul(self.rest_q[i], q))
        self.pose_changed()

    def get_pose(self):
        bones = {}
        for k, i in self.human.items():
            q = self.rel_q(i)
            if abs(abs(q[3]) - 1) > 1e-7:
                bones[k] = [round(float(x), 6) for x in q]
        h = self.human["hips"]
        return {"bones": bones, "hips": (self.t[h] - self.rest_t[h]).round(6).tolist(),
                "expressions": {k: v for k, v in self.weights.items() if v}}

    def set_pose(self, pose):
        self.reset_pose()
        for k, q in pose.get("bones", {}).items():
            if k in self.human:
                self.set_rel_q(self.human[k], qnorm(q))
        self.t[self.human["hips"]] += pose.get("hips", (0, 0, 0))
        names = {e["name"] for e in self.expressions()}
        self.weights = {k: float(v) for k, v in pose.get("expressions", {}).items() if k in names}
        self.pose_changed()

    def save_pose(self, path):
        with open(path, "w", encoding="utf-8") as f:
            json.dump(self.get_pose(), f, ensure_ascii=False, indent=1)

    def load_pose(self, path):
        with open(path, encoding="utf-8") as f:
            self.set_pose(json.load(f))

    # --- 体型 -------------------------------------------------------------
    def set_body(self, part, scale):
        """部位を拡大縮小し、足元の高さを保つ。ポーズは維持される"""
        if part not in BODY_PARTS:
            raise KeyError(part)
        pose, weights = self.get_pose(), dict(self.weights)
        self.body[part] = float(scale)
        self._apply_body()
        self.set_pose(pose)
        self.weights = weights

    def _apply_body(self):
        nodes = self.json["nodes"]
        for part, names in BODY_PARTS.items():
            for b in names:
                if b in self.human:
                    i = self.human[b]
                    self.rest_s[i] = np.asarray(nodes[i].get("scale", (1, 1, 1)), float) * self.body.get(part, 1)
        h = self.human["hips"]
        self.rest_t[h] = nodes[h].get("translation", (0, 0, 0))
        self.reset_pose()
        self.move_world(h, (0, self._floor - self.vertices()[:, 1].min(), 0))
        self.rest_t[h] = self.t[h]

    # --- メッシュ ---------------------------------------------------------
    def _read_meshes(self):
        self.geoms, self.prims, seen = [], [], {}
        for ni, node in enumerate(self.json["nodes"]):
            if "mesh" not in node:
                continue
            mi = node["mesh"]
            for pi, p in enumerate(self.json["meshes"][mi]["primitives"]):
                if p.get("mode", 4) != 4:
                    continue
                key = (ni, json.dumps([p["attributes"], p.get("targets")], sort_keys=True))
                if key not in seen:
                    seen[key] = Geometry(self.glb, mi, ni, node.get("skin"), p)
                    self.geoms.append(seen[key])
                g = seen[key]
                idx = self.glb.read(p["indices"])[:, 0] if "indices" in p else np.arange(len(g.pos))
                self.prims.append(Prim(g, mi, pi, p.get("material", 0), idx.astype(np.uint32)))
        self.ibm = []
        for s in self.json.get("skins", []):
            if "inverseBindMatrices" in s:
                self.ibm.append(self.glb.read(s["inverseBindMatrices"]).reshape(-1, 4, 4).transpose(0, 2, 1).astype(float))
            else:
                self.ibm.append(np.tile(np.eye(4), (len(s["joints"]), 1, 1)))
        self.materials = [Material(self, i) for i in range(len(self.json.get("materials", [])))]

    def joint_matrices(self, geom):
        w = self.world()
        if geom.skin is None:
            return w[geom.node][None]
        return w[self.json["skins"][geom.skin]["joints"]] @ self.ibm[geom.skin]

    def morph_weights(self, mesh):
        n = max((len(g.dpos) for g in self.geoms if g.mesh == mesh), default=0)
        w = np.zeros(n)
        for e in self.expressions():
            v = self.weights.get(e["name"], 0)
            if v:
                v = float(v >= .5) if e["binary"] else v
                for m, i, x in e["binds"]:
                    if m == mesh and i < n:
                        w[i] += v * x
        for (m, i), v in self.raw_morphs.items():
            if m == mesh and i < n:
                w[i] += v
        return w

    def skinned(self, geom):
        """現在のポーズの頂点座標 (CPU 計算)"""
        p, _ = geom.morphed(self.morph_weights(geom.mesh)) if hasattr(self, "weights") else (geom.pos, None)
        m = self.joint_matrices(geom)
        ph = np.c_[p, np.ones(len(p))]
        out = np.zeros((len(p), 3))
        for k in range(4):
            out += geom.weights[:, k:k + 1] * np.einsum("nij,nj->ni", m[geom.joints[:, k]][:, :3], ph)
        return out

    def vertices(self):
        return np.concatenate([self.skinned(g) for g in self.geoms])

    def morph_names(self, mesh):
        m = self.json["meshes"][mesh]
        p = m["primitives"][0]
        n = len(p.get("targets", []))
        names = m.get("extras", {}).get("targetNames") or p.get("extras", {}).get("targetNames") or []
        return [names[i] if i < len(names) else f"morph{i}" for i in range(n)]

    # --- 表情 -------------------------------------------------------------
    def expressions(self):
        """[{name, binary, binds:[(mesh, index, weight 0..1)]}]"""
        out = []
        if self.v1:
            ex = self.vrm.get("expressions", {})
            for kind in ("preset", "custom"):
                for name, e in ex.get(kind, {}).items():
                    b = [(self.json["nodes"][x["node"]].get("mesh", -1), x["index"], x["weight"])
                         for x in e.get("morphTargetBinds", [])]
                    out.append({"name": name, "binary": e.get("isBinary", False), "binds": b})
        else:
            for g in self.vrm.get("blendShapeMaster", {}).get("blendShapeGroups", []):
                b = [(x["mesh"], x["index"], x["weight"] / 100) for x in g.get("binds", [])]
                out.append({"name": g["name"], "binary": g.get("isBinary", False), "binds": b})
        return out

    def set_expression(self, name, binds):
        """表情を上書き、無ければ新規登録する。binds=[(mesh, index, weight)]"""
        if self.v1:
            ex = self.vrm.setdefault("expressions", {})
            node = {self.json["nodes"][i]["mesh"]: i for i in range(len(self.names)) if "mesh" in self.json["nodes"][i]}
            b = [{"node": node[m], "index": int(i), "weight": float(w)} for m, i, w in binds]
            kind = "preset" if name in ex.get("preset", {}) else "custom"
            ex.setdefault(kind, {}).setdefault(name, {"isBinary": False})["morphTargetBinds"] = b
        else:
            b = [{"mesh": int(m), "index": int(i), "weight": float(w * 100)} for m, i, w in binds]
            gs = self.vrm.setdefault("blendShapeMaster", {}).setdefault("blendShapeGroups", [])
            for g in gs:
                if g["name"] == name:
                    g["binds"] = b
                    return
            gs.append({"name": name, "presetName": "unknown", "binds": b, "materialValues": [], "isBinary": False})

    def delete_expression(self, name):
        if self.v1:
            for kind in ("preset", "custom"):
                self.vrm.get("expressions", {}).get(kind, {}).pop(name, None)
        else:
            m = self.vrm["blendShapeMaster"]
            m["blendShapeGroups"] = [g for g in m["blendShapeGroups"] if g["name"] != name]
        self.weights.pop(name, None)

    # --- 画像 -------------------------------------------------------------
    def image_of(self, texture):
        t = self.json["textures"][texture]
        return t.get("source", t.get("extensions", {}).get("EXT_texture_webp", {}).get("source"))

    def image_bytes(self, image):
        return self.glb.views[self.json["images"][image]["bufferView"]]

    def image(self, image):
        return Image.open(io.BytesIO(self.image_bytes(image))).convert("RGBA")

    def prefetch(self, textures):
        """テクスチャの展開を裏で始めておく。結果は pixels() で受け取る"""
        for i in {self.image_of(t) for t in textures if t is not None} - {None}:
            src = self.image_bytes(i)
            if i not in self._decoding or self._decoding[i][0] is not src:
                self._decoding[i] = src, _pool.submit(decode_rgba, src)

    def pixels(self, image):
        src = self.image_bytes(image)
        old, job = self._decoding.pop(image, (None, None))
        return job.result() if old is src else decode_rgba(src)

    def set_image(self, image, pil):
        b = io.BytesIO()
        pil.convert("RGBA").save(b, "PNG", compress_level=4)
        im = self.json["images"][image]
        im["mimeType"] = "image/png"
        self.glb.views[im["bufferView"]] = b.getvalue()

    # --- 履歴・保存 -------------------------------------------------------
    def snapshot(self):
        return {"json": json.dumps(self.json), "views": list(self.glb.views), "weights": dict(self.weights),
                "raw": dict(self.raw_morphs), "body": dict(self.body), "hidden": set(self.hidden),
                "arrays": [a.copy() for a in (self.t, self.q, self.s, self.rest_t, self.rest_s)]}

    def restore(self, s):
        self.glb.json, self.glb.views = json.loads(s["json"]), list(s["views"])
        self.weights, self.raw_morphs = dict(s["weights"]), dict(s["raw"])
        self.body, self.hidden = dict(s["body"]), set(s["hidden"])
        for a, b in zip((self.t, self.q, self.s, self.rest_t, self.rest_s), s["arrays"]):
            a[:] = b
        self.pose_changed()

    def save(self, path):
        """編集結果を VRM として保存する。ポーズは含めず、体型は頂点へ焼き込む"""
        from .bake import bake_body, drop_hidden
        out = Glb(copy.deepcopy(self.json), list(self.glb.views))
        if any(abs(v - 1) > 1e-6 for v in self.body.values()):
            bake_body(self, out)
        drop_hidden(self, out)
        out.save(path)
