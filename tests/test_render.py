import numpy as np
import pytest

from conftest import SAMPLE, to_v1
from vrmkit import Stage


def shot(st, **kw):
    return st.render(200, 300, ssaa=2, **kw).astype(int)


def test_axes(path, renderer):
    """どちらの版でも +Y が正面、左手は -X 側"""
    st = Stage(path, renderer)
    assert st.pos("leftHand")[0] < -.3 < .3 < st.pos("rightHand")[0]
    assert st.vertices("Iris")[:, 1].mean() > st.pos("head")[1]


def test_v0_and_v1_look_the_same(tmp_path, renderer):
    import shoot
    to_v1(SAMPLE, tmp_path / "v1.vrm")
    out = []
    for p in (SAMPLE, tmp_path / "v1.vrm"):
        st = Stage(str(p), renderer)
        shoot.pose(st, 2, 1.0)
        st.camera(45, 2.8, 1.1, 10)
        out.append(shot(st, style="sprite"))
    assert np.abs(out[0] - out[1]).max() <= 2


@pytest.mark.parametrize("style", ["mtoon", "sprite", "texture"])
def test_styles(path, renderer, style):
    a = shot(Stage(path, renderer), style=style)
    assert .05 < (a[..., 3] > 127).mean() < .6
    assert a[a[..., 3] > 127][:, :3].std() > 20


def test_expression_and_hide_change_picture(path, renderer):
    st = Stage(path, renderer)
    st.camera(0, .4, 1.43)
    a = shot(st)
    st.expression("Joy", 1)
    b = shot(st)
    assert np.abs(a - b).max() > 50
    st.model.hidden = {(p.mesh, p.index) for p in st.model.prims if p.material == 6}
    assert (shot(st)[..., 3] > 127).sum() < (b[..., 3] > 127).sum()


def test_hidden_parts_stay_hidden_after_save(path, renderer, tmp_path):
    st = Stage(path, renderer)
    st.model.hidden = {(p.mesh, p.index) for p in st.model.prims if p.material == 6}
    a = shot(st)
    st.model.save(tmp_path / "x.vrm")
    b = shot(Stage(str(tmp_path / "x.vrm"), renderer))
    assert np.abs(a - b).max() <= 2  # 同じ画を描き直しても GPU の丸めで 1 はずれる


def test_feet_on_ground_while_walking(path, renderer):
    import shoot
    st = Stage(path, renderer)
    st.reset()
    rest = st.pos("leftFoot")[2], st.pos("leftToes")[2]
    for ph in (None, 0, 1, 2.5, 4):
        shoot.pose(st, 1, ph)
        low = min(min(st.pos(s + "Foot")[2] - rest[0], st.pos(s + "Toes")[2] - rest[1]) for s in ("left", "right"))
        assert abs(low) < 1e-6


def test_two_renderers_do_not_interfere():
    from vrmkit.render import Renderer
    a, b = Stage(str(SAMPLE), Renderer()), Stage(str(SAMPLE), Renderer())
    kw = dict(style="sprite", samples=0)
    a.renderer.ctx.__enter__()
    x = shot(a, **kw)
    a.renderer.ctx.__exit__(None, None, None)
    b.camera(90, 2, .8)
    with b.renderer.ctx:
        shot(b, **kw)
    with a.renderer.ctx:
        assert np.array_equal(x, shot(a, **kw))
