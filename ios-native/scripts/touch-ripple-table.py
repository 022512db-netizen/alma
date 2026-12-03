#!/usr/bin/env python3
# Writes ios-native/Alma/Design/TouchRippleTable.bin and
# android-native/app/src/main/res/raw/touch_ripple_table.bin (the same bytes);
# needs numpy and scipy. Keep its constants in step with TouchRipples.Table
# (TouchRipple.swift) and TouchRipple.kt / TouchRipple.metal.
# The slope of the water after a fingertip's touch, exact linear theory:
# h(r,t) = ∫ H0(k) J0(kr) cos(ω t) e^{-2νk²t} k dk, ω² = g k + s k³ (capillary-gravity),
# H0 = Gaussian dent of radius a. Units: pt, s; physical water at 1 cm = 63 pt,
# slowed by tau. Stored: S = AMP·∂h/∂r, companded q = sign·sqrt(|S|/CLIP), int8+128.
import numpy as np
from scipy.special import j1
tau=0.16; a=6.0; AMP=40.0; CLIP=2.0
g=981*63*tau**2; s=73*63**3*tau**2; nu=0.01*63**2*tau
W, R = 768, 480.0; dr = R / W
H, FPS = 288, 240.0
K, dk = 1.6, 0.002
k = np.arange(1, int(K/dk)+1) * dk
H0 = -(a*a/2) * np.exp(-(k*a)**2/4)
w = np.sqrt(g*k + s*k**3)
r = (np.arange(W) + 0.0) * dr
J1 = j1(np.outer(r, k)) * k           # W x Nk
def ss(e0, e1, x):
    t = np.clip((x-e0)/(e1-e0), 0, 1); return t*t*(3-2*t)
out = np.zeros((H, W), np.uint8)
mx = []
for row in range(H):
    t = row / FPS
    spec = H0 * np.cos(w*t) * np.exp(-2*nu*k*k*t) * k * dk
    S = -(J1 @ spec) * AMP
    S *= (1 - ss(0.8, 1.2, t)) * (1 - ss(0.82*R, R, r))
    S = np.clip(S, -CLIP, CLIP)
    q = np.sign(S) * np.sqrt(np.abs(S) / CLIP)
    out[row] = np.clip(np.round(q * 127) + 128, 1, 255).astype(np.uint8)
    mx.append(abs(S).max())
import os
root = os.path.join(os.path.dirname(os.path.abspath(__file__)), '..', '..')
for dst in ('ios-native/Alma/Design/TouchRippleTable.bin', 'android-native/app/src/main/res/raw/touch_ripple_table.bin'):
    out.tofile(os.path.join(root, dst))
print(out.shape, out.nbytes, 'max per 0.1s', [round(mx[i],3) for i in range(0,H,24)])
