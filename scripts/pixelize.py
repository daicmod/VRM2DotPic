"""高解像度連番 -> ドット絵シート。

  python scripts/pixelize.py raw out [--sizes 48 64] [--colors 24] [--no-eyes]

撮影から一気に作るなら make.py のほうが速い(PNG を経由しない)。
"""
import argparse, json, os, sys, numpy as np, cv2
from concurrent.futures import ThreadPoolExecutor
from threading import BoundedSemaphore, local
from PIL import Image
SIZES = {48: 64, 64: 80, 96: 128}       # 身長px : 1コマの大きさpx
BODY = {'normal': 1.0, 'chibi': .62}    # 首から下の縦縮小率
K = 8                                   # 縮小前の倍率
SAMPLES = 10000                         # 減色で色を選ぶときに見るドット数。40000 にしても誤差は 1% も変わらず、3倍以上遅い
OUT = (43,24,34); LASH = (43,20,28); IRIS = (140,78,46); IRIS2 = (206,140,84); HI = (255,255,255)
EYE = {4:["LLLL","LHLI","LLLI","IIJI",".JJ."], 3:["LLL","HLI","LLI","IJ."], 2:["LL","HL","LI"], 1:["L","L","I"]}
EYE_W = {('chibi',48):2, ('chibi',64):3, ('chibi',96):4, ('normal',96):1, ('normal',64):1}   # 目の幅px
CROSS = cv2.getStructuringElement(cv2.MORPH_CROSS, (3,3))

_tls = local()
def buf(key, *shape):
    """スレッドごとに使い回す float32 の作業領域。大きな配列を毎回確保すると並列にならないほど遅い"""
    n = int(np.prod(shape)); b = _tls.__dict__.get(key)
    if b is None or b.size < n: b = _tls.__dict__[key] = np.empty(n*5//4, np.float32)
    return b[:n].reshape(shape)

class Shape:
    """頭身ごとの寸法。正面の待機コマから決める"""
    def __init__(self, v, a0, eyes):
        ys = np.where(a0[..., 3].max(1) > 127)[0]; top, self.g = ys[0], ys[-1]+1
        self.W = a0.shape[1]; self.b = BODY[v]
        ey0 = np.mean([e[1] for e in eyes])*self.W
        # 首の高さ: 目からあごまでを頭の大きさから見積もる
        self.neck_off = (ey0-top)*(.62 if v == 'chibi' else 0)
        self.total = (ey0+self.neck_off-top)+(self.g-ey0-self.neck_off)*self.b

def shrink(a, eyes, sh, H):
    """1枚を身長 H のコマへ縮小する。-> (色, 不透明マスク, 目の位置)。キャラのいる範囲だけ計算する"""
    C = SIZES[H]; W, g, b = sh.W, sh.g, sh.b; s = H/sh.total
    e = np.array(eyes)*W; seam = int(e[:, 1].mean()+sh.neck_off); G = C-4
    def Y(y): return G-((g-y)*b*s if y >= seam else ((g-seam)*b+(seam-y))*s)
    X = lambda x: C/2+(x-W/2)*s
    x0, y0, crop = a
    h, w = crop.shape[:2]
    cx0, cx1 = max(0, int(X(x0-1))-1), min(C, int(X(x0+w+1))+2)
    cy0, cy1 = max(0, int(Y(y0-1))-1), min(C, int(Y(y0+h+1))+2)
    yy = (np.arange(cy0*K, cy1*K)+.5)/K; ys = Y(seam)
    my = (np.where(yy >= ys, g-(G-yy)/(b*s), seam-(ys-yy)/s).astype(np.float32)-.5)-y0
    mx = (((np.arange(cx0*K, cx1*K)+.5)/K-C/2)/s+W/2).astype(np.float32)-.5-x0
    n = len(my), len(mx); ux, uy, big = buf('ux', *n), buf('uy', *n), buf('big', *n, 4)
    ux[:] = mx; uy[:] = my[:, None]; cv2.remap(crop, ux, uy, cv2.INTER_LINEAR, dst=big)
    sm = np.zeros((C, C, 4), np.float32)
    sm[cy0:cy1, cx0:cx1] = cv2.resize(big, (cx1-cx0, cy1-cy0), interpolation=cv2.INTER_AREA)
    al = sm[..., 3]; rgb = sm[..., :3]/np.maximum(al, 1e-4)[..., None]
    bl = cv2.GaussianBlur(sm, (0, 0), 1.0); bl = bl[..., :3]/np.maximum(bl[..., 3:], 1e-4)
    rgb = np.clip(rgb+.35*(rgb-bl), 0, 1)               # 軽いシャープ
    lum = rgb.mean(-1, keepdims=True); rgb = np.clip(lum+(rgb-lum)*1.2, 0, 1)
    return rgb, al > .5, [(X(x), Y(y)) for x, y in e]

def premultiply(a):
    """RGBA uint8 -> (x0, y0, 乗算済み float の切り抜き)。次に同じスレッドで呼ぶまで有効"""
    al = a[..., 3]; x, y, w, h = cv2.boundingRect(al)
    x0, y0 = max(0, x-2), max(0, y-2)
    q = a[y0:y+h+2, x0:x+w+2]; c = buf('crop', *q.shape); np.divide(q, np.float32(255), out=c, dtype=np.float32)
    for i in range(3): np.multiply(c[..., i], c[..., 3], out=c[..., i])     # まとめて掛けるより速い
    return x0, y0, c

def isolated(idx, m):
    """周囲 8 ドットに同じ色が無いドットの (y, x)。画像の端は除く"""
    c = idx[1:-1, 1:-1]; same = np.zeros(c.shape, bool); n, w = idx.shape
    for dy in (0, 1, 2):
        for dx in (0, 1, 2):
            if (dy, dx) != (1, 1): same |= idx[dy:n-2+dy, dx:w-2+dx] == c
    y, x = np.where(m[1:-1, 1:-1] & ~same)
    return zip(y+1, x+1)

def build(v, H, cells, colors, eyes, tint, out):
    """1サイズ分のコマ {(f,d): (色, マスク, 目)} -> 減色・縁取り・目の描き込みをしてシートを保存"""
    C = SIZES[H]; cells = dict(sorted(cells.items()))
    iris, iris2 = [tuple(int(round(c*t)) for c, t in zip(q, tint)) for q in (IRIS, IRIS2)]
    ec = {'L': LASH, 'H': HI, 'I': iris, 'J': iris2}
    px = np.concatenate([rgb[m] for rgb, m, _ in cells.values()]).astype(np.float32)
    lab = cv2.cvtColor(px[None], cv2.COLOR_RGB2LAB)[0]
    cv2.setRNGSeed(1); rs = np.random.RandomState(1)
    _, _, cen = cv2.kmeans(lab[rs.choice(len(lab), min(SAMPLES, len(lab)), False)], colors-5, None, (3, 60, .1), 4, cv2.KMEANS_PP_CENTERS)
    pal = (np.clip(cv2.cvtColor(cen[None], cv2.COLOR_LAB2RGB)[0], 0, 1)*255).round().astype(np.uint8)
    near = np.concatenate([((lab[i:i+4096, None]-cen[None])**2).sum(-1).argmin(-1) for i in range(0, len(lab), 4096)])
    sheet = np.zeros((C*8, C*9, 4), np.uint8); at = 0
    for (f, d), (rgb, m, E) in cells.items():
        n = int(m.sum()); idx = np.full((C, C), -1); idx[m] = near[at:at+n]; at += n
        src_i = idx.tolist()                            # 孤立ドットは周囲で一番多い色にする
        for y, x in list(isolated(idx, m)):
            q = [c for r in src_i[y-1:y+2] for c in r[x-1:x+2] if c >= 0]; q.remove(src_i[y][x])
            if q: idx[y, x] = min(set(q), key=lambda c: (-q.count(c), c))
        im = np.zeros((C, C, 4), np.uint8); im[m, :3] = pal[idx[m]]; im[m, 3] = 255
        edge = (cv2.dilate(m.astype(np.uint8), CROSS) > 0) & ~m
        im[edge] = (*OUT, 255)
        w = EYE_W.get((v, H))
        if w and eyes and d in (0, 1, 2, 6, 7):
            if d in (2, 6): E = [(np.mean([p[0] for p in E]), E[0][1])]
            far = max(E)[0] if d == 1 else min(E)[0] if d == 7 else None
            for ex, ey in E:
                st = EYE[max(1, w-1) if (ex == far or d in (2, 6)) else w]
                x0 = int(round(ex-len(st[0])/2)); y0 = int(round(ey-len(st)/2+H/80))
                for j, r in enumerate(st):
                    for i, ch in enumerate(r):
                        if ch in ec and m[y0+j, x0+i]: im[y0+j, x0+i] = (*ec[ch], 255)
        sheet[d*C:(d+1)*C, f*C:(f+1)*C] = im
    path = f'{out}/{v}_{H}px_sheet.png'; Image.fromarray(sheet).save(path)
    return path

def convert(frames, out, sizes=tuple(SIZES), colors=24, eyes=True, tint=(1, 1, 1), progress=None):
    """frames: (名前 'chibi/d0_f3', RGBA かそれを返す関数, 目の位置) の列。頭身ごとに 72 コマ続け、先頭は d0_f0 とする。
    描画(呼び出し側)と変換(スレッド)を並行に進め、保存したシートのパスを返す"""
    if colors < 6: raise ValueError('色数は 6 以上にしてください(固定色を 5 色使います)')
    os.makedirs(out, exist_ok=True)
    n = max(2, min(8, (os.cpu_count() or 4)-2)); gate = BoundedSemaphore(n*3)   # 溜め込み過ぎ防止
    old = cv2.getNumThreads(); cv2.setNumThreads(1)     # 並列化はコマ単位で行う
    shapes, jobs, done = {}, {}, []
    def work(a, e, sh):
        try:
            if callable(a): a = a()
            c = premultiply(a); return {H: shrink(c, e, sh, H) for H in sizes}
        finally: gate.release()
    def finish(v, H, jobs):                             # コマの処理は先に始まっているので、ここで待っても詰まらない
        return build(v, H, {(f, d): j.result()[H] for (_, f, d), j in jobs.items()}, colors, eyes, tint, out)
    try:
        with ThreadPoolExecutor(n) as ex:
            try:
                for i, (name, a, e) in enumerate(frames):
                    v, k = name.split('/'); d, f = (int(q[1:]) for q in k.split('_'))
                    if v not in shapes:
                        if callable(a): a = a()
                        shapes[v] = Shape(v, a, e)
                    gate.acquire(); jobs[v, f, d] = ex.submit(work, a, e, shapes[v])
                    if progress: progress(i+1)
                    if len(jobs) == 72:                 # 頭身ひとつ分がそろったら、次の撮影と並行して仕上げる
                        done += [ex.submit(finish, v, H, jobs) for H in sizes]; jobs = {}
                return [j.result() for j in done]
            except BaseException:
                ex.shutdown(wait=True, cancel_futures=True); raise
    finally: cv2.setNumThreads(old)

def options(ap):
    ap.add_argument('--sizes', nargs='+', type=int, choices=list(SIZES), default=list(SIZES), help='身長px')
    ap.add_argument('--colors', type=int, default=24)
    ap.add_argument('--no-eyes', action='store_true', help='目のドットを上書きしない(目を閉じた表情など)')

def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('src'); ap.add_argument('out'); options(ap); a = ap.parse_args()
    with open(a.src+'/meta.json') as f: meta = json.load(f)
    def load(n):                                        # np.fromfile: 日本語パスでも読める読み方
        return lambda: cv2.cvtColor(cv2.imdecode(np.fromfile(f'{a.src}/{n}.png', np.uint8), -1), cv2.COLOR_BGRA2RGBA)
    frames = [(f'{v}/d{d}_f{f}', load(f'{v}/d{d}_f{f}'), meta[f'{v}/d{d}_f{f}'])
              for v in meta.get('_variants', BODY) for f in range(9) for d in range(8)]
    try: paths = convert(frames, a.out, a.sizes, a.colors, not a.no_eyes, meta.get('_iris_tint', (1, 1, 1)))
    except ValueError as e: sys.exit(str(e))
    print(*paths, sep='\n')

if __name__ == '__main__': main()
