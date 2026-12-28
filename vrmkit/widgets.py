"""GUI の部品: 数値スライダー、色ボタン、3D ビュー"""
import math
import time

import numpy as np
from PySide6.QtCore import QPointF, Qt, QTimer, Signal
from PySide6.QtGui import QColor, QImage, QPainter, QPen
from PySide6.QtWidgets import (QAbstractSpinBox, QColorDialog, QDoubleSpinBox, QHBoxLayout, QLabel, QPushButton,
                               QSizePolicy, QSlider, QWidget)

from .model import BONES
from .xform import qaxis


class FloatSlider(QWidget):
    changed = Signal(float)

    def __init__(self, label, lo, hi, value=0.0, step=.01, decimals=2, width=92):
        super().__init__()
        self.step = step
        self.slider = QSlider(Qt.Horizontal, minimum=round(lo / step), maximum=round(hi / step))
        self.spin = QDoubleSpinBox(minimum=lo, maximum=hi, singleStep=step, decimals=decimals)
        self.spin.setButtonSymbols(QAbstractSpinBox.NoButtons)
        self.spin.setFixedWidth(64)
        lab = QLabel(label)
        lab.setFixedWidth(width)
        lab.setToolTip(label)
        lay = QHBoxLayout(self)
        lay.setContentsMargins(0, 0, 0, 0)
        for w in (lab, self.slider, self.spin):
            lay.addWidget(w)
        self.set(value)
        self.slider.valueChanged.connect(lambda v: self.spin.setValue(v * self.step))
        self.spin.valueChanged.connect(self._spin)

    def _spin(self, v):
        self.slider.blockSignals(True)
        self.slider.setValue(round(v / self.step))
        self.slider.blockSignals(False)
        self.changed.emit(v)

    def value(self):
        return self.spin.value()

    def set(self, v):
        """通知を出さずに値だけ変える"""
        for w, x in ((self.spin, float(v)), (self.slider, round(v / self.step))):
            w.blockSignals(True)
            w.setValue(x)
            w.blockSignals(False)


class ColorButton(QPushButton):
    changed = Signal(tuple)

    def __init__(self):
        super().__init__()
        self.set((1, 1, 1))
        self.clicked.connect(self._pick)

    def set(self, c):
        self.color = QColor.fromRgbF(*[min(1, max(0, float(x))) for x in c[:3]])
        fg = "#000" if self.color.lightnessF() > .5 else "#fff"
        self.setText(self.color.name())
        self.setStyleSheet(f"background:{self.color.name()};color:{fg}")

    def _pick(self):
        c = QColorDialog.getColor(self.color, self, "色を選択")
        if c.isValid():
            rgb = c.redF(), c.greenF(), c.blueF()
            self.set(rgb)
            self.changed.emit(rgb)


class Viewport(QWidget):
    """左ドラッグ: 回転 / 右・中ドラッグ: 移動 / ホイール: 拡大。ポーズ編集中は関節の選択と回転"""
    bone_selected = Signal(str)
    bone_rotating = Signal()   # 回転を加える直前
    bone_rotated = Signal()
    before_draw = Signal(float)

    def __init__(self):
        super().__init__()
        self.setMinimumSize(360, 360)
        self.setSizePolicy(QSizePolicy.Expanding, QSizePolicy.Expanding)
        self.setMouseTracking(True)
        self.stage = None
        self.style_name, self.outline, self.grid, self.ortho = "mtoon", True, True, False
        self.edit_bones, self.selected, self.animating = False, None, False
        self.drag = None
        self.last = time.perf_counter()
        self.home()
        self.timer = QTimer(self, interval=16, timeout=self._tick)
        self.timer.start()

    def home(self):
        self.az, self.elev, self.height_m, self.center = 0.0, 5.0, 2.0, np.array([0, 0, .8])
        if self.stage:
            v = self.stage.vertices()
            lo, hi = v[:, 2].min(), v[:, 2].max()
            self.height_m, self.center = float(hi - lo) * 1.2, np.array([0, 0, (lo + hi) / 2])
        self.update()

    def set_view(self, az, elev=5):
        self.az, self.elev = az, elev
        self.update()

    def _tick(self):
        now = time.perf_counter()
        dt, self.last = now - self.last, now
        if self.animating and self.stage and self.isVisible():
            self.before_draw.emit(dt)
            self.update()

    def apply_camera(self):
        self.stage.camera(self.az, self.height_m, self.center[2], self.elev, center=self.center[:2],
                          fov=0 if self.ortho else 25)

    # --- 描画 -------------------------------------------------------------
    def paintEvent(self, _):
        p = QPainter(self)
        if not self.stage:
            p.fillRect(self.rect(), QColor("#30333b"))
            p.setPen(QColor("#c8ccd4"))
            p.drawText(self.rect(), Qt.AlignCenter, "VRM ファイルをここにドロップ\nまたは「開く」(Ctrl+O)")
            return
        r = self.devicePixelRatioF()
        w, h = max(1, round(self.width() * r)), max(1, round(self.height() * r))
        self.apply_camera()
        a = self.stage.render(w, h, style=self.style_name, outline=self.outline, grid=self.grid,
                              background=(.19, .20, .23))
        im = QImage(a.data, w, h, w * 4, QImage.Format_RGBA8888)
        im.setDevicePixelRatio(r)
        p.drawImage(0, 0, im)
        if self.edit_bones:
            self._paint_bones(p)

    def _dots(self):
        names = [b for b in self.stage.model.human if b in BONES]
        q = self.stage.project([self.stage.pos(b) for b in names], self.width() / self.height())
        return dict(zip(names, q * (self.width(), self.height())))

    def _handle(self):
        """選択中のボーンの先端 (画面座標)"""
        if not self.selected:
            return None
        m, st = self.stage.model, self.stage
        i = m.human[self.selected]
        human = set(m.human.values())
        ch = next((c for c in m.children[i] if c in human), None)
        if ch is None:
            head = st.pos(i)
            d = np.array([0, 0, .15]) if self.selected == "head" else head - st.pos(m.parent[i])
            if self.selected == "head":
                d = st.world(i)[:3, :3] @ np.linalg.inv(self._rest_rot(i)) @ d
            tip = head + d / max(np.linalg.norm(d), 1e-6) * (.2 if self.selected == "head" else .1)
        else:
            tip = st.pos(ch)
        return st.project(tip, self.width() / self.height())[0] * (self.width(), self.height())

    def _rest_rot(self, i):
        from .xform import qmat, qmul
        m, q = self.stage.model, np.array([0, 0, 0, 1.0])
        while i >= 0:
            q = qmul(m.rest_q[i], q)
            i = m.parent[i]
        return self.stage.to_z[:3, :3] @ qmat(q)

    def _paint_bones(self, p):
        p.setRenderHint(QPainter.Antialiasing)
        dots, m = self._dots(), self.stage.model
        node = {m.human[b]: b for b in dots}
        p.setPen(QPen(QColor(120, 200, 255, 170), 1.5))
        for b, q in dots.items():
            i = m.parent[m.human[b]]
            while i >= 0 and i not in node:
                i = m.parent[i]
            if i >= 0:
                p.drawLine(QPointF(*dots[node[i]]), QPointF(*q))
        p.setPen(QPen(QColor("#10202c"), 1))
        for b, q in dots.items():
            p.setBrush(QColor("#ffb03a" if b == self.selected else "#78c8ff"))
            p.drawEllipse(QPointF(*q), 6 if b == self.selected else 4, 6 if b == self.selected else 4)
        h = self._handle()
        if h is not None:
            p.setPen(QPen(QColor("#ffb03a"), 2))
            p.drawLine(QPointF(*dots[self.selected]), QPointF(*h))
            p.setBrush(QColor("#ff5a3a"))
            p.drawRect(int(h[0]) - 5, int(h[1]) - 5, 10, 10)

    # --- マウス -----------------------------------------------------------
    def _pick(self, pos):
        d = {b: math.hypot(q[0] - pos[0], q[1] - pos[1]) for b, q in self._dots().items()}
        b = min(d, key=d.get)
        return b if d[b] < 11 else None

    def mousePressEvent(self, e):
        if not self.stage:
            return
        p = e.position().x(), e.position().y()
        kind = "orbit" if e.button() == Qt.LeftButton else "pan"
        if kind == "orbit" and self.edit_bones:
            h = self._handle()
            if h is not None and math.hypot(h[0] - p[0], h[1] - p[1]) < 11:
                kind = "bone"
            else:
                b = self._pick(p)
                if b:
                    self.bone_selected.emit(b)
                    return
        self.drag = [kind, p, p]

    def mouseMoveEvent(self, e):
        if not self.drag or not self.stage:
            return
        kind, start, last = self.drag
        p = e.position().x(), e.position().y()
        dx, dy = p[0] - last[0], p[1] - last[1]
        if kind == "bone" and self.drag[1] is not None and math.hypot(p[0] - start[0], p[1] - start[1]) < 3:
            return
        self.drag[2] = p
        if kind == "orbit":
            self.az = (self.az + dx * .5) % 360
            self.elev = max(-89, min(89, self.elev + dy * .5))
        elif kind == "pan":
            k, c = self.height_m / self.height(), self.stage.cam
            self.center = self.center - c["right"] * dx * k + c["up"] * dy * k
        else:
            self.drag[1] = None  # 動かし始めた = クリックではない
            st, i = self.stage, self.stage.model.human[self.selected]
            self.bone_rotating.emit()
            if e.modifiers() & Qt.ShiftModifier:  # ひねり
                h = st.model.world()
                ch = [c for c in st.model.children[i] if c in set(st.model.human.values())]
                axis = h[ch[0]][:3, 3] - h[i][:3, 3] if ch else st._dir((0, 0, 1))
                ang = math.radians(dx)
            else:
                j = self._dots()[self.selected]
                axis = st._dir(st.cam["back"])
                ang = -(math.atan2(p[1] - j[1], p[0] - j[0]) - math.atan2(last[1] - j[1], last[0] - j[0]))
            st.model.rotate_world(i, qaxis(axis, ang))
            self.bone_rotated.emit()
        self.update()

    def mouseReleaseEvent(self, e):
        if self.drag and self.drag[0] == "bone" and self.drag[1] is not None:
            b = self._pick(self.drag[1])
            if b:
                self.bone_selected.emit(b)
        self.drag = None

    def wheelEvent(self, e):
        self.height_m = max(.05, min(20, self.height_m * .9 ** (e.angleDelta().y() / 120)))
        self.update()
