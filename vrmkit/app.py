"""VRM 編集・閲覧ソフト本体"""
import importlib
import math
import re
import sys
import time
import traceback
from pathlib import Path

import cv2
import numpy as np
from PIL import Image
from PySide6.QtCore import Qt, QTimer
from PySide6.QtGui import QAction, QActionGroup, QGuiApplication, QImage, QKeySequence, QPainter, QPixmap
from PySide6.QtWidgets import (QApplication, QCheckBox, QComboBox, QFileDialog, QFormLayout, QGroupBox, QHBoxLayout,
                               QInputDialog, QLabel, QLineEdit, QListWidget, QListWidgetItem, QMainWindow, QMessageBox,
                               QProgressBar, QPushButton, QScrollArea, QSpinBox, QSplitter, QTabWidget, QVBoxLayout,
                               QWidget)

from .model import BODY_PARTS, BONES, FINGERS, Model
from .render import Renderer
from .stage import Stage
from .physics import Springs
from .widgets import ColorButton, FloatSlider, Viewport
from .xform import euler_q, q_euler

ROOT = Path(__file__).resolve().parent.parent
SCRIPTS = ROOT / "scripts"
JP = {"hips": "腰", "spine": "背骨", "chest": "胸", "upperChest": "上胸", "neck": "首", "head": "頭", "jaw": "あご",
      "Eye": "目", "Shoulder": "肩", "UpperArm": "上腕", "LowerArm": "前腕", "Hand": "手", "UpperLeg": "太もも",
      "LowerLeg": "すね", "Foot": "足", "Toes": "つま先", "Thumb": "親指", "Index": "人差し指", "Middle": "中指",
      "Ring": "薬指", "Little": "小指", "Metacarpal": " 付け根", "Proximal": " 1", "Intermediate": " 2", "Distal": " 3"}


def load_script(name):
    """scripts/ を読み込む。毎回読み直すので、スクリプトの編集がその場で反映される"""
    if str(SCRIPTS) not in sys.path:
        sys.path.insert(0, str(SCRIPTS))
    for n in ("rig", "shoot", "pixelize", "make"):
        sys.modules.pop(n, None)
    return importlib.import_module(name)


def bone_label(b):
    if b in JP:
        return JP[b]
    side, rest = ("左", b[4:]) if b.startswith("left") else ("右", b[5:])
    return side + "".join(JP[x] for x in re.findall("[A-Z][a-z]+(?:Arm|Leg)?", rest))


def column(*items):
    w = QWidget()
    lay = QVBoxLayout(w)
    for i in items:
        lay.addWidget(i) if isinstance(i, QWidget) else lay.addLayout(i)
    return w


def row(*items):
    lay = QHBoxLayout()
    for i in items:
        lay.addWidget(i)
    return lay


def button(text, slot, tip=""):
    b = QPushButton(text, toolTip=tip)
    b.clicked.connect(lambda: slot())
    return b


def scroll(w):
    s = QScrollArea(widgetResizable=True)
    s.setWidget(w)
    return s


def adjust_hsv(pil, hue, sat, val):
    a = np.array(pil)
    h = cv2.cvtColor(a[..., :3], cv2.COLOR_RGB2HSV_FULL)
    k = np.arange(256)
    h[..., 0] = ((k + round(hue / 360 * 256)) % 256).astype(np.uint8)[h[..., 0]]
    h[..., 1] = np.clip(k * sat, 0, 255).astype(np.uint8)[h[..., 1]]
    h[..., 2] = np.clip(k * val, 0, 255).astype(np.uint8)[h[..., 2]]
    a[..., :3] = cv2.cvtColor(h, cv2.COLOR_HSV2RGB_FULL)
    return Image.fromarray(a)


def pixmap(pil):
    pil = pil.convert("RGBA")
    return QPixmap.fromImage(QImage(pil.tobytes(), *pil.size, pil.width * 4, QImage.Format_RGBA8888))


class Panel(QWidget):
    """右側のタブ 1 枚。refresh() でモデルの状態を画面へ写す"""

    def __init__(self, win):
        super().__init__()
        self.win = win
        self.lay = QVBoxLayout(self)

    @property
    def model(self):
        return self.win.stage.model

    def refresh(self):
        pass


class InfoPanel(Panel):
    V0 = {"title": "タイトル", "author": "作者", "version": "バージョン", "contactInformation": "連絡先", "reference": "参照"}
    V1 = {"name": "タイトル", "authors": "作者 (, 区切り)", "version": "バージョン", "contactInformation": "連絡先",
          "copyrightInformation": "著作権表示"}

    def refresh(self):
        while self.lay.count():
            self.lay.takeAt(0).widget().deleteLater()
        m, meta = self.model, self.model.vrm.setdefault("meta", {})
        fields = self.V1 if m.v1 else self.V0
        box = QGroupBox("モデル情報")
        form = QFormLayout(box)
        for k, label in fields.items():
            v = meta.get(k, "")
            e = QLineEdit(", ".join(v) if isinstance(v, list) else str(v))
            e.editingFinished.connect(lambda k=k, e=e: self._set(k, e.text()))
            form.addRow(label, e)
        self.lay.addWidget(box)
        lic = QGroupBox("ライセンス (表示のみ)")
        form = QFormLayout(lic)
        for k, v in meta.items():
            if k not in fields and k not in ("texture", "thumbnailImage"):
                lab = QLabel(str(v), wordWrap=True, textInteractionFlags=Qt.TextSelectableByMouse)
                lab.setText("\u200b".join(re.split("(?<=[&?/_])", str(v))))  # 長い URL を折り返せるように
                form.addRow(k, lab)
        self.lay.addWidget(lic)
        tri = sum(len(p.indices) for p in m.prims) // 3
        self.lay.addWidget(QLabel(
            f"VRM {'1.0' if m.v1 else '0.x'} / 三角形 {tri:,} / 頂点 {sum(len(g.pos) for g in m.geoms):,}\n"
            f"ノード {len(m.names)} / マテリアル {len(m.materials)} / 画像 {len(m.json.get('images', []))}"))
        self.lay.addWidget(QWidget(), 1)

    def _set(self, key, text):
        meta = self.model.vrm["meta"]
        new = [s.strip() for s in text.split(",") if s.strip()] if key == "authors" else text
        if new != meta.get(key, [] if key == "authors" else ""):
            self.win.edit("meta" + key)
            self.model.vrm["meta"][key] = new


class ExpressionPanel(Panel):
    def __init__(self, win):
        super().__init__(win)
        self.a, self.b = QVBoxLayout(), QVBoxLayout()
        self.filter = QLineEdit(placeholderText="モーフを名前で絞り込み", textChanged=self._filter)
        body = column(QLabel("<b>表情</b>"), self.a, row(button("すべて 0 に戻す", self.clear),
                                                         button("表情を削除…", self.delete)),
                      QLabel("<b>モーフを直接調整</b>"), self.filter, self.b,)
        self.lay.addWidget(scroll(body), 1)
        self.lay.addWidget(button("今の顔を表情として登録…", self.register, "上のスライダーの合成結果を新しい表情にします"))
        self.sliders, self.morphs = {}, {}

    def _wipe(self, lay):
        while lay.count():
            lay.takeAt(0).widget().deleteLater()

    def refresh(self):
        m = self.model
        names = [e["name"] for e in m.expressions()]
        if list(self.sliders) != names:
            self._wipe(self.a)
            self.sliders = {}
            for n in names:
                s = self.sliders[n] = FloatSlider(n, 0, 1)
                s.changed.connect(lambda v, n=n: self._expr(n, v))
                self.a.addWidget(s)
        for n, s in self.sliders.items():
            s.set(m.weights.get(n, 0))
        keys = {}
        for mesh in sorted({g.mesh for g in m.geoms if g.dpos}):
            for i, n in enumerate(m.morph_names(mesh)):
                keys[mesh, i] = n
        if list(self.morphs) != list(keys):
            self._wipe(self.b)
            self.morphs = {}
            for k, n in keys.items():
                s = self.morphs[k] = FloatSlider(n.split(".")[-1], 0, 1, width=170)
                s.changed.connect(lambda v, k=k: self._morph(k, v))
                self.b.addWidget(s)
            self._filter()
        for k, s in self.morphs.items():
            s.set(m.raw_morphs.get(k, 0))

    def _filter(self):
        t = self.filter.text().lower()
        for (mesh, i), s in self.morphs.items():
            s.setVisible(t in self.model.morph_names(mesh)[i].lower())

    def _expr(self, n, v):
        self.win.edit("expr" + n)
        self.model.weights[n] = v

    def _morph(self, k, v):
        self.win.edit(f"morph{k}")
        self.model.raw_morphs[k] = v

    def clear(self):
        self.win.edit()
        self.model.weights.clear()
        self.model.raw_morphs.clear()
        self.refresh()

    def register(self):
        name, ok = QInputDialog.getText(self, "表情の登録", "表情の名前 (既存の名前なら上書き)")
        if ok and name.strip():
            self.register_as(name.strip())

    def register_as(self, name):
        m = self.model
        self.win.edit()
        m.set_expression(name, m_binds(m))
        m.weights, m.raw_morphs = {name: 1.0}, {}
        self.refresh()

    def delete(self):
        name, ok = QInputDialog.getItem(self, "表情の削除", "削除する表情", list(self.sliders), 0, False)
        if ok:
            self.win.edit()
            self.model.delete_expression(name)
            self.refresh()


def m_binds(m):
    """現在の顔を [(mesh, index, weight)] で表す"""
    return [(mesh, int(i), float(min(1, w[i]))) for mesh in sorted({g.mesh for g in m.geoms})
            for w in [m.morph_weights(mesh)] for i in np.flatnonzero(w > 1e-4)]


class PosePanel(Panel):
    def __init__(self, win):
        super().__init__(win)
        self.lay.addWidget(QLabel("3D 画面の関節をクリックで選択、赤い四角をドラッグで回転 (Shift でひねり)", wordWrap=True))
        self.list = QListWidget()
        self.list.currentItemChanged.connect(self._select)
        self.lay.addWidget(self.list, 1)
        self.xyz = [FloatSlider(f"{a} 回転", -180, 180, step=1, decimals=1, width=50) for a in "XYZ"]
        for s in self.xyz:
            s.changed.connect(self._rotate)
            self.lay.addWidget(s)
        self.lay.addLayout(row(button("このボーンを戻す", self.reset_one), button("全身を戻す", self.reset_all),
                               button("腕を下ろす", self.arms_down)))
        self.lay.addLayout(row(button("ポーズを開く…", self.load), button("ポーズを保存…", self.save)))
        self.lay.addWidget(QLabel("ポーズは VRM には保存されません (T ポーズで保存する決まりのため)。"
                                  "JSON に保存すると make.py --pose で使えます。", wordWrap=True))

    def refresh(self):
        names = [b for b in BONES + FINGERS if b in self.model.human]
        if [self.list.item(i).data(Qt.UserRole) for i in range(self.list.count())] != names:
            self.list.blockSignals(True)
            self.list.clear()
            for b in names:
                it = QListWidgetItem(bone_label(b))
                it.setData(Qt.UserRole, b)
                self.list.addItem(it)
            self.list.blockSignals(False)
            self.list.setCurrentRow(0)
        self.sync()

    def current(self):
        it = self.list.currentItem()
        return it.data(Qt.UserRole) if it else None

    def select(self, b):
        for i in range(self.list.count()):
            if self.list.item(i).data(Qt.UserRole) == b:
                self.list.setCurrentRow(i)

    def _select(self):
        self.win.view.selected = self.current()
        self.sync()

    def sync(self):
        b = self.current()
        if b:
            for s, v in zip(self.xyz, q_euler(self.model.rel_q(self.model.human[b]))):
                s.set(v)
        self.win.view.update()

    def _rotate(self):
        self.win.stop_walk()
        b = self.current()
        self.win.edit("pose" + b)
        self.model.set_rel_q(self.model.human[b], euler_q(*[s.value() for s in self.xyz]))

    def reset_one(self):
        self.win.stop_walk()
        self.win.edit()
        self.model.set_rel_q(self.model.human[self.current()], (0, 0, 0, 1))
        self.sync()

    def reset_all(self):
        self.win.stop_walk()
        self.win.edit()
        self.model.reset_pose()
        self.sync()

    def arms_down(self):
        self.win.stop_walk()
        self.win.edit()
        for side, sg in (("right", 1), ("left", -1)):
            self.model.set_rel_q(self.model.human[side + "UpperArm"], (0, 0, 0, 1))
            self.win.stage.rotate(side + "UpperArm", "Y", 74 * sg)
        self.sync()

    def load(self):
        f, _ = QFileDialog.getOpenFileName(self, "ポーズを開く", "", "ポーズ (*.json)")
        if f:
            self.win.stop_walk()
            self.win.edit()
            self.model.load_pose(f)
            self.win.refresh()

    def save(self):
        self.win.stop_walk()
        f, _ = QFileDialog.getSaveFileName(self, "ポーズを保存", "pose.json", "ポーズ (*.json)")
        if f:
            self.model.save_pose(f)


class BodyPanel(Panel):
    def __init__(self, win):
        super().__init__(win)
        self.s = {}
        for p in BODY_PARTS:
            s = self.s[p] = FloatSlider(p, .5, 2, 1, width=50)
            s.changed.connect(lambda v, p=p: self._set(p, v))
            self.lay.addWidget(s)
        self.lay.addWidget(button("すべて 1.0 に戻す", self.reset))
        self.lay.addWidget(QLabel("足元の高さは自動で合わせます。保存時に頂点と骨へ焼き込むので、"
                                  "他のソフトでも同じ体型で開けます。", wordWrap=True))
        self.lay.addStretch(1)

    def refresh(self):
        for p, s in self.s.items():
            s.set(self.model.body.get(p, 1))

    def _set(self, p, v):
        self.win.stop_walk()
        self.win.edit("body" + p)
        self.model.set_body(p, v)
        self.win.reset_springs()

    def reset(self):
        self.win.stop_walk()
        self.win.edit()
        for p in BODY_PARTS:
            self.model.body.pop(p, None)
        self.model.set_body("全身", 1)
        self.refresh()
        self.win.reset_springs()


class MaterialPanel(Panel):
    def __init__(self, win):
        super().__init__(win)
        self.lay.addWidget(QLabel("チェックを外すと非表示 (保存すると、そのパーツの面は削除されます)", wordWrap=True))
        self.list = QListWidget()
        self.list.setMaximumHeight(190)
        self.list.currentRowChanged.connect(lambda _: self.sync())
        self.list.itemChanged.connect(self._visible)
        self.lay.addWidget(self.list)
        form = QFormLayout()
        self.colors = {}
        for k, label in (("color", "基本色"), ("shade_color", "陰の色"), ("outline_color", "輪郭線の色")):
            c = self.colors[k] = ColorButton()
            c.changed.connect(lambda v, k=k: self._set(k, v))
            form.addRow(label, c)
        self.nums = {"outline_width": (FloatSlider("輪郭線 mm", 0, 5), .001), "cutoff": (FloatSlider("透過しきい値", 0, 1), 1),
                     "shade_shift": (FloatSlider("陰の位置", -1, 1), 1), "toony": (FloatSlider("陰の硬さ", 0, 1), 1)}
        body = QWidget()
        bl = QVBoxLayout(body)
        bl.addLayout(form)
        for k, (s, unit) in self.nums.items():
            s.changed.connect(lambda v, k=k, u=unit: self._set(k, v * u))
            bl.addWidget(s)
        box = QGroupBox("テクスチャ")
        tl = QVBoxLayout(box)
        self.thumb = QLabel(alignment=Qt.AlignCenter)
        self.thumb.setMinimumHeight(170)
        tl.addWidget(self.thumb)
        self.hsv = [FloatSlider("色相", -180, 180, step=1, decimals=0), FloatSlider("彩度", 0, 3, 1),
                    FloatSlider("明度", 0, 3, 1)]
        for s in self.hsv:
            s.changed.connect(self._preview)
            tl.addWidget(s)
        self.both = QCheckBox("陰用テクスチャにも適用", checked=True)
        self.only = QCheckBox("このマテリアルだけに適用 (共用画像は複製)", checked=True)
        tl.addWidget(self.both)
        tl.addWidget(self.only)
        tl.addWidget(button("色調整を適用", self.apply_hsv))
        tl.addLayout(row(button("画像を差し替え…", self.replace), button("画像を書き出し…", self.export)))
        bl.addWidget(box)
        bl.addStretch(1)
        self.lay.addWidget(scroll(body), 1)
        self.small = None

    def refresh(self):
        m, r = self.model, max(0, self.list.currentRow())
        self.list.blockSignals(True)
        self.list.clear()
        for mt in m.materials:
            it = QListWidgetItem(mt.name.replace(" (Instance)", ""))
            it.setFlags(it.flags() | Qt.ItemIsUserCheckable)
            parts = self._parts(mt.index)
            it.setCheckState(Qt.Unchecked if parts and parts <= m.hidden else Qt.Checked)
            self.list.addItem(it)
        self.list.setCurrentRow(min(r, self.list.count() - 1))
        self.list.blockSignals(False)
        self.sync()

    def _parts(self, i):
        return {(p.mesh, p.index) for p in self.model.prims if p.material == i}

    def mat(self):
        r = self.list.currentRow()
        return self.model.materials[r] if 0 <= r < len(self.model.materials) else None

    def sync(self):
        mt = self.mat()
        if not mt:
            return
        for k, c in self.colors.items():
            c.set(getattr(mt, k))
        for k, (s, unit) in self.nums.items():
            s.set(getattr(mt, k) / unit)
            s.setEnabled(k == "cutoff" or mt.m0 is not None or mt.m1 is not None)
        for s, v in zip(self.hsv, (0, 1, 1)):
            s.set(v)
        self.small = None
        if mt.texture is not None:
            self.small = self.model.image(self.model.image_of(mt.texture))
            self.small.thumbnail((170, 170))
        self._preview()

    def _preview(self):
        if self.small:
            self.thumb.setPixmap(pixmap(adjust_hsv(self.small, *[s.value() for s in self.hsv])))
        else:
            self.thumb.setText("テクスチャなし")

    def _visible(self, it):
        self.win.edit()
        parts = self._parts(self.list.row(it))
        if it.checkState() == Qt.Checked:
            self.model.hidden -= parts
        else:
            self.model.hidden |= parts

    def _set(self, k, v):
        mt = self.mat()
        if mt:
            self.win.edit(f"mat{mt.index}{k}")
            setattr(mt, k, v)

    def _images(self):
        """編集対象の画像番号。基本テクスチャが先頭"""
        mt, m = self.mat(), self.model
        if not mt or mt.texture is None:
            return []
        out = [m.image_of(mt.texture)]
        if self.both.isChecked() and mt.shade_texture is not None:
            i = m.image_of(mt.shade_texture)
            # 1x1 などのダミー画像や共用の白画像には触らない
            if i not in out and min(m.image(i).size) > 8:
                out.append(i)
        return out

    def _own(self, images):
        return [self.mat().isolate(i) for i in images] if self.only.isChecked() else images

    def apply_hsv(self):
        images = self._images()
        if not images:
            return
        QGuiApplication.setOverrideCursor(Qt.WaitCursor)
        try:
            self.win.edit()
            for i in self._own(images):
                self.model.set_image(i, adjust_hsv(self.model.image(i), *[s.value() for s in self.hsv]))
        finally:
            QGuiApplication.restoreOverrideCursor()
        self.sync()

    def replace(self):
        images = self._images()
        f = images and QFileDialog.getOpenFileName(self, "差し替える画像", "", "画像 (*.png *.jpg *.jpeg *.webp *.bmp)")[0]
        if f:
            im = Image.open(f).convert("RGBA")
            self.win.edit()
            for i in self._own(images):
                self.model.set_image(i, im)
            self.sync()

    def export(self):
        images = self._images()
        f = images and QFileDialog.getSaveFileName(self, "画像を書き出し", self.mat().name + ".png", "PNG (*.png)")[0]
        if f:
            self.model.image(images[0]).save(f)


class PixelPanel(Panel):
    """scripts/make.py を、編集中の状態に対して実行する"""

    def __init__(self, win):
        super().__init__(win)
        self.variants = {"normal": QCheckBox("通常頭身", checked=True), "chibi": QCheckBox("ちび", checked=True)}
        self.sizes = {h: QCheckBox(f"{h}px", checked=True) for h in (48, 64, 96)}
        self.colors = QSpinBox(minimum=6, maximum=64, value=24)
        self.use_pose = QCheckBox("待機コマに今のポーズを使う")
        self.no_eyes = QCheckBox("目のドットを描かない (目を閉じた表情用)")
        self.out = QLineEdit(str(ROOT / "out"))
        form = QFormLayout()
        form.addRow("頭身", row(*self.variants.values()))
        form.addRow("身長", row(*self.sizes.values()))
        form.addRow("色数", self.colors)
        form.addRow(self.use_pose)
        form.addRow(self.no_eyes)
        form.addRow("出力先", row(self.out, button("…", self._browse)))
        self.lay.addLayout(form)
        self.run_b = button("ドット絵を書き出す", self.run)
        self.lay.addWidget(self.run_b)
        self.bar = QProgressBar()
        self.status = QLabel("表示中の体型・色・表情がそのまま反映されます (8方向 × 待機1+歩き8)", wordWrap=True)
        self.lay.addWidget(self.bar)
        self.lay.addWidget(self.status)
        self.sheet = QComboBox(currentIndexChanged=self._load_sheet)
        self.dir = QComboBox()
        self.dir.addItems([f"{d * 45}°" for d in range(8)] + ["8方向すべて"])
        self.dir.setCurrentIndex(8)
        self.lay.addLayout(row(self.sheet, self.dir))
        self.canvas = QLabel(alignment=Qt.AlignCenter)
        self.canvas.setMinimumHeight(260)
        self.canvas.setStyleSheet("background:#5a6e5a")
        self.lay.addWidget(self.canvas, 1)
        self.sheet_img, self.frame = None, 0
        self.timer = QTimer(self, interval=110, timeout=self._animate)
        self.timer.start()

    def _browse(self):
        d = QFileDialog.getExistingDirectory(self, "出力先", self.out.text())
        if d:
            self.out.setText(d)

    def run(self):
        v = [k for k, c in self.variants.items() if c.isChecked()]
        sizes = [h for h, c in self.sizes.items() if c.isChecked()]
        out = self.out.text().strip()
        if not v or not sizes or not out:
            self.status.setText("頭身・身長・出力先を指定してください")
            return
        m, st = self.model, self.win.stage
        self.win.stop_walk()
        keep, cam, light = [a.copy() for a in (m.t, m.q, m.s)], st.cam, st._light
        self.bar.setRange(0, len(v) * 72)
        self.run_b.setEnabled(False)
        self.status.setText("書き出し中…")
        start = time.perf_counter()
        QGuiApplication.setOverrideCursor(Qt.WaitCursor)
        try:
            pose = m.get_pose() if self.use_pose.isChecked() else None
            paths = load_script("make").make(st, out, v, pose, self._progress, sizes=sizes,
                                             colors=self.colors.value(), eyes=not self.no_eyes.isChecked())
        except Exception as e:
            traceback.print_exc()
            self.bar.setValue(0)
            self.status.setText(f"失敗しました: {e}")
            return
        finally:
            m.t[:], m.q[:], m.s[:] = keep
            m.pose_changed()
            st.cam, st._light = cam, light
            self.win.reset_springs()
            QGuiApplication.restoreOverrideCursor()
            self.run_b.setEnabled(True)
            self.win.view.update()
        self.status.setText(f"完了 ({time.perf_counter() - start:.1f} 秒): {out}")
        self.sheet.blockSignals(True)
        self.sheet.clear()
        for p in paths:
            self.sheet.addItem(Path(p).name, str(p))
        self.sheet.blockSignals(False)
        self._load_sheet()

    def _progress(self, n):
        if n % 8 == 0:
            self.bar.setValue(n)
            self.bar.repaint()  # イベントは処理しない (書き出し中に編集されるのを防ぐ)
            self.status.repaint()

    def _load_sheet(self):
        f = self.sheet.currentData()
        self.sheet_img = QPixmap(f) if f else None

    def _animate(self):
        s = self.sheet_img
        if not s or s.isNull() or not self.isVisible():
            return
        self.frame = self.frame % 8 + 1  # 1..8 が歩き
        c, d = s.height() // 8, self.dir.currentIndex()
        cols, rows, dirs = (4, 2, range(8)) if d == 8 else (1, 1, [d])
        pm = QPixmap(c * cols, c * rows)
        pm.fill(Qt.transparent)
        p = QPainter(pm)
        for k, q in enumerate(dirs):
            p.drawPixmap(k % cols * c, k // cols * c, s, self.frame * c, q * c, c, c)
        p.end()
        z = max(1, min(self.canvas.width() // pm.width(), self.canvas.height() // pm.height()))
        self.canvas.setPixmap(pm.scaled(pm.width() * z, pm.height() * z))


class Main(QMainWindow):
    def __init__(self):
        super().__init__()
        self.resize(1320, 860)
        self.setAcceptDrops(True)
        self.renderer = Renderer()
        self.stage = self.springs = self.save_path = self.walk = None
        self.undo_stack, self.redo_stack, self.last_edit, self.dirty = [], [], (None, 0), False
        self.view = Viewport()
        self.view.bone_selected.connect(lambda b: self.pose.select(b))
        self.view.bone_rotating.connect(lambda: (self.stop_walk(), self.edit("posedrag" + self.view.selected)))
        self.view.bone_rotated.connect(lambda: self.pose.sync())
        self.view.before_draw.connect(self._animate)
        self.tabs = QTabWidget()
        self.info, self.expr, self.pose = InfoPanel(self), ExpressionPanel(self), PosePanel(self)
        self.body, self.mat, self.pixel = BodyPanel(self), MaterialPanel(self), PixelPanel(self)
        self.panels = {"表情": self.expr, "ポーズ": self.pose, "体型": self.body, "色・質感": self.mat,
                       "ドット絵": self.pixel, "情報": self.info}
        for n, p in self.panels.items():
            self.tabs.addTab(scroll(p) if p is self.info else p, n)
        self.tabs.currentChanged.connect(self._tab)
        self.tabs.setEnabled(False)
        split = QSplitter()
        split.addWidget(self.view)
        split.addWidget(self.tabs)
        split.setStretchFactor(0, 1)
        split.setSizes([820, 500])
        self.tabs.setMinimumWidth(430)
        self.setCentralWidget(split)
        self._actions()
        self._title()

    def _action(self, menu, text, slot, key=None, check=None, bar=False):
        a = QAction(text, self)
        if key:
            a.setShortcut(QKeySequence(key))
        if check is not None:
            a.setCheckable(True)
            a.setChecked(check)
            a.toggled.connect(slot)
        else:
            a.triggered.connect(lambda: slot())
        menu.addAction(a)
        if bar:
            self.bar.addAction(a)
        return a

    def _actions(self):
        self.bar = self.addToolBar("ツール")
        self.bar.setMovable(False)
        f, e, v = (self.menuBar().addMenu(t) for t in ("ファイル", "編集", "表示"))
        self._action(f, "開く…", self.open_dialog, "Ctrl+O", bar=True)
        self.a_save = self._action(f, "保存", self.save, "Ctrl+S", bar=True)
        self.a_saveas = self._action(f, "名前を付けて保存…", self.save_as, "Ctrl+Shift+S")
        self.a_png = self._action(f, "画面を PNG で保存…", self.screenshot, "Ctrl+P")
        self._action(e, "元に戻す", self.undo, "Ctrl+Z", bar=True)
        self._action(e, "やり直し", self.redo, "Ctrl+Y", bar=True)
        self.bar.addSeparator()
        g = QActionGroup(self)
        for text, s in (("MToon 表示", "mtoon"), ("ドット絵用の陰影", "sprite"), ("テクスチャのみ", "texture")):
            g.addAction(self._action(v, text, lambda on, s=s: on and self._view("style_name", s), check=s == "mtoon", bar=True))
        self.bar.addSeparator()
        v.addSeparator()
        self._action(v, "輪郭線", lambda on: self._view("outline", on), check=True)
        self._action(v, "床グリッド", lambda on: self._view("grid", on), check=True)
        self._action(v, "平行投影", lambda on: self._view("ortho", on), "5", check=False, bar=True)
        self.a_walk = self._action(v, "歩行プレビュー", self._walk, check=False, bar=True)
        self.a_spring = self._action(v, "揺れもの", self._spring, check=False, bar=True)
        v.addSeparator()
        for text, az, key in (("正面", 0, "1"), ("斜め 45°", 45, "2"), ("横", 90, "3"), ("後ろ", 180, "4")):
            self._action(v, text, lambda az=az: self.view.set_view(az), key)
        self._action(v, "全身を表示", lambda: self.view.home(), "Home")
        for a in (self.a_save, self.a_saveas, self.a_png, self.a_walk, self.a_spring):
            a.setEnabled(False)

    def _view(self, k, v):
        setattr(self.view, k, v)
        self.view.update()

    def _tab(self, _=0):
        self.view.edit_bones = self.stage is not None and self.tabs.currentWidget() is self.pose
        self.view.update()

    def _title(self):
        n = Path(self.save_path or self.stage.model.path).name if self.stage else ""
        self.setWindowTitle(("* " if self.dirty else "") + (n + " - " if n else "") + "VRMViewer")

    # --- 履歴 -------------------------------------------------------------
    def _snapshot(self):
        s = self.stage.model.snapshot()
        if self.walk:  # 歩行プレビュー中の姿勢は履歴に入れない
            s["arrays"][:3] = [a.copy() for a in self.walk["pose"]]
        return s

    def edit(self, key=None):
        """変更の直前に呼ぶ。同じ key の連続操作 (スライダー) は 1 回にまとめる"""
        now = time.monotonic()
        if key is None or key != self.last_edit[0] or now - self.last_edit[1] > 1:
            self.undo_stack = self.undo_stack[-49:] + [self._snapshot()]
        self.last_edit = key, now
        self.redo_stack.clear()
        self.dirty = True
        self._title()
        self.view.update()

    def _travel(self, a, b):
        if a:
            self.stop_walk()
            b.append(self._snapshot())
            self.stage.model.restore(a.pop())
            self.last_edit, self.dirty = (None, 0), True
            self.reset_springs()
            self.refresh()
            self._title()

    def undo(self):
        self._travel(self.undo_stack, self.redo_stack)

    def redo(self):
        self._travel(self.redo_stack, self.undo_stack)

    def refresh(self):
        for p in self.panels.values():
            p.refresh()
        self.view.update()

    # --- アニメーション ---------------------------------------------------
    def _walk(self, on):
        m = self.stage.model
        if on:
            shoot = load_script("shoot")
            self.walk = {"pose": [a.copy() for a in (m.t, m.q, m.s)], "t": 0.0, "fn": shoot.pose}
        elif self.walk:
            m.t[:], m.q[:], m.s[:] = self.walk["pose"]
            m.pose_changed()
            self.walk = None
            self.reset_springs()
        self._animating()

    def stop_walk(self):
        self.a_walk.setChecked(False)

    def _spring(self, on):
        if on:
            self.springs = Springs(self.stage.model)
        elif self.springs:
            self.springs.reset()
            self.springs = None
        self._animating()

    def reset_springs(self):
        if self.springs:
            self.springs = Springs(self.stage.model)

    def _animating(self):
        self.view.animating = bool(self.walk or self.springs)
        self.view.update()

    def _animate(self, dt):
        if self.walk:
            self.walk["t"] += dt
            self.walk["fn"](self.stage, 1, self.walk["t"] * 2 * math.pi / .9)
        if self.springs:
            self.springs.step(dt)

    # --- ファイル ---------------------------------------------------------
    def confirm(self):
        """未保存の変更を捨ててよいか"""
        if not self.dirty:
            return True
        r = QMessageBox.question(self, "未保存の変更", "変更を保存しますか?",
                                 QMessageBox.Save | QMessageBox.Discard | QMessageBox.Cancel)
        return self.save() if r == QMessageBox.Save else r == QMessageBox.Discard

    def open_dialog(self):
        f, _ = QFileDialog.getOpenFileName(self, "VRM を開く", str(ROOT), "VRM (*.vrm *.glb)")
        if f:
            self.open(f)

    def open(self, path):
        if not self.confirm():
            return
        try:
            model = Model(path)
        except Exception as e:
            QMessageBox.critical(self, "開けませんでした", f"{path}\n\n{e}")
            return
        if self.stage:
            self.stop_walk()
            self.a_spring.setChecked(False)
        self.stage = self.view.stage = Stage(model, self.renderer)
        self.save_path, self.dirty = None, False
        self.undo_stack, self.redo_stack, self.last_edit = [], [], (None, 0)
        self.pixel.out.setText(str(ROOT / "out" / Path(path).stem))
        self.tabs.setEnabled(True)
        for a in (self.a_save, self.a_saveas, self.a_png, self.a_walk, self.a_spring):
            a.setEnabled(True)
        self.refresh()
        self._tab()
        self.view.home()
        self._title()

    def save(self):
        # 開いた元ファイルは初回は上書きせず、別名を尋ねる
        return self._write(self.save_path) if self.save_path else self.save_as()

    def save_as(self):
        p = Path(self.stage.model.path)
        f, _ = QFileDialog.getSaveFileName(self, "VRM を保存", str(p.with_name(p.stem + "_edited.vrm")), "VRM (*.vrm)")
        return self._write(f) if f else False

    def _write(self, path):
        try:
            self.stage.model.save(path)
        except Exception as e:
            QMessageBox.critical(self, "保存できませんでした", str(e))
            return False
        self.save_path, self.dirty = path, False
        self._title()
        self.statusBar().showMessage(f"保存しました: {path}", 5000)
        return True

    def screenshot(self):
        f, _ = QFileDialog.getSaveFileName(self, "画面を保存 (背景は透明)", "capture.png", "PNG (*.png)")
        if f:
            v = self.view
            v.apply_camera()
            self.stage.save_png(f, v.width() * 2, v.height() * 2, style=v.style_name, outline=v.outline)

    def dragEnterEvent(self, e):
        if e.mimeData().hasUrls():
            e.acceptProposedAction()

    def dropEvent(self, e):
        f = e.mimeData().urls()[0].toLocalFile()
        QTimer.singleShot(0, lambda: self.open(f))

    def closeEvent(self, e):
        if self.confirm():
            e.accept()
        else:
            e.ignore()


def main():
    app = QApplication(sys.argv)
    win = Main()

    def hook(t, v, tb):  # 予期しない例外で黙って止まらないように
        traceback.print_exception(t, v, tb)
        QMessageBox.critical(win, "エラー", "".join(traceback.format_exception_only(t, v)))

    sys.excepthook = hook
    win.show()
    if len(sys.argv) > 1:
        win.open(sys.argv[1])
    sys.exit(app.exec())
