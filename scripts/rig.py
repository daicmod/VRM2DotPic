"""撮影用の下回り。描画は自作ライブラリ vrmkit が行う (Blender 不要)"""
import math, os, sys
sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), '..'))
from vrmkit import Stage

def load(path):
    return setup(Stage(path))

def setup(st):
    st.style = 'sprite'                                  # 2階調のドット絵用トゥーン
    st.renderer.sprite_shade = (.50, .40, .58)           # 陰に掛ける色 (リニア)
    st.renderer.sprite_threshold = -.05                  # 法線・光がこれ以下なら陰
    st.renderer.sprite_rule = toon
    return st

def toon(name):
    """マテリアル名 -> (陰を付けない, 半透明のまま重ねる)"""
    return any(k in name for k in ('Eye', 'Mouth', 'Face')), 'Iris' in name or 'Highlight' in name

def reset(st):
    st.reset()

def rot(st, name, axis, deg):
    """ワールド軸まわりに回す。親から順に呼ぶこと。モデルに無い任意ボーンは無視する"""
    if st.has(name): st.rotate(name, axis, deg)

def camera(st, az, height, cz, elev=0):
    """az=0 が正面(+Y側)。光はカメラから 40 度ずらす"""
    st.camera(az, height, cz, elev)
    s = math.radians(az + 40); st.light((math.sin(s), math.cos(s), .9))

def render(st, w, h, read=True):
    """RGBA 配列。read=False なら GPU に置いたまま返す(速い)"""
    # MSAA は GPU によって描くたびに値が 1 ほど揺れ、減色結果まで変わる。3倍で描いて縮めれば毎回同じになる
    return st.render(w, h, style='sprite', ssaa=3, samples=0, read=read)
