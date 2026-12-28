import numpy as np
import pytest
from PIL import Image

from vrmkit.gltf import Glb, VrmError
from vrmkit.model import Model
from vrmkit.physics import Springs
from vrmkit.xform import euler_q, matq, q_euler, qmat

POSE = {"bones": {"leftUpperArm": euler_q(10, 20, 60).tolist(), "head": euler_q(5, 30, 0).tolist(),
                  "rightLowerLeg": euler_q(-40, 0, 0).tolist()}, "hips": [0, -.1, 0], "expressions": {"Joy": 1}}


def test_quaternions():
    for e in ((10, 20, 30), (-170, 45, 90), (0, 90, 0), (180, 0, 0)):
        q = euler_q(*e)
        assert np.allclose(qmat(q), qmat(euler_q(*q_euler(q))), atol=1e-6)
        assert np.allclose(qmat(q), qmat(matq(qmat(q) * 2.5)), atol=1e-6)


def test_save_roundtrip(path, tmp_path):
    a = Model(path)
    a.save(tmp_path / "x.vrm")
    b = Model(tmp_path / "x.vrm")
    strip = lambda j: {k: v for k, v in j.items() if k not in ("buffers", "bufferViews")}
    assert strip(a.json) == strip(b.json)
    assert a.glb.views == b.glb.views


def test_body_bake_keeps_shape(path, tmp_path):
    a = Model(path)
    floor = a.vertices()[:, 1].min()
    a.set_body("頭", 1.5)
    a.set_body("脚", .7)
    a.set_body("手", 1.3)
    assert abs(a.vertices()[:, 1].min() - floor) < 1e-6
    a.save(tmp_path / "x.vrm")
    b = Model(tmp_path / "x.vrm")
    assert np.allclose(b.rest_s, 1)
    assert np.abs(a.vertices() - b.vertices()).max() < 1e-4
    a.set_pose(POSE), b.set_pose(POSE)
    diff = np.abs(a.vertices() - b.vertices()).max(1)
    single = np.concatenate([g.weights.max(1) > .9999 for g in a.geoms])
    assert single.sum() > 5000 and diff[single].max() < 1e-4
    # 複数の骨が引き合う継ぎ目は、倍率の違う行列の混合になるため厳密には一致しない
    assert diff.max() < .005


def test_pose_roundtrip(path):
    m = Model(path)
    m.set_pose(POSE)
    v = m.vertices()
    p = m.get_pose()
    m.reset_pose()
    assert np.abs(m.vertices() - v).max() > .1
    m.set_pose(p)
    assert np.abs(m.vertices() - v).max() < 1e-4


def test_undo_snapshot(path):
    m = Model(path)
    v, s, js = m.vertices(), m.snapshot(), repr(m.json)
    m.set_body("頭", 2)
    m.weights["Joy"] = 1
    m.materials[0].color = (1, 0, 0)
    m.set_image(0, Image.new("RGBA", (4, 4)))
    m.restore(s)
    assert np.allclose(m.vertices(), v) and repr(m.json) == js and m.image(0).width > 4


def test_expression_edit(path, tmp_path):
    m = Model(path)
    m.set_expression("New", [(0, 3, .5), (0, 7, 1)])
    m.save(tmp_path / "x.vrm")
    b = Model(tmp_path / "x.vrm")
    b.weights = {"New": 1}
    w = b.morph_weights(0)
    assert w[3] == .5 and w[7] == 1 and w.sum() == 1.5
    b.delete_expression("New")
    assert "New" not in [e["name"] for e in b.expressions()]


def test_material_edit(path, tmp_path):
    m = Model(path)
    want = dict(color=(.2, .4, .6, 1), shade_color=(.1, .2, .3), outline_color=(.5, 0, 0), outline_width=.002,
                cutoff=.3, shade_shift=.1, toony=.8)
    for k, v in want.items():
        setattr(m.materials[6], k, v)
    m.save(tmp_path / "x.vrm")
    b = Model(tmp_path / "x.vrm").materials[6]
    for k, v in want.items():
        assert np.allclose(getattr(b, k), v, atol=1e-6), k


def test_isolate_shared_texture(path):
    m = Model(path)
    hair = m.materials[6]
    old = m.image_of(hair.texture)
    others = [x.texture for x in m.materials[:6]]
    before = m.image_bytes(old)
    new = hair.isolate(old)
    m.set_image(new, Image.new("RGBA", (8, 8), "red"))
    assert m.image(m.image_of(hair.texture)).size == (8, 8)
    assert m.image_bytes(old) is before and [x.texture for x in m.materials[:6]] == others


def test_springs_stay_finite_and_keep_length(path):
    m = Model(path)
    s = Springs(m)
    assert s.joints
    for k in range(60):
        m.set_rel_q(m.human["head"], euler_q(0, 40 * np.sin(k / 5), 0))
        s.step(1 / 60)
    assert np.isfinite(m.world()).all()
    for j in s.joints:
        assert abs(np.linalg.norm(m.q[j["node"]]) - 1) < 1e-6


@pytest.mark.parametrize("data", [b"", b"hello world, this is not glb", b"glTF" + b"\2\0\0\0" + b"\xff" * 20])
def test_bad_file(tmp_path, data):
    (tmp_path / "x.vrm").write_bytes(data)
    with pytest.raises(VrmError):
        Glb.load(tmp_path / "x.vrm")


@pytest.mark.parametrize("mode", ["RGBA", "RGB", "P", "L", "I;16"])
def test_decode_matches_pil(mode):
    """速い展開経路でも PIL と同じ画素になる"""
    import io

    from vrmkit.model import decode_rgba
    a = np.random.RandomState(0).randint(0, 256, (16, 20, 4), np.uint8)
    im = Image.fromarray(a[..., 0].astype(np.uint16) * 200) if mode == "I;16" else Image.fromarray(a).convert(mode)
    b = io.BytesIO()
    im.save(b, "PNG")
    assert np.array_equal(decode_rgba(b.getvalue()), np.array(Image.open(io.BytesIO(b.getvalue())).convert("RGBA")))
