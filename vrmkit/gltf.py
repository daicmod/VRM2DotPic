"""GLB コンテナの読み書き。未知の拡張もそのまま保持する。"""
import json
import os
import struct

import numpy as np

DTYPES = {5120: np.int8, 5121: np.uint8, 5122: np.int16, 5123: np.uint16, 5125: np.uint32, 5126: np.float32}
WIDTH = {"SCALAR": 1, "VEC2": 2, "VEC3": 3, "VEC4": 4, "MAT2": 4, "MAT3": 9, "MAT4": 16}


class VrmError(Exception):
    """利用者にそのまま見せられる読み書きエラー"""


class Glb:
    """json と bufferView ごとのバイト列に分解した GLB"""

    def __init__(self, js, views):
        self.json, self.views = js, views

    @classmethod
    def load(cls, path):
        with open(path, "rb") as f:
            data = f.read()
        if len(data) < 20 or data[:4] != b"glTF":
            raise VrmError("GLB/VRM ファイルではありません")
        if struct.unpack_from("<I", data, 4)[0] != 2:
            raise VrmError("glTF 2.0 以外には対応していません")
        js, blob, at = None, b"", 12
        while at + 8 <= len(data):
            size, kind = struct.unpack_from("<II", data, at)
            chunk = data[at + 8:at + 8 + size]
            if len(chunk) != size:
                raise VrmError("ファイルが途中で切れています")
            if kind == 0x4E4F534A:
                js = json.loads(chunk)
            elif kind == 0x004E4942:
                blob = chunk
            at += 8 + size
        if js is None:
            raise VrmError("JSON チャンクがありません")
        bad = {"KHR_draco_mesh_compression", "EXT_meshopt_compression"} & set(js.get("extensionsRequired", []))
        if bad:
            raise VrmError("圧縮メッシュには対応していません: " + ", ".join(bad))
        if len(js.get("buffers", [])) > 1 or any("uri" in b for b in js.get("buffers", [])):
            raise VrmError("外部バッファを参照するファイルには対応していません")
        views = []
        for v in js.get("bufferViews", []):
            o = v.get("byteOffset", 0)
            views.append(blob[o:o + v["byteLength"]])
        return cls(js, views)

    def save(self, path):
        parts, at = [], 0
        for v, b in zip(self.json.get("bufferViews", []), self.views):
            v["buffer"], v["byteOffset"], v["byteLength"] = 0, at, len(b)
            pad = -len(b) % 4
            parts += [b, b"\0" * pad]
            at += len(b) + pad
        self.json["buffers"] = [{"byteLength": at}]
        js = json.dumps(self.json, ensure_ascii=False, separators=(",", ":")).encode()
        js += b" " * (-len(js) % 4)
        # 書き込み途中で失敗しても元ファイルを壊さないよう、別名に書いてから置き換える
        tmp = str(path) + ".tmp"
        with open(tmp, "wb") as f:
            f.write(struct.pack("<4sII", b"glTF", 2, 12 + 8 + len(js) + 8 + at))
            f.write(struct.pack("<II", len(js), 0x4E4F534A) + js)
            f.write(struct.pack("<II", at, 0x004E4942))
            for p in parts:
                f.write(p)
        os.replace(tmp, path)

    # --- accessor ---------------------------------------------------------
    def _raw(self, view, offset, ctype, width, count):
        dt = np.dtype(DTYPES[ctype])
        stride = self.json["bufferViews"][view].get("byteStride") or dt.itemsize * width
        a = np.ndarray((count, width), dt, self.views[view], offset, (stride, dt.itemsize))
        return a.copy()

    def read(self, index):
        """accessor を (count, width) 配列で返す。正規化整数は float にする"""
        a = self.json["accessors"][index]
        w, n, ct = WIDTH[a["type"]], a["count"], a["componentType"]
        if "bufferView" in a:
            out = self._raw(a["bufferView"], a.get("byteOffset", 0), ct, w, n)
        else:
            out = np.zeros((n, w), DTYPES[ct])
        if "sparse" in a:
            s = a["sparse"]
            i, v = s["indices"], s["values"]
            idx = self._raw(i["bufferView"], i.get("byteOffset", 0), i["componentType"], 1, s["count"])[:, 0]
            out[idx] = self._raw(v["bufferView"], v.get("byteOffset", 0), ct, w, s["count"])
        if a.get("normalized") and ct != 5126:
            out = np.maximum(out.astype(np.float32) / np.iinfo(DTYPES[ct]).max, -1)
        return out

    def add_view(self, data, **extra):
        self.json.setdefault("bufferViews", []).append({"buffer": 0, "byteLength": len(data), **extra})
        self.views.append(bytes(data))
        return len(self.views) - 1

    def write(self, index, array):
        """accessor の中身を float32 の新しいデータに差し替える"""
        a = self.json["accessors"][index]
        array = np.ascontiguousarray(array, np.float32).reshape(a["count"], WIDTH[a["type"]])
        old = a.get("bufferView")
        shared = "sparse" in a or old is None or any(
            b is not a and b.get("bufferView") == old for b in self.json["accessors"])
        if shared:
            a["bufferView"] = self.add_view(array.tobytes())
        else:
            self.views[old] = array.tobytes()
            self.json["bufferViews"][old].pop("byteStride", None)
        for k in ("sparse", "byteOffset", "normalized"):
            a.pop(k, None)
        a["componentType"] = 5126
        if "min" in a or "max" in a:
            a["min"], a["max"] = array.min(0).tolist(), array.max(0).tolist()
