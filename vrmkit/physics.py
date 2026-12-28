"""揺れもの (VRM 0.x secondaryAnimation / 1.0 VRMC_springBone) の簡易シミュレーション"""
import math

import numpy as np

from .xform import qfromto, qnorm


def _xyz(v, flip_z=False):
    a = np.array([v["x"], v["y"], v["z"]], float) if isinstance(v, dict) else np.array(v, float)
    if flip_z:  # 0.x のコライダーは Unity 座標で保存されている
        a[2] = -a[2]
    return a


class Springs:
    def __init__(self, model):
        self.m = model
        self.joints = []
        ext = model.json["extensions"]
        if model.v1:
            self._read1(ext.get("VRMC_springBone", {}))
        else:
            self._read0(ext["VRM"].get("secondaryAnimation", {}))
        rank = {n: i for i, n in enumerate(model.order)}
        self.joints.sort(key=lambda j: rank[j["node"]])  # 親から順に解く
        self.reset()

    def _add(self, node, child, stiff, gravity, drag, radius, colliders):
        axis = self.m.rest_t[child] * self.m.rest_s[node] if child is not None else None
        if axis is None or np.linalg.norm(axis) < 1e-6:
            t = self.m.rest_t[node]
            axis = t / max(np.linalg.norm(t), 1e-6) * .07
        self.joints.append(dict(node=node, axis=(axis / np.linalg.norm(axis)).tolist(), local=axis, stiff=stiff,
                                length=float(np.linalg.norm(axis)), rest=self.m.rest_q[node].tolist(),
                                gravity=gravity.tolist(), drag=drag, radius=radius, colliders=colliders))

    def _read0(self, sa):
        groups = [[(g["node"], _xyz(c["offset"], True), None, c["radius"]) for c in g["colliders"]]
                  for g in sa.get("colliderGroups", [])]
        used = set()
        for g in sa.get("boneGroups", []):
            col = [c for i in g.get("colliderGroups", []) for c in groups[i]]
            grav = _xyz(g["gravityDir"]) * g["gravityPower"]
            stack = list(g.get("bones", []))
            while stack:
                n = stack.pop()
                if n < 0 or n in used:
                    continue
                used.add(n)
                ch = self.m.children[n]
                self._add(n, ch[0] if ch else None, g["stiffiness"], grav, g["dragForce"], g["hitRadius"], col)
                stack += ch

    def _read1(self, sb):
        cs = []
        for c in sb.get("colliders", []):
            s = c["shape"].get("sphere") or c["shape"].get("capsule")
            tail = _xyz(s["tail"]) if "tail" in s else None
            cs.append((c["node"], _xyz(s.get("offset", (0, 0, 0))), tail, s.get("radius", 0)) if s else None)
        groups = [[cs[i] for i in g["colliders"] if cs[i]] for g in sb.get("colliderGroups", [])]
        for s in sb.get("springs", []):
            col = [c for i in s.get("colliderGroups", []) for c in groups[i]]
            js = s["joints"]
            for a, b in zip(js, js[1:]):  # 末端のジョイントは先端位置を表すだけ
                grav = _xyz(a.get("gravityDir", (0, -1, 0))) * a.get("gravityPower", 0)
                self._add(a["node"], b["node"], a.get("stiffness", 1), grav, a.get("dragForce", .5),
                          a.get("hitRadius", 0), col)

    def reset(self):
        """揺れを止め、現在の姿勢を静止状態とする"""
        m = self.m
        for j in self.joints:
            m.q[j["node"]] = m.rest_q[j["node"]]
        m.pose_changed()
        w = m.world()
        for j in self.joints:
            j["cur"] = j["prev"] = (w[j["node"]][:3, :3] @ j["local"] + w[j["node"]][:3, 3]).tolist()

    def step(self, dt):
        m = self.m
        if not self.joints or dt <= 0:
            return
        dt = min(dt, 1 / 20)
        # 1 本ごとの計算は小さいので、numpy を通さず素の数値で解くほうが速い
        pos, rot, size = {-1: (0., 0., 0.)}, {-1: (0., 0., 0., 1.)}, {-1: 1.}
        t, q, s, parent = m.t.tolist(), m.q.tolist(), m.s[:, 0].tolist(), m.parent

        def frame(n):
            if n not in rot:
                p = parent[n]
                frame(p)
                place(n, p)
                rot[n] = _mul(rot[p], q[n])

        def place(n, p):
            k = size[p]
            pos[n] = _add(pos[p], _rot(rot[p], [x * k for x in t[n]]))
            size[n] = k * s[n]

        for j in self.joints:
            n = j["node"]
            p = parent[n]
            frame(p)
            place(n, p)
            head, k = pos[n], size[n]
            base = _mul(rot[p], j["rest"])
            rest = _rot(base, j["axis"])
            length = j["length"] * k
            cur, prev, keep, st, g = j["cur"], j["prev"], 1 - j["drag"], j["stiff"], j["gravity"]
            tip = _fit(head, [c + (c - o) * keep + (r * st + a) * dt
                              for c, o, r, a in zip(cur, prev, rest, g)], length)
            for cn, off, tail, r in j["colliders"]:
                frame(cn)
                ck = size[cn]
                c = _add(pos[cn], _rot(rot[cn], [x * ck for x in off]))
                if tail is not None:
                    e = _add(pos[cn], _rot(rot[cn], [x * ck for x in tail]))
                    seg = [a - b for a, b in zip(e, c)]
                    u = sum((a - b) * x for a, b, x in zip(tip, c, seg)) / max(sum(x * x for x in seg), 1e-12)
                    u = min(1, max(0, u))
                    c = [a + x * u for a, x in zip(c, seg)]
                d, reach = math.dist(tip, c), r * ck + j["radius"] * k
                if 1e-9 < d < reach:
                    tip = _fit(head, [b + (a - b) / d * reach for a, b in zip(tip, c)], length)
            j["prev"], j["cur"] = cur, tip
            rot[n] = _mul(qfromto(rest, [(a - b) / length for a, b in zip(tip, head)]).tolist(), base)
            x, y, z, w = rot[p]
            q[n] = _mul((-x, -y, -z, w), rot[n])
            m.q[n] = qnorm(q[n])
        m.pose_changed()


def _add(a, b):
    return a[0] + b[0], a[1] + b[1], a[2] + b[2]


def _mul(a, b):
    ax, ay, az, aw = a
    bx, by, bz, bw = b
    return (aw * bx + ax * bw + ay * bz - az * by, aw * by - ax * bz + ay * bw + az * bx,
            aw * bz + ax * by - ay * bx + az * bw, aw * bw - ax * bx - ay * by - az * bz)


def _rot(q, v):
    x, y, z, w = q
    a, b, c = v
    tx, ty, tz = 2 * (y * c - z * b), 2 * (z * a - x * c), 2 * (x * b - y * a)
    return a + w * tx + y * tz - z * ty, b + w * ty + z * tx - x * tz, c + w * tz + x * ty - y * tx


def _fit(head, x, length):
    """head から x の向きへ length 進んだ点"""
    k = length / max(math.dist(x, head), 1e-9)
    return [h + (a - h) * k for a, h in zip(x, head)]
