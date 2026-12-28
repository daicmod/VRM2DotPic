import numpy as np
from PIL import Image

import make
import pixelize
import rig
import shoot
from conftest import SAMPLE


def test_make_is_repeatable_and_matches_the_two_step_way(tmp_path, monkeypatch):
    """PNG を経由してもしなくても、何度実行しても同じシートになる"""
    st = rig.load(str(SAMPLE))
    a = make.make(st, str(tmp_path / "a"), ["chibi"], sizes=[48, 96])
    b = make.make(st, str(tmp_path / "b"), ["chibi"], sizes=[48, 96])
    raw = str(tmp_path / "raw")
    monkeypatch.setattr("sys.argv", ["shoot", str(SAMPLE), raw, "--variants", "chibi"])
    shoot.main()
    monkeypatch.setattr("sys.argv", ["pixelize", raw, str(tmp_path / "c"), "--sizes", "48", "96"])
    pixelize.main()
    for x, y in zip(a, b):
        i = np.array(Image.open(x))
        assert (i[..., 3] > 0).any()
        assert np.array_equal(i, np.array(Image.open(y)))
        assert np.array_equal(i, np.array(Image.open(x.replace("/a/", "/c/").replace("\\a/", "\\c/"))))


def test_isolated_dots():
    idx = np.zeros((5, 5), int)
    idx[2, 2] = 1
    assert list(pixelize.isolated(idx, idx >= 0)) == [(2, 2)]
