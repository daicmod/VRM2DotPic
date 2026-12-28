"""vrmkit - VRM の読み込み・編集・描画ライブラリ (Blender 不要)

    from vrmkit import Stage
    st = Stage("model.vrm")
    st.rotate("leftUpperArm", "Y", -70)
    st.camera(az=45, height=2, cz=.8)
    st.save_png("out.png", 512, 512)
"""
from .model import Model
from .stage import Stage

__all__ = ["Model", "Stage"]
