"""0.x の見本モデルと、それを 1.0 形式に書き換えたモデルの両方で試す"""
import sys
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parent.parent
sys.path[:0] = [str(ROOT), str(ROOT / "scripts")]
SAMPLE = ROOT / "8590256991748008892.vrm"


def to_v1(src, dst):
    from vrmkit.gltf import Glb
    g = Glb.load(src)
    v = g.json["extensions"].pop("VRM")
    human = {b["bone"]: {"node": b["node"]} for b in v["humanoid"]["humanBones"]}
    face = next(i for i, n in enumerate(g.json["nodes"]) if n.get("mesh") == 0)
    preset = {b["name"]: {"morphTargetBinds": [{"node": face, "index": x["index"], "weight": x["weight"] / 100}
                                               for x in b["binds"]]} for b in v["blendShapeMaster"]["blendShapeGroups"]}
    g.json["extensions"]["VRMC_vrm"] = {"specVersion": "1.0", "meta": {"name": "t", "authors": ["a"], "licenseUrl": ""},
                                        "humanoid": {"humanBones": human}, "expressions": {"preset": preset}}
    joints = [{"node": n, "hitRadius": .01, "stiffness": 1, "gravityPower": 1, "dragForce": .4} for n in (10, 11)]
    g.json["extensions"]["VRMC_springBone"] = {"specVersion": "1.0", "springs": [{"joints": joints}]}
    for m in g.json["materials"]:
        m["extensions"]["VRMC_materials_mtoon"] = {"specVersion": "1.0", "shadeColorFactor": [1, 1, 1]}
    g.json["nodes"][g.json["scenes"][0]["nodes"][0]]["rotation"] = [0, 1, 0, 0]  # 1.0 は +Z が正面
    g.save(dst)


@pytest.fixture(scope="session", params=["v0", "v1"])
def path(request, tmp_path_factory):
    if request.param == "v0":
        return str(SAMPLE)
    p = tmp_path_factory.mktemp("v1") / "v1.vrm"
    to_v1(SAMPLE, p)
    return str(p)


@pytest.fixture(scope="session")
def renderer():
    from vrmkit.render import Renderer
    return Renderer()
