"""高解像度連番 -> ドット絵シート。

  python scripts/pixelize.py raw out [--sizes 48 64] [--colors 24] [--no-eyes]

撮影から一気に作るなら make.py のほうが速い(PNG を経由しない)。
"""
import argparse, json, os, sys
sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), '..'))
import numpy as np, cv2
from concurrent.futures import ThreadPoolExecutor
from vrmkit.render import Atlas, Renderer
SIZES = {48: 64, 64: 80, 96: 128}       # 身長px : 1コマの大きさpx
BODY = {'normal': 1.0, 'chibi': .62}    # 首から下の縦縮小率
K = 8                                   # 縮小前の倍率
SAMPLES = 10000                         # 減色で色を選ぶときに見るドット数。40000 にしても誤差は 1% も変わらず、3倍以上遅い
OUT = (43,24,34); LASH = (43,20,28); IRIS = (140,78,46); IRIS2 = (206,140,84); HI = (255,255,255)
EYE = {4:["LLLL","LHLI","LLLI","IIJI",".JJ."], 3:["LLL","HLI","LLI","IJ."], 2:["LL","HL","LI"], 1:["L","L","I"]}
EYE_W = {('chibi',48):2, ('chibi',64):3, ('chibi',96):4, ('normal',96):1, ('normal',64):1}   # 目の幅px
CROSS = cv2.getStructuringElement(cv2.MORPH_CROSS, (3,3))

class Shape:
    """頭身ごとの寸法。正面の待機コマから決める"""
    def __init__(self, v, a0, eyes):
        ys = np.where(a0[..., 3].max(1) > 127)[0]; top, self.g = ys[0], ys[-1]+1
        self.W = a0.shape[1]; self.b = BODY[v]
        ey0 = np.mean([e[1] for e in eyes])*self.W
        # 首の高さ: 目からあごまでを頭の大きさから見積もる
        self.neck_off = (ey0-top)*(.62 if v == 'chibi' else 0)
        self.total = (ey0+self.neck_off-top)+(self.g-ey0-self.neck_off)*self.b
        self.xs = {H: np.rint((((np.arange(C*K)+.5)/K-C/2)/(H/self.total)+self.W/2-.5)*32)/32 for H, C in SIZES.items()}

def place(eyes, sh, H):
    """1枚を身長 H のコマへどう縮めるか -> (読み取り座標 x, y, コマ上の目の位置)。実際の縮小は GPU が行う"""
    C = SIZES[H]; W, g, b = sh.W, sh.g, sh.b; s = H/sh.total
    e = np.array(eyes)*W; seam = int(e[:, 1].mean()+sh.neck_off); G = C-4
    def Y(y): return G-((g-y)*b*s if y >= seam else ((g-seam)*b+(seam-y))*s)
    X = lambda x: C/2+(x-W/2)*s
    q = (np.arange(C*K)+.5)/K; ys = Y(seam)
    my = np.where(q >= ys, g-(G-q)/(b*s), seam-(ys-q)/s)-.5
    return sh.xs[H], np.rint(my*32)/32, [(X(x), Y(y)) for x, y in e]

def sharpen(sm):
    """縮小済みの1コマ(乗算済み) -> (色, 不透明マスク)"""
    al = sm[..., 3]; rgb = sm[..., :3]/np.maximum(al, 1e-4)[..., None]
    bl = cv2.GaussianBlur(sm, (0, 0), 1.0); bl = bl[..., :3]/np.maximum(bl[..., 3:], 1e-4)
    rgb = np.clip(rgb+.35*(rgb-bl), 0, 1)               # 軽いシャープ
    lum = rgb.mean(-1, keepdims=True); rgb = np.clip(lum+(rgb-lum)*1.2, 0, 1)
    return rgb, al > .5

def isolated(idx, m):
    """周囲 8 ドットに同じ色が無いドットの (y, x)。画像の端は除く"""
    c = idx[1:-1, 1:-1]; same = np.zeros(c.shape, bool); n, w = idx.shape
    for dy in (0, 1, 2):
        for dx in (0, 1, 2):
            if (dy, dx) != (1, 1): same |= idx[dy:n-2+dy, dx:w-2+dx] == c
    y, x = np.where(m[1:-1, 1:-1] & ~same)
    return zip(y+1, x+1)

def palette(lab, k):
    """k-means を 4 通りの初期値で同時に走らせ、一番誤差の小さい配色を選ぶ"""
    pick = lab[np.random.RandomState(1).choice(len(lab), min(SAMPLES, len(lab)), False)]
    def attempt(seed):
        cv2.setRNGSeed(seed)                            # 乱数はスレッドごとなので、並行しても結果は毎回同じ
        return cv2.kmeans(pick, k, None, (3, 60, .1), 1, cv2.KMEANS_PP_CENTERS)
    return min(_trials.map(attempt, range(1, 5)), key=lambda r: r[0])[2]
_trials = ThreadPoolExecutor(max(2, min(12, (os.cpu_count() or 4)-2)))

def build(v, H, atlas, marks, colors, eyes, tint, out):
    """1サイズ分のコマ atlas[d, f] と目の位置 marks[f, d] -> 減色・縁取り・目の描き込みをしてシートを保存"""
    C = SIZES[H]; cells = []
    for f in range(9):
        for d in range(8):                              # 余白を除いた範囲だけ計算する(6 はぼかしと縁取りの分)
            sm = atlas[d, f]; on = sm[..., 3] > 0; ys, xs = np.where(on.any(1))[0], np.where(on.any(0))[0]
            y0, x0 = max(0, ys[0]-6), max(0, xs[0]-6)
            cells.append((f, d, y0, x0, *sharpen(np.ascontiguousarray(sm[y0:ys[-1]+7, x0:xs[-1]+7]))))
    iris, iris2 = [tuple(int(round(c*t)) for c, t in zip(q, tint)) for q in (IRIS, IRIS2)]
    ec = {'L': LASH, 'H': HI, 'I': iris, 'J': iris2}
    px = np.concatenate([c[4][c[5]] for c in cells]).astype(np.float32)
    lab = cv2.cvtColor(px[None], cv2.COLOR_RGB2LAB)[0]; cen = palette(lab, colors-5)
    pal = (np.clip(cv2.cvtColor(cen[None], cv2.COLOR_LAB2RGB)[0], 0, 1)*255).round().astype(np.uint8)
    pal = np.vstack([np.c_[pal, np.full(len(pal), 255, np.uint8)], np.zeros((1, 4), np.uint8)])   # 最後(-1)は透明
    near = ((cen**2).sum(1)-2*lab @ cen.T).argmin(1)    # 一番近い色
    sheet = np.zeros((C*8, C*9, 4), np.uint8); at = 0
    for f, d, cy, cx, rgb, m in cells:
        n = int(m.sum()); idx = np.full(m.shape, -1); idx[m] = near[at:at+n]; at += n
        src_i = idx.tolist()                            # 孤立ドットは周囲で一番多い色にする
        for y, x in list(isolated(idx, m)):
            q = [c for r in src_i[y-1:y+2] for c in r[x-1:x+2] if c >= 0]; q.remove(src_i[y][x])
            if q: idx[y, x] = max(sorted(set(q)), key=q.count)
        im = pal[idx]
        im[(cv2.dilate(m.astype(np.uint8), CROSS) > 0) & ~m] = (*OUT, 255)
        w = EYE_W.get((v, H)); E = marks[f, d]
        if w and eyes and d in (0, 1, 2, 6, 7):
            if d in (2, 6): E = [(np.mean([p[0] for p in E]), E[0][1])]
            far = max(E)[0] if d == 1 else min(E)[0] if d == 7 else None
            for ex, ey in E:
                st = EYE[max(1, w-1) if (ex == far or d in (2, 6)) else w]
                x0 = int(round(ex-len(st[0])/2))-cx; y0 = int(round(ey-len(st)/2+H/80))-cy
                for j, r in enumerate(st):
                    for i, ch in enumerate(r):
                        y, x = y0+j, x0+i
                        if ch in ec and 0 <= y < len(m) and 0 <= x < len(m[0]) and m[y, x]: im[y, x] = (*ec[ch], 255)
        sheet[d*C+cy:d*C+cy+len(im), f*C+cx:f*C+cx+len(im[0])] = im
    path = f'{out}/{v}_{H}px_sheet.png'
    cv2.imencode('.png', cv2.cvtColor(sheet, cv2.COLOR_RGBA2BGRA))[1].tofile(path)
    return path

def convert(gpu, frames, out, sizes=tuple(SIZES), colors=24, eyes=True, tint=(1, 1, 1), progress=None):
    """frames: (名前 'chibi/d0_f3', RGBA 配列か GPU 上のテクスチャ, 目の位置) の列。
    頭身ごとに 72 コマ続け、先頭は d0_f0 とする。gpu は Renderer。保存したシートのパスを返す"""
    if colors < 6: raise ValueError('色数は 6 以上にしてください(固定色を 5 色使います)')
    os.makedirs(out, exist_ok=True); done = []
    old = cv2.getNumThreads(); cv2.setNumThreads(1)     # 並列化はシート単位で行う
    try:
        with ThreadPoolExecutor(max(2, min(6, (os.cpu_count() or 4)-1))) as ex:
            for i, (name, a, e) in enumerate(frames):
                v, k = name.split('/'); d, f = (int(q[1:]) for q in k.split('_'))
                if i % 72 == 0:
                    if not isinstance(a, np.ndarray): first = np.frombuffer(a.read(), np.uint8).reshape(*a.size[::-1], 4)[::-1]
                    else: first = a
                    sh = Shape(v, first, e); marks = {H: {} for H in sizes}
                    atlas = {H: Atlas(gpu, SIZES[H], 9, 8, K) for H in sizes}
                if isinstance(a, np.ndarray): a = gpu.upload(a)
                for H in sizes:
                    x, y, marks[H][f, d] = place(e, sh, H); atlas[H].put(f, d, a, x, y)
                if progress: progress(i+1)
                if i % 72 == 71:                        # 頭身ひとつ分がそろったら、次の撮影と並行して仕上げる
                    done += [ex.submit(build, v, H, atlas[H].read(), marks[H], colors, eyes, tint, out) for H in sizes]
            return [j.result() for j in done]
    finally: cv2.setNumThreads(old)

def options(ap):
    ap.add_argument('--sizes', nargs='+', type=int, choices=list(SIZES), default=list(SIZES), help='身長px')
    ap.add_argument('--colors', type=int, default=24)
    ap.add_argument('--no-eyes', action='store_true', help='目のドットを上書きしない(目を閉じた表情など)')

def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument('src'); ap.add_argument('out'); options(ap); a = ap.parse_args()
    with open(a.src+'/meta.json') as f: meta = json.load(f)
    names = [f'{v}/d{d}_f{f}' for v in meta.get('_variants', BODY) for f in range(9) for d in range(8)]
    def load(n):                                        # np.fromfile: 日本語パスでも読める読み方
        return cv2.cvtColor(cv2.imdecode(np.fromfile(f'{a.src}/{n}.png', np.uint8), -1), cv2.COLOR_BGRA2RGBA)
    def frames():
        with ThreadPoolExecutor(max(2, min(8, (os.cpu_count() or 4)-2))) as ex:
            for i in range(0, len(names), 24):          # 全部を一度に読むとメモリを使い過ぎる
                for n, im in zip(names[i:i+24], ex.map(load, names[i:i+24])): yield n, im, meta[n]
    try: paths = convert(Renderer(), frames(), a.out, a.sizes, a.colors, not a.no_eyes, meta.get('_iris_tint', (1, 1, 1)))
    except ValueError as e: sys.exit(str(e))
    print(*paths, sep='\n')

if __name__ == '__main__': main()
