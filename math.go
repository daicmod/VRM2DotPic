package main

import "math"

type vec3 [3]float64
type quat [4]float64    // x, y, z, w
type mat4 [4][4]float64 // 行優先

var ident = mat4{{1}, {0, 1}, {0, 0, 1}, {0, 0, 0, 1}}

func (a mat4) mul(b mat4) (r mat4) {
	for i := range r {
		for j := range r {
			r[i][j] = a[i][0]*b[0][j] + a[i][1]*b[1][j] + a[i][2]*b[2][j] + a[i][3]*b[3][j]
		}
	}
	return
}

func (m mat4) dir(v vec3) (r vec3) {
	for i := range r {
		r[i] = m[i][0]*v[0] + m[i][1]*v[1] + m[i][2]*v[2]
	}
	return
}

func (m mat4) point(v vec3) vec3 { return m.dir(v).add(vec3{m[0][3], m[1][3], m[2][3]}) }

// 左上 3x3 の転置を掛ける
func (m mat4) dirT(v vec3) (r vec3) {
	for i := range r {
		r[i] = m[0][i]*v[0] + m[1][i]*v[1] + m[2][i]*v[2]
	}
	return
}

// アフィン行列の逆行列
func (m mat4) inv() mat4 {
	a, b, c := m[0], m[1], m[2]
	d := a[0]*(b[1]*c[2]-b[2]*c[1]) - a[1]*(b[0]*c[2]-b[2]*c[0]) + a[2]*(b[0]*c[1]-b[1]*c[0])
	r := mat4{
		{(b[1]*c[2] - b[2]*c[1]) / d, (a[2]*c[1] - a[1]*c[2]) / d, (a[1]*b[2] - a[2]*b[1]) / d},
		{(b[2]*c[0] - b[0]*c[2]) / d, (a[0]*c[2] - a[2]*c[0]) / d, (a[2]*b[0] - a[0]*b[2]) / d},
		{(b[0]*c[1] - b[1]*c[0]) / d, (a[1]*c[0] - a[0]*c[1]) / d, (a[0]*b[1] - a[1]*b[0]) / d}, {0, 0, 0, 1}}
	t := r.dir(vec3{m[0][3], m[1][3], m[2][3]})
	r[0][3], r[1][3], r[2][3] = -t[0], -t[1], -t[2]
	return r
}

func (m mat4) f32() (r [16]float32) { // 列優先
	for i := range m {
		for j := range m {
			r[j*4+i] = float32(m[i][j])
		}
	}
	return
}

func (a vec3) add(b vec3) vec3        { return vec3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func (a vec3) scale(k float64) vec3   { return vec3{a[0] * k, a[1] * k, a[2] * k} }
func (a vec3) dot(b vec3) float64     { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a vec3) unit() vec3             { return a.scale(1 / math.Sqrt(a.dot(a))) }
func radians(d float64) float64       { return d * math.Pi / 180 }
func clamp(x, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, x)) }
func (a quat) inv() quat              { return quat{-a[0], -a[1], -a[2], a[3]} }
func trunc(x float64) int             { return int(x) }

func (a quat) mul(b quat) quat {
	return quat{a[3]*b[0] + a[0]*b[3] + a[1]*b[2] - a[2]*b[1], a[3]*b[1] - a[0]*b[2] + a[1]*b[3] + a[2]*b[0],
		a[3]*b[2] + a[0]*b[1] - a[1]*b[0] + a[2]*b[3], a[3]*b[3] - a[0]*b[0] - a[1]*b[1] - a[2]*b[2]}
}

func (a quat) unit() quat {
	n := math.Sqrt(a[0]*a[0] + a[1]*a[1] + a[2]*a[2] + a[3]*a[3])
	if n < 1e-12 {
		return quat{0, 0, 0, 1}
	}
	return quat{a[0] / n, a[1] / n, a[2] / n, a[3] / n}
}

func axisAngle(v vec3, rad float64) quat {
	v = v.unit().scale(math.Sin(rad / 2))
	return quat{v[0], v[1], v[2], math.Cos(rad / 2)}
}

func trs(t vec3, q quat, s vec3) mat4 {
	x, y, z, w := q[0], q[1], q[2], q[3]
	return mat4{
		{(1 - 2*(y*y+z*z)) * s[0], 2 * (x*y - z*w) * s[1], 2 * (x*z + y*w) * s[2], t[0]},
		{2 * (x*y + z*w) * s[0], (1 - 2*(x*x+z*z)) * s[1], 2 * (y*z - x*w) * s[2], t[1]},
		{2 * (x*z - y*w) * s[0], 2 * (y*z + x*w) * s[1], (1 - 2*(x*x+y*y)) * s[2], t[2]}, {0, 0, 0, 1}}
}

func toLinear(c float64) float64 {
	if c <= .04045 {
		return c / 12.92
	}
	return math.Pow((c+.055)/1.055, 2.4)
}

func toSRGB(c float64) float64 {
	if c <= .0031308 {
		return c * 12.92
	}
	return 1.055*math.Pow(c, 1/2.4) - .055
}

func (m mat4) det() float64 {
	return m[0][0]*(m[1][1]*m[2][2]-m[1][2]*m[2][1]) - m[0][1]*(m[1][0]*m[2][2]-m[1][2]*m[2][0]) + m[0][2]*(m[1][0]*m[2][1]-m[1][1]*m[2][0])
}

func (q quat) dir(v vec3) vec3 {
	u := vec3{q[0], q[1], q[2]}
	t := cross(u, v).scale(2)
	return v.add(t.scale(q[3])).add(cross(u, t))
}

func cross(a, b vec3) vec3 {
	return vec3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func (a vec3) sub(b vec3) vec3 { return a.add(b.scale(-1)) }
func (a vec3) len() float64    { return math.Sqrt(a.dot(a)) }

// 単位ベクトル a を b へ向ける最短回転
func fromTo(a, b vec3) quat {
	d := a.dot(b)
	if d < -.999999 {
		side := cross(a, vec3{1})
		if math.Abs(a[0]) > .9 {
			side = cross(a, vec3{0, 1})
		}
		return axisAngle(side, math.Pi)
	}
	c := cross(a, b)
	return quat{c[0], c[1], c[2], 1 + d}.unit()
}

// 度数のオイラー角 (X, Y, Z の順に適用)
func eulerQ(e vec3) quat {
	return axisAngle(vec3{0, 0, 1}, radians(e[2])).mul(axisAngle(vec3{0, 1}, radians(e[1]))).mul(axisAngle(vec3{1}, radians(e[0])))
}

func (q quat) euler() (e vec3) {
	m := trs(vec3{}, q, vec3{1, 1, 1})
	e[1] = math.Asin(clamp(-m[2][0], -1, 1))
	if math.Abs(m[2][0]) < .99999 {
		e[0], e[2] = math.Atan2(m[2][1], m[2][2]), math.Atan2(m[1][0], m[0][0])
	} else {
		e[2] = math.Atan2(-m[0][1], m[1][1])
	}
	return e.scale(180 / math.Pi)
}

// 射影込みで変換する
func (m mat4) project(v vec3) (r vec3) {
	w := m[3][0]*v[0] + m[3][1]*v[1] + m[3][2]*v[2] + m[3][3]
	return m.point(v).scale(1 / w)
}
