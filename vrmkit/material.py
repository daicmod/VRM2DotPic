"""MToon マテリアルの読み書き (VRM 0.x / 1.0 の差をここで吸収する)。色は sRGB 0..1 で扱う"""
from .xform import linear, srgb


class Material:
    def __init__(self, model, index):
        self.model, self.index = model, index

    @property
    def j(self):
        return self.model.json["materials"][self.index]

    @property
    def name(self):
        return self.j.get("name", f"material{self.index}")

    @property
    def m0(self):
        """0.x の materialProperties。MToon でなければ None"""
        p = None if self.model.v1 else self.model.vrm.get("materialProperties", [])
        if p and self.index < len(p) and p[self.index].get("shader") == "VRM/MToon":
            return p[self.index]

    @property
    def m1(self):
        return self.j.get("extensions", {}).get("VRMC_materials_mtoon") if self.model.v1 else None

    def _vec(self, key, default):
        return self.m0.get("vectorProperties", {}).get(key, default)

    def _num(self, key, default):
        return self.m0.get("floatProperties", {}).get(key, default)

    # --- 色 ---------------------------------------------------------------
    @property
    def color(self):
        if self.m0:
            return tuple(self._vec("_Color", [1, 1, 1, 1]))
        c = self.j.get("pbrMetallicRoughness", {}).get("baseColorFactor", [1, 1, 1, 1])
        return (*srgb(c[:3]).tolist(), c[3])

    @color.setter
    def color(self, c):
        a = c[3] if len(c) > 3 else self.color[3]
        self.j.setdefault("pbrMetallicRoughness", {})["baseColorFactor"] = [*linear(c[:3]).tolist(), a]
        if self.m0:
            self.m0.setdefault("vectorProperties", {})["_Color"] = [*map(float, c[:3]), a]

    @property
    def shade_color(self):
        if self.m0:
            return tuple(self._vec("_ShadeColor", [1, 1, 1, 1])[:3])
        if self.m1 is not None:
            return tuple(srgb(self.m1.get("shadeColorFactor", [1, 1, 1])).tolist())
        return self.color[:3]

    @shade_color.setter
    def shade_color(self, c):
        if self.m0:
            self.m0.setdefault("vectorProperties", {})["_ShadeColor"] = [*map(float, c[:3]), 1]
        elif self.m1 is not None:
            self.m1["shadeColorFactor"] = linear(c[:3]).tolist()

    @property
    def emissive(self):
        """リニア値。0.x の VRoid は黒テクスチャに白を掛けるため、テクスチャと対で使うこと"""
        e = self.j.get("emissiveFactor", [0, 0, 0])
        k = self.j.get("extensions", {}).get("KHR_materials_emissive_strength", {}).get("emissiveStrength", 1)
        return tuple(x * k for x in e)

    # --- 陰影 -------------------------------------------------------------
    @property
    def shade_range(self):
        """N・L がこの範囲で陰->明に変わる"""
        if self.m0:
            lo = self._num("_ShadeShift", 0)
            return lo, 1 + (lo - 1) * self._num("_ShadeToony", .9)
        if self.m1 is not None:
            s, t = self.m1.get("shadingShiftFactor", 0), self.m1.get("shadingToonyFactor", .9)
            return -1 + t - s, 1 - t - s
        return -.5, .5

    @property
    def shade_shift(self):
        if self.m0:
            return self._num("_ShadeShift", 0)
        return self.m1.get("shadingShiftFactor", 0) if self.m1 is not None else 0

    @shade_shift.setter
    def shade_shift(self, v):
        if self.m0:
            self.m0["floatProperties"]["_ShadeShift"] = v
        elif self.m1 is not None:
            self.m1["shadingShiftFactor"] = v

    @property
    def toony(self):
        if self.m0:
            return self._num("_ShadeToony", .9)
        return self.m1.get("shadingToonyFactor", .9) if self.m1 is not None else 0

    @toony.setter
    def toony(self, v):
        if self.m0:
            self.m0["floatProperties"]["_ShadeToony"] = v
        elif self.m1 is not None:
            self.m1["shadingToonyFactor"] = v

    # --- 輪郭線 (幅はメートル) -------------------------------------------
    @property
    def outline_width(self):
        if self.m0:
            return self._num("_OutlineWidth", 0) * .01 if self._num("_OutlineWidthMode", 0) else 0
        if self.m1 is not None and self.m1.get("outlineWidthMode", "none") != "none":
            return self.m1.get("outlineWidthFactor", 0)
        return 0

    @outline_width.setter
    def outline_width(self, w):
        if self.m0:
            f = self.m0["floatProperties"]
            f["_OutlineWidth"] = w * 100
            if w > 0 and not f.get("_OutlineWidthMode"):
                f["_OutlineWidthMode"] = 1
                self.m0.setdefault("keywordMap", {})["MTOON_OUTLINE_WIDTH_WORLD"] = True
        elif self.m1 is not None:
            self.m1["outlineWidthFactor"] = w
            if w > 0 and self.m1.get("outlineWidthMode", "none") == "none":
                self.m1["outlineWidthMode"] = "worldCoordinates"

    @property
    def outline_color(self):
        if self.m0:
            return tuple(self._vec("_OutlineColor", [0, 0, 0, 1])[:3])
        if self.m1 is not None:
            return tuple(srgb(self.m1.get("outlineColorFactor", [0, 0, 0])).tolist())
        return 0, 0, 0

    @outline_color.setter
    def outline_color(self, c):
        if self.m0:
            self.m0.setdefault("vectorProperties", {})["_OutlineColor"] = [*map(float, c[:3]), 1]
        elif self.m1 is not None:
            self.m1["outlineColorFactor"] = linear(c[:3]).tolist()

    # --- 透過 -------------------------------------------------------------
    @property
    def alpha_mode(self):
        return self.j.get("alphaMode", "OPAQUE")

    @property
    def cutoff(self):
        return self.j.get("alphaCutoff", .5)

    @cutoff.setter
    def cutoff(self, v):
        self.j["alphaCutoff"] = v
        if self.m0:
            self.m0["floatProperties"]["_Cutoff"] = v

    @property
    def double_sided(self):
        return self.j.get("doubleSided", False)

    @property
    def queue(self):
        if self.m0:
            return self.m0.get("renderQueue", 2000)
        return self.m1.get("renderQueueOffsetNumber", 0) if self.m1 is not None else 0

    # --- テクスチャ (texture 番号) ---------------------------------------
    @property
    def texture(self):
        return self.j.get("pbrMetallicRoughness", {}).get("baseColorTexture", {}).get("index")

    @property
    def shade_texture(self):
        if self.m0:
            return self.m0.get("textureProperties", {}).get("_ShadeTexture")
        return self.m1.get("shadeMultiplyTexture", {}).get("index") if self.m1 is not None else self.texture

    def isolate(self, image):
        """image を他のマテリアルと共用しないよう複製して付け替え、新しい画像番号を返す"""
        m = self.model
        users = {i for o in m.materials for t in (o.texture, o.shade_texture) if t is not None and o is not self
                 for i in [m.image_of(t)]}
        if image not in users:
            return image
        js = m.json
        new = len(js["images"])
        js["images"].append({"name": f"{self.name}_{new}", "mimeType": js["images"][image].get("mimeType", "image/png"),
                             "bufferView": m.glb.add_view(m.image_bytes(image))})
        shade = self.shade_texture
        for old, is_shade in ((self.texture, False), (shade, True)):
            if old is None or m.image_of(old) != image:
                continue
            tex = {k: v for k, v in js["textures"][old].items() if k == "sampler"}
            js["textures"].append({**tex, "source": new})
            t = len(js["textures"]) - 1
            if not is_shade:
                self.j["pbrMetallicRoughness"]["baseColorTexture"]["index"] = t
                if self.m0:
                    self.m0["textureProperties"]["_MainTex"] = t
            elif self.m0:
                self.m0["textureProperties"]["_ShadeTexture"] = t
            elif self.m1 is not None:
                self.m1["shadeMultiplyTexture"]["index"] = t
        return new

    @property
    def emissive_texture(self):
        return self.j.get("emissiveTexture", {}).get("index")

    @property
    def uv(self):
        """(offset x, y, scale x, y)"""
        t = self.j.get("pbrMetallicRoughness", {}).get("baseColorTexture", {}).get("extensions", {})
        t = t.get("KHR_texture_transform", {})
        return (*t.get("offset", (0, 0)), *t.get("scale", (1, 1)))
