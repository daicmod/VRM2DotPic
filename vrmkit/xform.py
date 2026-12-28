"""行列・クォータニオン (x,y,z,w) の小道具"""
import math

import numpy as np


def qmul(a, b):
    ax, ay, az, aw = a
    bx, by, bz, bw = b
    return np.array([aw * bx + ax * bw + ay * bz - az * by, aw * by - ax * bz + ay * bw + az * bx,
                     aw * bz + ax * by - ay * bx + az * bw, aw * bw - ax * bx - ay * by - az * bz])


def qinv(q):
    return np.array([-q[0], -q[1], -q[2], q[3]])


def qnorm(q):
    q = np.asarray(q, float)
    n = np.linalg.norm(q)
    return q / n if n > 1e-12 else np.array([0, 0, 0, 1.0])


def qrot(q, v):
    u = np.asarray(q[:3])
    t = 2 * cross(u, v)
    return np.asarray(v) + q[3] * t + cross(u, t)


def cross(a, b):  # np.cross は小さな配列では遅い
    return np.array([a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]])


def qaxis(axis, rad):
    axis = np.asarray(axis, float)
    axis = axis / np.linalg.norm(axis)
    return np.array([*(axis * math.sin(rad / 2)), math.cos(rad / 2)])


def qfromto(a, b):
    """単位ベクトル a を b へ向ける最短回転"""
    d = float(np.dot(a, b))
    if d < -0.999999:
        side = cross(a, (1, 0, 0) if abs(a[0]) < .9 else (0, 1, 0))
        return qaxis(side, math.pi)
    return qnorm([*cross(a, b), 1 + d])


def qmat(q):
    x, y, z, w = q
    return np.array([[1 - 2 * (y * y + z * z), 2 * (x * y - z * w), 2 * (x * z + y * w)],
                     [2 * (x * y + z * w), 1 - 2 * (x * x + z * z), 2 * (y * z - x * w)],
                     [2 * (x * z - y * w), 2 * (y * z + x * w), 1 - 2 * (x * x + y * y)]])


def matq(m):
    """回転行列(スケールが混じっていてもよい) -> クォータニオン"""
    m = np.asarray(m, float)[:3, :3]
    m = m / np.linalg.norm(m, axis=0)
    t = m[0, 0] + m[1, 1] + m[2, 2]
    if t > 0:
        s = math.sqrt(t + 1) * 2
        q = [(m[2, 1] - m[1, 2]) / s, (m[0, 2] - m[2, 0]) / s, (m[1, 0] - m[0, 1]) / s, s / 4]
    else:
        i = int(np.argmax(np.diag(m)))
        j, k = (i + 1) % 3, (i + 2) % 3
        s = math.sqrt(max(0, 1 + m[i, i] - m[j, j] - m[k, k])) * 2
        q = [0, 0, 0, (m[k, j] - m[j, k]) / s]
        q[i], q[j], q[k] = s / 4, (m[j, i] + m[i, j]) / s, (m[k, i] + m[i, k]) / s
    return qnorm(q)


def euler_q(x, y, z):
    """度数のオイラー角 (Z*Y*X の順に適用)"""
    r = np.radians([x, y, z])
    return qmul(qaxis((0, 0, 1), r[2]), qmul(qaxis((0, 1, 0), r[1]), qaxis((1, 0, 0), r[0])))


def q_euler(q):
    m = qmat(q)
    y = math.asin(max(-1, min(1, -m[2, 0])))
    if abs(m[2, 0]) < 0.99999:
        x, z = math.atan2(m[2, 1], m[2, 2]), math.atan2(m[1, 0], m[0, 0])
    else:
        x, z = 0.0, math.atan2(-m[0, 1], m[1, 1])
    return [math.degrees(v) for v in (x, y, z)]


def trs(t, q, s):
    m = np.eye(4)
    m[:3, :3] = qmat(q) * np.asarray(s)
    m[:3, 3] = t
    return m


def linear(c):
    c = np.asarray(c, float)
    return np.where(c <= .04045, c / 12.92, ((np.maximum(c, 0) + .055) / 1.055) ** 2.4)


def srgb(c):
    c = np.asarray(c, float)
    return np.where(c <= .0031308, c * 12.92, 1.055 * np.maximum(c, 1e-9) ** (1 / 2.4) - .055)
