"""VRM -> 8方向×(待機1+歩き8)の高解像度連番。続けてドット絵にするだけなら make.py が速い。

  python scripts/shoot.py model.vrm raw
  python scripts/shoot.py model.vrm raw --variants chibi --pose pose.json --expr Joy=1

--pose は GUI で保存したポーズを待機コマに使う(表情は全コマに反映)。
pose() は GUI の「歩行プレビュー」からも呼ばれるので、動きを直すときはここだけ直せばよい。
"""
import sys, os, math, json, argparse
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from concurrent.futures import ThreadPoolExecutor
import numpy as np, cv2, rig

VAR = {'normal': 1.0, 'chibi': 2.0}   # 頭の倍率
PX = 960; FILL = .8                   # 画像の80%をキャラの身長にあてる
FEET = [s + n for s in ('left', 'right') for n in ('Foot', 'Toes')]

def pose(st, head=1, ph=None, custom=None):
    """ph=None で待機、0..2π で歩き。custom は待機に使うポーズ(dict)"""
    rig.reset(st); R = lambda n, a, d: rig.rot(st, n, a, d)
    feet = [f for f in FEET if st.has(f)]
    rest = {f: st.pos(f)[2] for f in feet}
    if ph is None and custom:
        w = dict(st.model.weights); st.model.set_pose(custom); st.model.weights = w
    else:
        walk = ph is not None; amp = 1 if walk else 0
        s0 = math.sin(ph) if walk else 0
        R('spine', 'X', -3*amp); R('upperChest' if st.has('upperChest') else 'chest', 'Z', -6*s0)
        R('neck', 'Z', 6*s0)
        for s, o in (('right', 0), ('left', math.pi)):
            sg = 1 if st.pos(s+'UpperArm')[0] > 0 else -1
            p = (ph+o) if walk else 0
            t = 26*math.sin(p)*amp+3*amp; k = -(6+48*max(0, math.cos(p)))*amp
            R(s+'UpperLeg', 'X', t); R(s+'LowerLeg', 'X', k)
            tgt = (12*max(0, math.sin(p))-22*max(0, -math.sin(p)))*amp
            R(s+'Foot', 'X', tgt-t-k)
            R(s+'UpperArm', 'Y', 74*sg); R(s+'UpperArm', 'X', -26*math.sin(p)*amp)
            R(s+'LowerArm', 'X', 18*amp+4)
    st.scale('head', head)
    # 低いほうの足を地面に合わせる
    st.move('hips', (0, 0, -min(st.pos(f)[2]-rest[f] for f in feet)))

def iris(st):
    """左右の瞳の中心を、頭ボーンのローカル座標で返す"""
    rig.reset(st); inv = np.linalg.inv(st.world('head'))
    v = st.vertices('Iris')
    if len(v): c = [(q.min(0)+q.max(0))/2 for q in (v[v[:, 0] > 0], v[v[:, 0] <= 0])]
    elif st.has('leftEye') and st.has('rightEye'): c = [st.pos('rightEye'), st.pos('leftEye')]
    else: raise ValueError('瞳のマテリアル(名前に Iris を含む)も目のボーンも見つかりません')
    return [inv @ [*p, 1] for p in c]

def iris_tint(st):
    """エディタで瞳マテリアルに掛けた色。pixelize.py が描く目の色に反映する"""
    for m in st.model.materials:
        if 'Iris' in m.name: return list(m.color[:3])
    return [1, 1, 1]

def frames(st, variants=tuple(VAR), custom=None, draw=True, read=True):
    """1コマずつ (名前, 画像, 左右の瞳の位置 0..1) を返す"""
    rig.setup(st); ir = iris(st); head_z = st.pos('head')[2]; top0 = st.vertices()[:, 2].max()
    for v in variants:
        head = VAR[v]; top = head_z+(top0-head_z)*head; span = top/FILL
        for f in range(9):
            pose(st, head, None if f == 0 else (f-1)/8*2*math.pi, custom)
            eyes = [(st.world('head') @ p)[:3] for p in ir]
            for d in range(8):
                rig.camera(st, d*45, span, top*.5+span*.03, 10)
                yield f'{v}/d{d}_f{f}', rig.render(st, PX, PX, read) if draw else None, st.project(eyes).tolist()

def options(ap):
    ap.add_argument('src'); ap.add_argument('out')
    ap.add_argument('--variants', nargs='+', choices=list(VAR), default=list(VAR))
    ap.add_argument('--pose', help='待機コマに使うポーズ JSON')
    ap.add_argument('--expr', action='append', default=[], metavar='名前=値', help='表情(繰り返し指定可)')

def prepare(a):
    """引数どおりにモデルと表情を用意する -> (Stage, 待機ポーズ)"""
    st = rig.load(a.src); custom = None
    if a.pose:
        with open(a.pose, encoding='utf-8') as f: custom = json.load(f)
        for k, v in custom.get('expressions', {}).items(): st.expression(k, v)
    for e in a.expr:
        k, _, v = e.rpartition('='); st.expression(k, float(v))
    return st, custom

def save(path, a):
    b = cv2.imencode('.png', cv2.cvtColor(a, cv2.COLOR_RGBA2BGRA), [cv2.IMWRITE_PNG_COMPRESSION, 1])[1]
    b.tofile(path)                                       # cv2.imwrite は日本語パスに書けない

def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    options(ap); ap.add_argument('--meta-only', action='store_true'); a = ap.parse_args()
    try: st, custom = prepare(a)
    except (KeyError, ValueError) as e: sys.exit(str(e.args[0]))
    meta = {'_variants': a.variants, '_iris_tint': iris_tint(st)}
    for v in a.variants: os.makedirs(f'{a.out}/{v}', exist_ok=True)
    with ThreadPoolExecutor(max(2, min(8, (os.cpu_count() or 4)-2))) as ex:
        jobs = []
        for name, im, eyes in frames(st, a.variants, custom, not a.meta_only):
            meta[name] = eyes
            if im is not None: jobs.append(ex.submit(save, f'{a.out}/{name}.png', im))
            if len(jobs) > 24: jobs.pop(0).result()      # 溜め込み過ぎ防止
        for j in jobs: j.result()
    with open(a.out+'/meta.json', 'w') as f: json.dump(meta, f)

if __name__ == '__main__': main()
