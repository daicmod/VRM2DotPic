"""保存時の加工: 体型スケールの焼き込みと、非表示パーツの除去"""
import numpy as np


def _dirs(m, v):
    """法線など方向ベクトルを行列群で変換 (一様スケール前提)"""
    return np.einsum("nij,nj->ni", m[:, :3, :3], v)


def _unit(v):
    return v / np.maximum(np.linalg.norm(v, axis=1, keepdims=True), 1e-9)


def bake_body(model, out):
    """ボーンのスケールを 1 に戻し、見た目が同じになるよう頂点・骨の位置へ移す"""
    n = len(model.names)
    old, new = np.zeros((n, 4, 4)), np.zeros((n, 4, 4))
    from .xform import qmat, trs
    rot = np.zeros((n, 3, 3))
    for i in model.order:
        p = model.parent[i]
        loc = trs(model.rest_t[i], model.rest_q[i], model.rest_s[i])
        old[i] = old[p] @ loc if p >= 0 else loc
        rot[i] = rot[p] @ qmat(model.rest_q[i]) if p >= 0 else qmat(model.rest_q[i])
        new[i] = np.eye(4)
        new[i][:3, :3], new[i][:3, 3] = rot[i], old[i][:3, 3]
        node = out.json["nodes"][i]
        d = old[i][:3, 3] - (old[p][:3, 3] if p >= 0 else 0)
        node["translation"] = ((rot[p].T @ d) if p >= 0 else d).tolist()
        node["rotation"] = model.rest_q[i].tolist()
        node.pop("scale", None)
        node.pop("matrix", None)
    scale = np.cbrt(np.linalg.det(old[:, :3, :3]))

    for g in model.geoms:
        if g.skin is None:
            m = np.repeat((np.linalg.inv(new[g.node]) @ old[g.node])[None], len(g.pos), 0)
        else:
            jm = old[model.json["skins"][g.skin]["joints"]] @ model.ibm[g.skin]
            m = np.einsum("nk,nkij->nij", g.weights.astype(float), jm[g.joints])
        a = g.src["attributes"]
        out.write(a["POSITION"], _dirs(m, g.pos) + m[:, :3, 3])
        if "NORMAL" in a:
            out.write(a["NORMAL"], _unit(_dirs(m, g.nrm)))
        size = np.cbrt(np.abs(np.linalg.det(m[:, :3, :3])))[:, None]
        for t, dp, dn in zip(g.src.get("targets", []), g.dpos, g.dnrm):
            if dp is not None:
                out.write(t["POSITION"], _dirs(m, dp))
            if dn is not None:
                out.write(t["NORMAL"], _dirs(m, dn) / np.maximum(size, 1e-9))
    for s in out.json.get("skins", []):
        if "inverseBindMatrices" in s:
            out.write(s["inverseBindMatrices"], np.linalg.inv(new[s["joints"]]).transpose(0, 2, 1))
    _scale_springs(model, out, scale)


def _scale_springs(model, out, scale):
    ext = out.json["extensions"]

    def mul(v, k):
        return {a: b * k for a, b in v.items()} if isinstance(v, dict) else [b * k for b in v]

    if model.v1:
        sb = ext.get("VRMC_springBone", {})
        for c in sb.get("colliders", []):
            for shape in c["shape"].values():
                k = float(scale[c["node"]])
                for key in ("offset", "tail"):
                    if key in shape:
                        shape[key] = mul(shape[key], k)
                if "radius" in shape:
                    shape["radius"] *= k
        for s in sb.get("springs", []):
            for j in s["joints"]:
                if "hitRadius" in j:
                    j["hitRadius"] *= float(scale[j["node"]])
        look = ext["VRMC_vrm"].get("lookAt", {})
        if "offsetFromHeadBone" in look:
            look["offsetFromHeadBone"] = mul(look["offsetFromHeadBone"], float(scale[model.human["head"]]))
        return
    sa = ext["VRM"].get("secondaryAnimation", {})
    for g in sa.get("colliderGroups", []):
        for c in g["colliders"]:
            c["offset"], c["radius"] = mul(c["offset"], float(scale[g["node"]])), c["radius"] * float(scale[g["node"]])
    for g in sa.get("boneGroups", []):
        if g.get("bones") and "hitRadius" in g:
            g["hitRadius"] *= float(scale[g["bones"][0]])
    fp = ext["VRM"].get("firstPerson", {})
    if "firstPersonBoneOffset" in fp:
        fp["firstPersonBoneOffset"] = mul(fp["firstPersonBoneOffset"], float(scale[model.human["head"]]))


def drop_hidden(model, out):
    """非表示パーツを面なし(潰れた三角形1枚)にする。番号がずれないので表情などの参照は保たれる"""
    for mesh, prim in model.hidden:
        view = out.add_view(np.zeros(3, np.uint32).tobytes(), target=34963)
        out.json["accessors"].append({"bufferView": view, "componentType": 5125, "count": 3, "type": "SCALAR"})
        out.json["meshes"][mesh]["primitives"][prim]["indices"] = len(out.json["accessors"]) - 1
