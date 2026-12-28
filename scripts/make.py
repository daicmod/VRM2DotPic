"""VRM -> ドット絵シートを一気に作る(shoot + pixelize。中間 PNG を書かないので速い)。

  python scripts/make.py model.vrm out
  python scripts/make.py model.vrm out --variants chibi --sizes 64 --expr Joy=1 --no-eyes
"""
import sys, os, argparse
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import shoot, pixelize

def make(st, out, variants, custom=None, progress=None, **kw):
    """読み込み済みの Stage から作る(編集ソフトもこれを呼ぶ)。シートのパスを返す"""
    return pixelize.convert(st.renderer, shoot.frames(st, variants, custom, read=False), out, tint=shoot.iris_tint(st), progress=progress, **kw)

def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    shoot.options(ap); pixelize.options(ap); a = ap.parse_args()
    try:
        st, custom = shoot.prepare(a)
        print(*make(st, a.out, a.variants, custom, sizes=a.sizes, colors=a.colors, eyes=not a.no_eyes), sep='\n')
    except (KeyError, ValueError) as e: sys.exit(str(e.args[0]))

if __name__ == '__main__': main()
