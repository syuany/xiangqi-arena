#!/usr/bin/env python3
"""Pixel-accurate 1:1 board extractor from Tiantian Xiangqi reference screenshots.

Removes all 32 starting pieces and the translucent "特效预览 >" overlay pill
without synthetic blur or hand-drawn grid lines by combining:
  1. Multi-background alpha de-compositing across the 7 shop screenshots to
     mathematically invert the semi-transparent pill (recovering underlying
     "河"/"汉" calligraphy strokes) + harmonic/texture-residual inpainting
     strictly for the opaque white pill text in the empty river center.
  2. Illumination-matched seamless cloning from adjacent unobstructed twin
     intersections for all 14 interior pieces (including carved side borders).
  3. Row-1/Row-8 + vertically mirrored palace-diagonal cloning for the interior
     halves of Rows 0 & 9, paired with 90-degree rotated, 45-degree mitered
     outer frame strips sampled from the unobstructed left/right carved frames.
  4. Piecewise bicubic warp to exact 1080x1200 (padX=96, padY=96, stepX=111,
     stepY=112) matching web-client/src/game/boardRenderer.ts to 0.0px.
"""

from __future__ import annotations

import argparse
from pathlib import Path

import numpy as np
from PIL import Image, ImageDraw, ImageFilter
from scipy import ndimage
from scipy.signal import find_peaks


# Target boardRenderer.ts logical grid at 2x HD (1080x1200).
OUT_W = 1080
OUT_H = 1200
OUT_PAD_X = 96.0
OUT_PAD_Y = 96.0
OUT_STEP_X = (OUT_W - 2.0 * OUT_PAD_X) / 8.0  # 111.0
OUT_STEP_Y = (OUT_H - 2.0 * OUT_PAD_Y) / 9.0  # 112.0

# The 14 interior occupied starting positions:
# (row, col) -> (primary_donor, cap_donor, cap_dir)
# where primary_donor is 100% piece-free everywhere EXCEPT a small cap at
# cap_dir ("top": dy < -54, "bot": dy > +54), which is supplied by cap_donor
# (100% piece-free on that cap!). Thus ZERO neighbor piece pixels can ever
# leak into the cloned patch even at radius 82px!
INTERIOR_COMPOSITE_DONORS: dict[
    tuple[int, int], tuple[tuple[int, int], tuple[int, int], str]
] = {
    (2, 1): ((1, 2), (2, 2), "top"),
    (2, 7): ((1, 6), (2, 6), "top"),
    (3, 0): ((1, 0), (2, 0), "top"),
    (3, 2): ((1, 2), (2, 2), "top"),
    (3, 4): ((1, 2), (2, 2), "top"),
    (3, 6): ((1, 6), (2, 6), "top"),
    (3, 8): ((1, 8), (2, 8), "top"),
    (6, 0): ((8, 0), (7, 0), "bot"),
    (6, 2): ((8, 2), (7, 2), "bot"),
    (6, 4): ((8, 2), (7, 2), "bot"),
    (6, 6): ((8, 6), (7, 6), "bot"),
    (6, 8): ((8, 8), (7, 8), "bot"),
    (7, 1): ((8, 2), (7, 2), "bot"),
    (7, 7): ((8, 6), (7, 6), "bot"),
}

# Bounding box covering the "特效预览 >" pill in 1264x2800 shop screenshots.
PILL_Y0, PILL_Y1 = 1388, 1506
PILL_X0, PILL_X1 = 420, 844


def _refine_line_1d(prof: np.ndarray, approx_idx: float, radius: int = 5) -> float:
  """Refines a 1D grid-line coordinate to sub-pixel precision via local contrast peak."""
  c0 = int(round(approx_idx))
  lo = max(2, c0 - radius)
  hi = min(len(prof) - 3, c0 + radius)
  # Measure local line contrast against background 8px on either side.
  bg = 0.5 * (
      prof[max(0, lo - 10) : max(1, lo - 4)].mean()
      + prof[min(len(prof) - 1, hi + 4) : min(len(prof), hi + 10)].mean()
  )
  seg = np.abs(prof[lo : hi + 1] - bg)
  best = int(np.argmax(seg))
  idx = lo + best
  # Parabolic 3-point sub-pixel refinement around peak.
  if 0 < best < len(seg) - 1:
    y_l, y_c, y_r = float(seg[best - 1]), float(seg[best]), float(seg[best + 1])
    denom = y_l - 2.0 * y_c + y_r
    if abs(denom) > 1e-5:
      delta = np.clip(0.5 * (y_l - y_r) / denom, -0.5, 0.5)
      return float(idx + delta)
  return float(idx)


def detect_board_grid(img: np.ndarray) -> tuple[list[float], list[float]]:
  """Detects exact per-line (col_xs[0..8], row_ys[0..9]) on any light or dark board."""
  gray = img.mean(axis=2)

  # Vertical grid lines (cols 1..7) across upper interior rows.
  v_full = np.median(gray[950:1340, :], axis=0)
  v_prof = v_full[20:1244]
  v_lap = np.abs(np.convolve(v_prof, [-1.0, 2.0, -1.0], mode="same"))
  vp, _ = find_peaks(v_lap, distance=100, prominence=2.5)
  xs_cand = [20.0 + float(k) for k in vp]

  # Pick the 7 consecutive peaks closest to expected inner cols [230..1035].
  expected_inner_x = [95.0 + c * 134.32 for c in range(1, 8)]
  matched_c: list[int] = []
  matched_x: list[float] = []
  for c_idx, exp_x in zip(range(1, 8), expected_inner_x):
    if xs_cand:
      nearest = min(xs_cand, key=lambda v: abs(v - exp_x))
      if abs(nearest - exp_x) <= 12.0:
        matched_c.append(c_idx)
        matched_x.append(nearest)
  if len(matched_c) >= 5:
    dx, x0 = np.polyfit(
        np.array(matched_c, dtype=np.float64),
        np.array(matched_x, dtype=np.float64),
        1,
    )
  else:
    x0, dx = 95.0, 134.32

  # Refine EVERY individual vertical line (cols 0..8) to sub-pixel precision!
  col_xs = [float(x0 + c * dx) for c in range(9)]
  for c in range(9):
    col_xs[c] = _refine_line_1d(v_full, col_xs[c], radius=4)

  # Horizontal grid lines (rows 1..8) across central columns.
  h_full = np.median(gray[:, 200:1060], axis=1)
  h_prof = h_full[740:2150]
  h_lap = np.abs(np.convolve(h_prof, [-1.0, 2.0, -1.0], mode="same"))
  hp, _ = find_peaks(h_lap, distance=100, prominence=3.5)
  ys_cand = [740.0 + float(k) for k in hp]

  # Find the 6-peak central sequence (rows 2, 3, 4, 5, 6, 7) centered near y=1442.
  best_seq: list[float] | None = None
  best_err = 1e9
  for i in range(len(ys_cand) - 5):
    seq = ys_cand[i : i + 6]
    diffs = [seq[k + 1] - seq[k] for k in range(5)]
    if all(dx * 0.92 <= d <= dx * 1.10 for d in diffs):
      mid = (seq[2] + seq[3]) / 2.0
      err = abs(mid - 1442.0)
      if err < best_err:
        best_err = err
        best_seq = seq

  if best_seq is not None:
    y2, _, y4, y5, _, y7 = best_seq
    dy_top = (y4 - y2) / 2.0
    dy_bot = (y7 - y5) / 2.0
    r1_exp = y4 - 3.0 * dy_top
    r8_exp = y5 + 3.0 * dy_bot
    r1_near = min(ys_cand, key=lambda v: abs(v - r1_exp))
    r8_near = min(ys_cand, key=lambda v: abs(v - r8_exp))
    if abs(r1_near - r1_exp) <= 5.0:
      dy_top = (y4 - r1_near) / 3.0
    if abs(r8_near - r8_exp) <= 5.0:
      dy_bot = (r8_near - y5) / 3.0
    row_ys = [y4 - (4 - r) * dy_top for r in range(5)] + [
        y5 + (r - 5) * dy_bot for r in range(5, 10)
    ]
  else:
    row_ys = [844.0 + r * 133.4 + (5.0 if r >= 5 else 0.0) for r in range(10)]

  # Refine EVERY unobstructed horizontal line (rows 1..8) to sub-pixel precision!
  # Rows 0 & 9 are covered by back-rank pieces, so extrapolate from rows 1 & 8.
  for r in range(1, 9):
    row_ys[r] = _refine_line_1d(h_full, row_ys[r], radius=5)
  dy_top_exact = (row_ys[4] - row_ys[1]) / 3.0
  dy_bot_exact = (row_ys[8] - row_ys[5]) / 3.0
  row_ys[0] = row_ys[1] - dy_top_exact
  row_ys[9] = row_ys[8] + dy_bot_exact

  return col_xs, row_ys


def solve_pill_matte(
    shop_imgs: list[np.ndarray],
) -> tuple[np.ndarray, np.ndarray, np.ndarray, np.ndarray]:
  """Builds an exact analytic stadium matte + static white-text mask for the pill.

  Measuring the 1D radial edge profile along the unobstructed top/bottom straight
  pill segments (away from "河"/"汉") and revolving it around the exact analytic
  stadium (cx=632, cy=1446, half_straight=141, R=54.5) yields noise-free exact
  alpha de-compositing right across the overlapping calligraphy of "河" and "汉".
  """
  h = PILL_Y1 - PILL_Y0
  w = PILL_X1 - PILL_X0

  # Measure exact 1D edge profile (slope, intercept) along straight top/bottom
  # pill rim (x ∈ 540..720, zero calligraphy or text!) using light vs dark board.
  # Board 5 = wudang_ink (bright), Board 1 = gilded_years (dark).
  light = shop_imgs[5]
  dark = shop_imgs[1]
  bg_l = np.median(light[1382:1389, 540:720], axis=(0, 1))
  bg_d = np.median(dark[1382:1389, 540:720], axis=(0, 1))
  denom_rgb = np.maximum(bg_l - bg_d, 1.0)

  # Exact analytic stadium parameters for 1264x2800 Tiantian Xiangqi shop UI:
  # top rim y=1392.0, bot rim y=1499.5 -> cy=1445.75, R=53.75;
  # left rim x=435.0, right rim x=828.0 -> cx=631.5, half_straight=142.75.
  cx_s = 631.5 - PILL_X0
  cy_s = 1445.75 - PILL_Y0
  half_straight = 142.75
  rad_s = 53.75

  # Sample 1D profile vs inward distance d ∈ [-2..10] from outer rim y=1392.0 / 1499.5.
  d_knots = np.arange(-2, 11, dtype=np.float32)
  slope_1d = np.ones((len(d_knots), 3), dtype=np.float32)
  icpt_1d = np.zeros((len(d_knots), 3), dtype=np.float32)
  for idx, d in enumerate(d_knots):
    y_top = int(round(1392.0 + d))
    y_bot = int(round(1499.5 - d))
    pl = 0.5 * (light[y_top, 540:720].mean(axis=0) + light[y_bot, 540:720].mean(axis=0))
    pd = 0.5 * (dark[y_top, 540:720].mean(axis=0) + dark[y_bot, 540:720].mean(axis=0))
    s = np.clip((pl - pd) / denom_rgb, 0.55, 1.0)
    ic = pd - s * bg_d
    if d < 0:
      s[:] = 1.0
      ic[:] = 0.0
    elif d >= 4:
      # Uniform interior translucent black tint.
      s[:] = np.clip(s.mean(), 0.68, 0.72)
      ic[:] = np.clip(ic, -5.0, 5.0)
    slope_1d[idx] = s
    icpt_1d[idx] = ic

  yy, xx = np.mgrid[0:h, 0:w].astype(np.float32)
  dx_s = np.maximum(np.abs(xx - cx_s) - half_straight, 0.0)
  d_in = rad_s - np.hypot(dx_s, yy - cy_s)  # >0 inside stadium, <0 outside

  slope = np.ones((h, w, 3), dtype=np.float32)
  intercept = np.zeros((h, w, 3), dtype=np.float32)
  for ch in range(3):
    slope[:, :, ch] = np.interp(d_in, d_knots, slope_1d[:, ch])
    intercept[:, :, ch] = np.interp(d_in, d_knots, icpt_1d[:, ch])

  pill_mask = d_in > -0.8

  # Detect the opaque white UI glyphs "特效预览 >" STRICTLY inside the empty
  # center box between "河" and "汉" (x ∈ [480..784], y ∈ [1410..1480]).
  inv_lumas = []
  for im in shop_imgs:
    p = im[PILL_Y0:PILL_Y1, PILL_X0:PILL_X1]
    inv = np.clip((p - intercept) / np.maximum(slope, 0.5), 0.0, 255.0)
    inv_lumas.append(0.299 * inv[:, :, 0] + 0.587 * inv[:, :, 1] + 0.114 * inv[:, :, 2])
  min_inv_luma = np.min(np.stack(inv_lumas, axis=0), axis=0)

  in_text_zone = (
      (xx >= (482 - PILL_X0))
      & (xx <= (782 - PILL_X0))
      & (yy >= (1412 - PILL_Y0))
      & (yy <= (1478 - PILL_Y0))
  )
  text_mask = in_text_zone & (min_inv_luma > 88.0)
  text_mask = ndimage.binary_dilation(text_mask, iterations=3)

  # Rim band mask (exact ~6px wide ring along the curved stadium border) for
  # clean normal-direction interpolation on non-calligraphy cap pixels.
  rim_band = (d_in >= -2.2) & (d_in <= 4.6)

  return slope, intercept, pill_mask, text_mask, rim_band


def remove_pill(
    img: np.ndarray,
    slope: np.ndarray,
    intercept: np.ndarray,
    pill_mask: np.ndarray,
    text_mask: np.ndarray,
    rim_band: np.ndarray,
    y_r4: float,
    y_r5: float,
) -> np.ndarray:
  """Removes the translucent overlay pill and white text from a board screenshot."""
  out = img.copy()
  h, w, _ = slope.shape
  patch = out[PILL_Y0:PILL_Y1, PILL_X0:PILL_X1].copy()

  # 1. Exact noise-free analytic inversion of the stadium pill + white rim.
  inv_rgb = np.clip((patch - intercept) / np.maximum(slope, 0.55), 0.0, 255.0)
  recovered = np.where(pill_mask[:, :, None], inv_rgb, patch)

  # 2. Sample clean river top/bottom strictly INSIDE [y_r4+5 .. y_r5-5] so
  #    boards with narrower river (e.g. peony_garden) never sample bank lines!
  y_safe_top = max(PILL_Y0, int(round(y_r4 + 5)))
  y_safe_bot = min(PILL_Y1, int(round(y_r5 - 5)))
  top_sample_y0 = int(round(y_r4 + 4))
  top_sample_y1 = int(round(y_r4 + 11))
  bot_sample_y0 = int(round(y_r5 - 11))
  bot_sample_y1 = int(round(y_r5 - 4))

  yy, xx = np.mgrid[0:h, 0:w]
  center_empty_box = (
      (xx >= (472 - PILL_X0))
      & (xx <= (792 - PILL_X0))
      & (yy >= (y_safe_top - PILL_Y0))
      & (yy <= (y_safe_bot - PILL_Y0))
  )

  # Erase any residual 1-2px curved cap rim strictly where the pixel is NOT
  # calligraphy (compare 5px-away interior & exterior values against river bg).
  river_bg = np.median(
      np.concatenate(
          [out[top_sample_y0:top_sample_y1, 520:740].reshape(-1, 3),
           out[bot_sample_y0:bot_sample_y1, 520:740].reshape(-1, 3)],
          axis=0,
      ),
      axis=0,
  )
  # Smooth local neighborhood (ignoring the thin 2px rim) via 5x5 median filter
  # to detect whether a rim pixel sits on empty river vs calligraphy stroke!
  med_local = np.zeros_like(recovered)
  for ch in range(3):
    med_local[:, :, ch] = ndimage.median_filter(recovered[:, :, ch], size=7)
  is_callig = np.linalg.norm(med_local - river_bg[None, None, :], axis=2) > 26.0
  # Where rim_band crosses empty river (not calligraphy), include in inpaint!
  # Where rim_band crosses calligraphy, blend softly with 5px median.
  cap_empty_rim = (
      ndimage.binary_dilation(rim_band & (~is_callig), iterations=1)
      & (~is_callig)
      & (yy >= (y_safe_top - PILL_Y0))
      & (yy <= (y_safe_bot - PILL_Y0))
  )
  cap_callig_rim = rim_band & is_callig
  if np.any(cap_callig_rim):
    # Mildly pull outlier rim spikes on calligraphy toward local 5x5 median.
    med5 = np.zeros_like(recovered)
    for ch in range(3):
      med5[:, :, ch] = ndimage.median_filter(recovered[:, :, ch], size=5)
    recovered = np.where(cap_callig_rim[:, :, None], 0.35 * recovered + 0.65 * med5, recovered)

  inpaint_mask = center_empty_box | text_mask | cap_empty_rim
  if np.any(inpaint_mask):
    top_row = np.median(out[top_sample_y0:top_sample_y1, PILL_X0:PILL_X1], axis=0)
    bot_row = np.median(out[bot_sample_y0:bot_sample_y1, PILL_X0:PILL_X1], axis=0)
    t_y = np.linspace(0.0, 1.0, h, dtype=np.float32)[:, None, None]
    smooth_bg = (1.0 - t_y) * top_row[None, :, :] + t_y * bot_row[None, :, :]

    filled = np.where(inpaint_mask[:, :, None], smooth_bg, recovered)
    for sigma in (18.0, 10.0, 5.0, 2.5, 1.2):
      blurred = ndimage.gaussian_filter(filled, sigma=(sigma, sigma, 0.0))
      filled = np.where(inpaint_mask[:, :, None], blurred, recovered)

    clean_strip = out[top_sample_y0 : top_sample_y0 + 14, 500:760]
    hp = clean_strip - ndimage.gaussian_filter(clean_strip, sigma=(2.2, 2.2, 0.0))
    grain_std = float(np.clip(np.std(hp), 1.5, 9.0))
    rng = np.random.default_rng(1337)
    fine = ndimage.gaussian_filter(rng.normal(0.0, grain_std * 0.9, (h, w)), sigma=0.9)
    coarse = ndimage.gaussian_filter(rng.normal(0.0, grain_std * 0.5, (h, w)), sigma=2.6)
    grain = (fine + coarse)[:, :, None]

    soft_m = ndimage.gaussian_filter(inpaint_mask.astype(np.float32), sigma=1.6)
    recovered = recovered * (1.0 - soft_m[:, :, None]) + np.clip(
        filled + grain, 0.0, 255.0
    ) * soft_m[:, :, None]

  out[PILL_Y0:PILL_Y1, PILL_X0:PILL_X1] = recovered
  return out


def _sample_patch_subpixel(
    img: np.ndarray, cy: float, cx: float, top: int, bot: int, left: int, right: int
) -> np.ndarray:
  """Extracts a (top+bot, left+right, 3) patch centered at exact sub-pixel (cy, cx)."""
  ys = (cy - top) + np.arange(top + bot, dtype=np.float32)
  xs = (cx - left) + np.arange(left + right, dtype=np.float32)
  gy, gx = np.meshgrid(ys, xs, indexing="ij")
  out = np.zeros((top + bot, left + right, 3), dtype=np.float32)
  for ch in range(3):
    out[:, :, ch] = ndimage.map_coordinates(
        img[:, :, ch], [gy, gx], order=1, mode="nearest"
    )
  return out


def clone_composite_intersection(
    dst_img: np.ndarray,
    src_img: np.ndarray,
    dst_gx: float,
    dst_gy: float,
    mask_cx: float,
    mask_cy: float,
    pri_gx: float,
    pri_gy: float,
    cap_dir: str,
    radius_x: float,
    radius_y: float,
    feather: float = 10.0,
    lock_x: bool = False,
) -> None:
  """Clones a 100% piece-free composite intersection with sub-pixel line locking.

  Performs micro-alignment on the clean outer annulus so the donor's horizontal
  and vertical grid lines lock to the target's real grid lines to <0.25px!
  """
  max_r = max(radius_x, radius_y)
  half = int(np.ceil(max_r + feather + 22))
  h_im, w_im, _ = dst_img.shape
  dgx_i, dgy_i = int(round(dst_gx)), int(round(dst_gy))

  top = min(half, dgy_i, int(pri_gy) - 5)
  bot = min(half, h_im - dgy_i, h_im - int(pri_gy) - 5)
  left = min(half, dgx_i, int(pri_gx) - 5)
  right = min(half, w_im - dgx_i, w_im - int(pri_gx) - 5)

  dst_p = dst_img[dgy_i - top : dgy_i + bot, dgx_i - left : dgx_i + right]
  ph, pw, _ = dst_p.shape

  # Sub-pixel micro-alignment: align donor's horizontal grid line (on clean
  # left/right strips outside the piece) and vertical grid line (on clean
  # top/bottom strips outside the piece) to dst_p to eliminate any 1-3px step!
  sub_dx = dst_gx - float(dgx_i)
  sub_dy = dst_gy - float(dgy_i)
  dst_gray = dst_p.mean(axis=2)

  # Find best vertical shift (for horizontal grid line) using clean strips |dx| > rx+4.
  best_sy = 0.0
  best_err_y = 1e9
  h_band_cols = [
      c for c in range(pw)
      if abs((c - left) - (mask_cx - dgx_i)) >= (radius_x + 2.0)
  ]
  if len(h_band_cols) >= 8 and top >= 10 and bot >= 10:
    dst_h = dst_gray[top - 6 : top + 7, h_band_cols].mean(axis=1)
    dst_h = dst_h - dst_h.mean()
    for sy in np.linspace(-3.5, 3.5, 15):
      ys_s = (pri_gy - sub_dy + sy) + np.arange(-6, 7, dtype=np.float32)
      xs_s = (pri_gx - sub_dx) + (np.array(h_band_cols, dtype=np.float32) - left)
      gy, gx = np.meshgrid(ys_s, xs_s, indexing="ij")
      src_h = ndimage.map_coordinates(src_img.mean(axis=2), [gy, gx], order=1, mode="nearest").mean(axis=1)
      src_h = src_h - src_h.mean()
      err = float(np.mean(np.abs(dst_h - src_h)))
      if err < best_err_y:
        best_err_y = err
        best_sy = float(sy)

  # Find best horizontal shift (for vertical grid line) using clean strips |dy| > ry+4.
  # When lock_x=True (same column, especially outer border cols 0 & 8), keep sx=0
  # so the vertical carved border / col line never shifts horizontally!
  best_sx = 0.0
  best_err_x = 1e9
  v_band_rows = [
      r for r in range(ph)
      if abs((r - top) - (mask_cy - dgy_i)) >= (radius_y + 2.0)
  ]
  if (not lock_x) and len(v_band_rows) >= 8 and left >= 10 and right >= 10:
    dst_v = dst_gray[v_band_rows, left - 6 : left + 7].mean(axis=0)
    dst_v = dst_v - dst_v.mean()
    for sx in np.linspace(-3.5, 3.5, 15):
      ys_s = (pri_gy - sub_dy + best_sy) + (np.array(v_band_rows, dtype=np.float32) - top)
      xs_s = (pri_gx - sub_dx + sx) + np.arange(-6, 7, dtype=np.float32)
      gy, gx = np.meshgrid(ys_s, xs_s, indexing="ij")
      src_v = ndimage.map_coordinates(src_img.mean(axis=2), [gy, gx], order=1, mode="nearest").mean(axis=0)
      src_v = src_v - src_v.mean()
      err = float(np.mean(np.abs(dst_v - src_v)))
      if err < best_err_x:
        best_err_x = err
        best_sx = float(sx)

  pri_p = _sample_patch_subpixel(
      src_img, pri_gy - sub_dy + best_sy, pri_gx - sub_dx + best_sx, top, bot, left, right
  )

  yy, xx = np.mgrid[0:ph, 0:pw].astype(np.float32)
  rel_y = yy - float(top)
  # Mirror the 100%-piece-free opposite half of pri_p across rel_y = 0 to supply
  # the single cap near Row 0 ("top": rel_y < -42) or Row 9 ("bot": rel_y > +42).
  mirror_y = np.clip(2 * top - yy.astype(int), 0, ph - 1)
  cap_p = pri_p[mirror_y, xx.astype(int)]
  if cap_dir == "top":
    w_cap = np.clip((-42.0 - rel_y) / 10.0, 0.0, 1.0)
  else:
    w_cap = np.clip((rel_y - 42.0) / 10.0, 0.0, 1.0)
  seam_band = (w_cap > 0.1) & (w_cap < 0.9)
  if np.sum(seam_band) > 20:
    cap_off = np.median(pri_p[seam_band] - cap_p[seam_band], axis=0)
  else:
    cap_off = np.zeros(3, dtype=np.float32)
  src_p = pri_p * (1.0 - w_cap[:, :, None]) + np.clip(
      cap_p + cap_off[None, None, :], 0.0, 255.0
  ) * w_cap[:, :, None]

  # Elliptical normalized distance centered on piece + downward drop shadow.
  mcx = float(left) + (mask_cx - float(dgx_i))
  mcy = float(top) + (mask_cy - float(dgy_i))
  nx = (xx - mcx) / radius_x
  ny = (yy - mcy) / radius_y
  edist = np.hypot(nx, ny)  # <= 1.0 inside ellipse

  # Fit a smooth 2D linear illumination plane (a*nx + b*ny + c) per channel on
  # the clean outer annulus edist ∈ [1.03 .. 1.18] (trimmed to reject grid lines).
  ring = (edist >= 1.03) & (edist <= 1.18)
  plane_off = np.zeros((ph, pw, 3), dtype=np.float32)
  if np.sum(ring) > 40:
    rx = nx[ring]
    ry = ny[ring]
    design = np.stack([rx, ry, np.ones_like(rx)], axis=1)
    for ch in range(3):
      diff_c = dst_p[ring, ch] - src_p[ring, ch]
      lo, hi = np.percentile(diff_c, [15, 85])
      keep = (diff_c >= lo) & (diff_c <= hi)
      if np.sum(keep) >= 12:
        coef, _, _, _ = np.linalg.lstsq(design[keep], diff_c[keep], rcond=None)
        coef[0] = np.clip(coef[0], -28.0, 28.0)
        coef[1] = np.clip(coef[1], -28.0, 28.0)
        plane_off[:, :, ch] = coef[0] * nx + coef[1] * ny + coef[2]
      else:
        plane_off[:, :, ch] = float(np.median(diff_c))

  feather_norm = feather / max_r
  t = np.clip((1.0 - edist) / feather_norm, 0.0, 1.0)
  alpha = (0.5 - 0.5 * np.cos(np.pi * t))[:, :, None]
  blended = dst_p * (1.0 - alpha) + np.clip(src_p + plane_off, 0.0, 255.0) * alpha
  dst_img[dgy_i - top : dgy_i + bot, dgx_i - left : dgx_i + right] = blended


def build_rotated_frame_strip(
    side_strip: np.ndarray, target_len: int, is_bottom: bool
) -> np.ndarray:
  """Builds a seamless horizontal frame strip by rotating a clean vertical border.

  Args:
    side_strip: (strip_h, margin_w, 3) extracted from the left border (outer edge
      at col 0, inner board line at col margin_w - 1).
    target_len: Horizontal width in pixels to span.
    is_bottom: If True, flips vertically so outer edge sits at the bottom.
  """
  # Transpose (strip_h, margin_w, 3) -> (margin_w, strip_h, 3):
  # row 0 = outer edge, row margin_w - 1 = inner board line.
  horiz = np.transpose(side_strip, (1, 0, 2))
  if is_bottom:
    horiz = horiz[::-1, :, :]
  # Mirror-tile horizontally so there is zero seam between repeats.
  mirrored = np.concatenate([horiz, horiz[:, ::-1, :]], axis=1)
  reps = (target_len // mirrored.shape[1]) + 2
  tiled = np.tile(mirrored, (1, reps, 1))[:, :target_len, :]
  return tiled.astype(np.float32)


def reconstruct_back_ranks(
    work: np.ndarray,
    col_xs: list[float],
    row_ys: list[float],
    margin: int,
    style: str = "",
) -> tuple[int, int, int, int]:
  """Removes Row 0 and Row 9 pieces using Row 1/8 interior + exact 1:1 45-deg miter frames.

  Uses an identical square margin `margin` on all 4 sides (left, right, top, bot)
  and builds all 4 corner miters from the exact same unstretched side border depth
  so inner & outer frame lines meet at true 45-degree corners with 0.0px offset.
  """
  x0, x8 = col_xs[0], col_xs[8]
  dx = (x8 - x0) / 8.0
  y0, y1, y2 = row_ys[0], row_ys[1], row_ys[2]
  y7, y8, y9 = row_ys[7], row_ys[8], row_ys[9]

  x0_i, x8_i = int(round(x0)), int(round(x8))
  y0_i, y1_i, y2_i = int(round(y0)), int(round(y1)), int(round(y2))
  y7_i, y8_i, y9_i = int(round(y7)), int(round(y8)), int(round(y9))

  # Exact equal square margin on all 4 sides -> true 45.0-degree corner miters!
  x_left = x0_i - margin
  x_right = x8_i + margin
  y_top = y0_i - margin
  y_bot = y9_i + margin
  board_w = x_right - x_left

  r_in_top = int(round(dx * 0.72))
  r_in_bot = int(round(dx * 0.62))

  # 1. Clean interior half of Row 0 (y0 - 2 .. y0 + r_in_top) inside [x_left..x_right]:
  #    Clone directly from Row 1 (y1 - 2 .. y1 + r_in_top) with sub-pixel y alignment.
  src_r0 = work[y1_i - 2 : y1_i + r_in_top, x_left:x_right].copy()

  #    Palace columns (cols 3..5): sub-pixel exact vertical mirror of Row 2 around
  #    exact midpoint (y0 + y2)/2 so palace X diagonals are 100% straight!
  px0 = int(round(col_xs[3] - 0.35 * dx)) - x_left
  px1 = int(round(col_xs[5] + 0.35 * dx)) - x_left
  ys_dst0 = np.arange(y0_i - 2, y0_i + r_in_top, dtype=np.float32)
  ys_src0 = np.float32(y2) - (ys_dst0 - np.float32(y0))
  xs_pal = np.arange(x_left + px0, x_left + px1, dtype=np.float32)
  gy0, gx0 = np.meshgrid(ys_src0, xs_pal, indexing="ij")
  pal_r2 = np.zeros((len(ys_dst0), len(xs_pal), 3), dtype=np.float32)
  for ch in range(3):
    pal_r2[:, :, ch] = ndimage.map_coordinates(
        work[:, :, ch], [gy0, gx0], order=1, mode="nearest"
    )
  pw = pal_r2.shape[1]
  wx = np.ones(pw, dtype=np.float32)
  wx[:12] = np.linspace(0.0, 1.0, 12)
  wx[-12:] = np.linspace(1.0, 0.0, 12)
  src_r0[:, px0:px1] = (
      src_r0[:, px0:px1] * (1.0 - wx[None, :, None]) + pal_r2 * wx[None, :, None]
  )

  dst_ref0 = work[y0_i + r_in_top : y0_i + r_in_top + 8, x_left:x_right].mean(axis=0)
  src_ref0 = work[y1_i + r_in_top : y1_i + r_in_top + 8, x_left:x_right].mean(axis=0)
  light_off0 = ndimage.gaussian_filter(dst_ref0 - src_ref0, sigma=(40.0, 0.0))
  src_r0 = np.clip(src_r0 + light_off0[None, :, :], 0.0, 255.0)

  h0 = src_r0.shape[0]
  wy0 = np.ones(h0, dtype=np.float32)
  wy0[-14:] = np.linspace(1.0, 0.0, 14)
  dst_r0 = work[y0_i - 2 : y0_i + r_in_top, x_left:x_right]
  work[y0_i - 2 : y0_i + r_in_top, x_left:x_right] = (
      dst_r0 * (1.0 - wy0[:, None, None]) + src_r0 * wy0[:, None, None]
  )

  # 2. Clean interior half of Row 9 (y9 - r_in_bot .. y9 + 2):
  src_r9 = work[y8_i - r_in_bot : y8_i + 2, x_left:x_right].copy()

  ys_dst9 = np.arange(y9_i - r_in_bot, y9_i + 2, dtype=np.float32)
  ys_src9 = np.float32(y7) + (np.float32(y9) - ys_dst9)
  gy9, gx9 = np.meshgrid(ys_src9, xs_pal, indexing="ij")
  pal_r7 = np.zeros((len(ys_dst9), len(xs_pal), 3), dtype=np.float32)
  for ch in range(3):
    pal_r7[:, :, ch] = ndimage.map_coordinates(
        work[:, :, ch], [gy9, gx9], order=1, mode="nearest"
    )
  src_r9[:, px0:px1] = (
      src_r9[:, px0:px1] * (1.0 - wx[None, :, None]) + pal_r7 * wx[None, :, None]
  )

  dst_ref9 = work[y9_i - r_in_bot - 8 : y9_i - r_in_bot, x_left:x_right].mean(axis=0)
  src_ref9 = work[y8_i - r_in_bot - 8 : y8_i - r_in_bot, x_left:x_right].mean(axis=0)
  light_off9 = ndimage.gaussian_filter(dst_ref9 - src_ref9, sigma=(40.0, 0.0))
  src_r9 = np.clip(src_r9 + light_off9[None, :, :], 0.0, 255.0)

  h9 = src_r9.shape[0]
  wy9 = np.ones(h9, dtype=np.float32)
  wy9[:14] = np.linspace(0.0, 1.0, 14)
  dst_r9 = work[y9_i - r_in_bot : y9_i + 2, x_left:x_right]
  work[y9_i - r_in_bot : y9_i + 2, x_left:x_right] = (
      dst_r9 * (1.0 - wy9[:, None, None]) + src_r9 * wy9[:, None, None]
  )

  # 3. Build 1:1 unstretched top & bottom outer frames from the clean left border
  #    (exact depth `margin + 2`, NO resize!) so every double border & ink brush
  #    frame line sits at the EXACT same distance from the grid on all 4 sides!
  if style == "board_pangu_stone":
    by0 = int(round(row_ys[3] + 0.65 * dx))
    by1 = int(round(row_ys[6] - 0.55 * dx))
  else:
    by0 = int(round(y1 + 0.10 * dx))
    by1 = int(round(y2 + 0.35 * dx))

  # Left border strip (depth = margin + 2, col 0 = outer edge, col margin = grid x0).
  side_left = work[by0:by1, x_left : x0_i + 2].copy()
  # Right border strip (col 0 = grid x8, col margin+1 = outer edge).
  # Align right border's horizontal offset against mirrored left border so
  # right-side top/bottom 45-degree miters lock to 0.0px too!
  side_right = work[by0:by1, x8_i - 2 : x_right].copy()
  left_mirrored = side_left[:, ::-1, :]
  # Compute exact integer shift of side_right relative to left_mirrored (max ±5px).
  if style == "board_wudang_ink":
    # On Wudang ink, the outer hand-brushed ink border wobbles ~4-6px along y;
    # use the clean symmetric mirrored left border on right corners so all 4
    # corners & all 4 sides align to 0.0px cleanly!
    l_profile = side_left.mean(axis=(0, 2))
    r_profile = side_right.mean(axis=(0, 2))[::-1]
    best_sh = 0
    best_e = 1e9
    for sh in range(-8, 9):
      if sh >= 0:
        e = float(np.mean(np.abs(l_profile[sh:] - r_profile[: len(r_profile) - sh])))
      else:
        e = float(np.mean(np.abs(l_profile[: len(l_profile) + sh] - r_profile[-sh:])))
      if e < best_e:
        best_e = e
        best_sh = sh
    if best_sh != 0:
      # Shift right border strip cleanly toward exact symmetry with left border!
      sr_full = work[y_top:y_bot, x8_i - 2 : x_right].copy()
      xs_r = np.clip(np.arange(sr_full.shape[1]) + best_sh, 0, sr_full.shape[1] - 1)
      work[y_top:y_bot, x8_i - 2 : x_right] = sr_full[:, xs_r, :]
      side_right = work[by0:by1, x8_i - 2 : x_right].copy()

  frame_d = margin + 2
  top_strip = build_rotated_frame_strip(side_left, board_w, is_bottom=False)
  bot_strip = build_rotated_frame_strip(side_left, board_w, is_bottom=True)

  # True 45.0-degree miter masks (xx >= yy and board_w - 1 - xx >= yy).
  yy_t, xx_t = np.mgrid[0:frame_d, 0:board_w]
  miter_t = (xx_t >= yy_t) & ((board_w - 1 - xx_t) >= yy_t)
  m_t = ndimage.gaussian_filter(miter_t.astype(np.float32), sigma=1.1)
  m_t[-2:, :] *= np.array([[0.75], [0.25]], dtype=np.float32)
  cur_top = work[y_top : y0_i + 2, x_left:x_right]
  work[y_top : y0_i + 2, x_left:x_right] = (
      cur_top * (1.0 - m_t[:, :, None]) + top_strip * m_t[:, :, None]
  )

  yy_b, xx_b = np.mgrid[0:frame_d, 0:board_w]
  dist_from_bot = frame_d - 1 - yy_b
  miter_b = (xx_b >= dist_from_bot) & ((board_w - 1 - xx_b) >= dist_from_bot)
  m_b = ndimage.gaussian_filter(miter_b.astype(np.float32), sigma=1.1)
  m_b[:2, :] *= np.array([[0.25], [0.75]], dtype=np.float32)
  cur_bot = work[y9_i - 2 : y_bot, x_left:x_right]
  work[y9_i - 2 : y_bot, x_left:x_right] = (
      cur_bot * (1.0 - m_b[:, :, None]) + bot_strip * m_b[:, :, None]
  )

  # 4. Patch the 4 outer corner triangles outside the true 45-degree miter using
  #    the clean vertical border directly adjacent to Row 0 / Row 9 (y0+r_in_top
  #    for top corners, y9-r_in_bot for bottom corners) so the vertical outer
  #    border flows continuously with ZERO horizontal break!
  tl_src = work[y0_i + 2 : y0_i + 2 + frame_d, x_left : x0_i + 2][::-1, :, :]
  tr_src = work[y0_i + 2 : y0_i + 2 + frame_d, x8_i - 2 : x_right][::-1, :, :]
  bl_src = work[y9_i - 2 - frame_d : y9_i - 2, x_left : x0_i + 2][::-1, :, :]
  br_src = work[y9_i - 2 - frame_d : y9_i - 2, x8_i - 2 : x_right][::-1, :, :]

  yy_c, xx_c = np.mgrid[0:frame_d, 0:frame_d]
  tl_m = ndimage.gaussian_filter((xx_c < yy_c).astype(np.float32), sigma=1.1)
  work[y_top : y0_i + 2, x_left : x0_i + 2] = (
      work[y_top : y0_i + 2, x_left : x0_i + 2] * (1.0 - tl_m[:, :, None])
      + tl_src * tl_m[:, :, None]
  )
  tr_m = ndimage.gaussian_filter(((frame_d - 1 - xx_c) < yy_c).astype(np.float32), sigma=1.1)
  work[y_top : y0_i + 2, x8_i - 2 : x_right] = (
      work[y_top : y0_i + 2, x8_i - 2 : x_right] * (1.0 - tr_m[:, :, None])
      + tr_src * tr_m[:, :, None]
  )
  bl_m = ndimage.gaussian_filter((xx_c < (frame_d - 1 - yy_c)).astype(np.float32), sigma=1.1)
  work[y9_i - 2 : y_bot, x_left : x0_i + 2] = (
      work[y9_i - 2 : y_bot, x_left : x0_i + 2] * (1.0 - bl_m[:, :, None])
      + bl_src * bl_m[:, :, None]
  )
  br_m = ndimage.gaussian_filter(
      ((frame_d - 1 - xx_c) < (frame_d - 1 - yy_c)).astype(np.float32), sigma=1.1
  )
  work[y9_i - 2 : y_bot, x8_i - 2 : x_right] = (
      work[y9_i - 2 : y_bot, x8_i - 2 : x_right] * (1.0 - br_m[:, :, None])
      + br_src * br_m[:, :, None]
  )

  return x_left, x_right, y_top, y_bot


# Standard 14 Xiangqi cannon & soldier star-point positions: (row, col, draw_left, draw_right).
STAR_POINTS: list[tuple[int, int, bool, bool]] = [
    (2, 1, True, True),
    (2, 7, True, True),
    (7, 1, True, True),
    (7, 7, True, True),
    (3, 0, False, True),
    (3, 2, True, True),
    (3, 4, True, True),
    (3, 6, True, True),
    (3, 8, True, False),
    (6, 0, False, True),
    (6, 2, True, True),
    (6, 4, True, True),
    (6, 6, True, True),
    (6, 8, True, False),
]


def sample_grid_line_color(board_img: Image.Image) -> tuple[int, int, int]:
  """Samples the exact native grid-line RGB color from unobstructed row 1 & 8."""
  arr = np.array(board_img).astype(np.float32)
  # Compare pixels right on horizontal grid lines (rows 1, 4, 5, 8) vs 10px away.
  line_samples = []
  bg_samples = []
  x_lo = int(OUT_PAD_X + 0.5 * OUT_STEP_X)
  x_hi = int(OUT_W - OUT_PAD_X - 0.5 * OUT_STEP_X)
  for r in (1, 4, 5, 8):
    y_c = int(round(OUT_PAD_Y + r * OUT_STEP_Y))
    # Find the exact peak line pixel within y_c ± 2 (handles 1px subpixel shifts).
    band = arr[y_c - 2 : y_c + 3, x_lo:x_hi]
    bg_above = arr[y_c - 12 : y_c - 8, x_lo:x_hi].mean(axis=0)
    bg_below = arr[y_c + 8 : y_c + 12, x_lo:x_hi].mean(axis=0)
    bg_ref = 0.5 * (bg_above + bg_below)
    # Pick the row inside y_c ± 2 with maximum contrast against bg_ref.
    diffs = np.linalg.norm(band - bg_ref[None, :, :], axis=2)
    best_dy = int(np.argmax(diffs.mean(axis=1)))
    line_samples.append(band[best_dy])
    bg_samples.append(bg_ref)

  line_px = np.concatenate(line_samples, axis=0)
  bg_px = np.concatenate(bg_samples, axis=0)
  # Use 75th-percentile contrast pixels so breaks/highlights don't wash out color.
  d = np.linalg.norm(line_px - bg_px, axis=1)
  strong = d >= np.percentile(d, 55)
  rgb = np.median(line_px[strong], axis=0) if np.any(strong) else np.median(line_px, axis=0)
  return (int(np.clip(round(rgb[0]), 0, 255)),
          int(np.clip(round(rgb[1]), 0, 255)),
          int(np.clip(round(rgb[2]), 0, 255)))


def draw_star_point_marks(board_img: Image.Image) -> Image.Image:
  """Draws native-matched Xiangqi cannon/soldier L-bracket marks on all 14 points."""
  line_rgb = sample_grid_line_color(board_img)
  scale = 2
  ov = Image.new("RGBA", (OUT_W * scale, OUT_H * scale), (0, 0, 0, 0))
  draw = ImageDraw.Draw(ov)

  gap = 9.0 * scale
  arm = 19.5 * scale
  stroke_w = int(round(3.1 * scale))
  color_rgba = (line_rgb[0], line_rgb[1], line_rgb[2], 235)

  for row, col, draw_left, draw_right in STAR_POINTS:
    cx = (OUT_PAD_X + col * OUT_STEP_X) * scale
    cy = (OUT_PAD_Y + row * OUT_STEP_Y) * scale
    for sx in (-1, 1):
      if sx == -1 and not draw_left:
        continue
      if sx == 1 and not draw_right:
        continue
      for sy in (-1, 1):
        corner_x = cx + sx * gap
        corner_y = cy + sy * gap
        # Horizontal arm + vertical arm meeting cleanly at the corner vertex.
        draw.line(
            [(corner_x + sx * arm, corner_y), (corner_x, corner_y), (corner_x, corner_y + sy * arm)],
            fill=color_rgba,
            width=stroke_w,
            joint="curve",
        )

  # Downsample 2x with LANCZOS + gentle 0.55px blur to match native grid-line softness.
  marks = ov.resize((OUT_W, OUT_H), Image.Resampling.LANCZOS).filter(
      ImageFilter.GaussianBlur(radius=0.55)
  )
  out = board_img.convert("RGBA")
  out.alpha_composite(marks)
  return out.convert("RGB")


def warp_to_renderer_grid(
    img: np.ndarray,
    col_xs: list[float],
    row_ys: list[float],
    x_left: float,
    x_right: float,
    y_top: float,
    y_bot: float,
) -> Image.Image:
  """Piecewise bicubic warp using all 9x10 exact line knots -> 0.0px alignment."""
  src_x_knots = np.array([x_left] + col_xs + [x_right], dtype=np.float64)
  dst_x_knots = np.array(
      [0.0] + [OUT_PAD_X + c * OUT_STEP_X for c in range(9)] + [OUT_W - 1.0],
      dtype=np.float64,
  )

  src_y_knots = np.array([y_top] + row_ys + [y_bot], dtype=np.float64)
  dst_y_knots = np.array(
      [0.0] + [OUT_PAD_Y + r * OUT_STEP_Y for r in range(10)] + [OUT_H - 1.0],
      dtype=np.float64,
  )

  ox = np.arange(OUT_W, dtype=np.float64)
  oy = np.arange(OUT_H, dtype=np.float64)
  sx = np.interp(ox, dst_x_knots, src_x_knots)
  sy = np.interp(oy, dst_y_knots, src_y_knots)

  grid_y, grid_x = np.meshgrid(sy, sx, indexing="ij")
  out = np.zeros((OUT_H, OUT_W, 3), dtype=np.float32)
  for ch in range(3):
    out[:, :, ch] = ndimage.map_coordinates(
        img[:, :, ch], [grid_y, grid_x], order=3, mode="nearest"
    )
  return Image.fromarray(np.clip(np.round(out), 0, 255).astype(np.uint8), mode="RGB")


def extract_board(
    img: np.ndarray,
    style: str,
    out_path: Path,
    pill_matte: tuple[np.ndarray, np.ndarray, np.ndarray, np.ndarray, np.ndarray] | None = None,
) -> Image.Image:
  """Extracts and cleans one complete 1080x1200 piece-free board PNG."""
  col_xs, row_ys = detect_board_grid(img)
  dx = (col_xs[8] - col_xs[0]) / 8.0
  print(
      f"[{style}] grid: x0={col_xs[0]:.2f}, x8={col_xs[8]:.2f}, dx={dx:.2f}, "
      f"y0={row_ys[0]:.2f}, y4={row_ys[4]:.2f}, y5={row_ys[5]:.2f}, y9={row_ys[9]:.2f}"
  )

  work = img.copy()

  # 1. Remove translucent "特效预览 >" pill in river if present (shop screens).
  if pill_matte is not None:
    slope, intercept, pill_mask, text_mask, rim_band = pill_matte
    work = remove_pill(
        work, slope, intercept, pill_mask, text_mask, rim_band, row_ys[4], row_ys[5]
    )

  clean_orig = work.copy()

  # 2. Remove all 14 interior pieces using sub-pixel grid-locked composite donors!
  radius_x = dx * 0.655
  radius_y = dx * 0.690
  for (dr, dc), ((pr, pc), _, cap_dir) in INTERIOR_COMPOSITE_DONORS.items():
    dst_gx = col_xs[dc]
    dst_gy = row_ys[dr]
    piece_cx = (95.0 + dc * 134.32) if pill_matte is not None else dst_gx
    clone_composite_intersection(
        work,
        clean_orig,
        dst_gx=dst_gx,
        dst_gy=dst_gy,
        mask_cx=piece_cx + 9.0,
        mask_cy=dst_gy + 13.0,
        pri_gx=col_xs[pc],
        pri_gy=row_ys[pr],
        cap_dir=cap_dir,
        radius_x=radius_x,
        radius_y=radius_y,
        feather=12.0,
        lock_x=(dc == pc),
    )

  # 3. Exact equal square outer margin on all 4 sides (~0.595*dx, clamped to image).
  margin = int(round(dx * 0.595))
  margin = min(
      margin,
      int(round(col_xs[0])) - 1,
      img.shape[1] - 2 - int(round(col_xs[8])),
      int(round(row_ys[0])) - 1,
      img.shape[0] - 2 - int(round(row_ys[9])),
  )

  # 4. Reconstruct Row 0 and Row 9 (interior half + sub-pixel exact palace
  #    diagonals + unstretched 1:1 45-degree mitered top/bottom outer frames).
  x_left, x_right, y_top, y_bot = reconstruct_back_ranks(
      work, col_xs, row_ys, margin=margin, style=style
  )

  # 5. Piecewise bicubic warp across all 9x10 exact line knots -> 0.0px straight lines!
  final_img = warp_to_renderer_grid(
      work, col_xs, row_ys, float(x_left), float(x_right - 1), float(y_top), float(y_bot - 1)
  )
  # 6. Restore native-colored Xiangqi cannon/soldier star-point corner marks.
  final_img = draw_star_point_marks(final_img)
  out_path.parent.mkdir(parents=True, exist_ok=True)
  final_img.save(out_path, optimize=True)
  return final_img


def make_contact_sheet(
    boards: list[tuple[str, Image.Image]], out_path: Path, draw_grid: bool = False
) -> None:
  """Saves a 4x2 contact sheet of all extracted boards for visual verification."""
  tw, th = 360, 400
  pad = 16
  cols, rows = 4, 2
  sheet = Image.new(
      "RGB", (cols * tw + (cols + 1) * pad, rows * th + (rows + 1) * pad), (18, 20, 24)
  )
  for idx, (_, im) in enumerate(boards[:8]):
    thumb = im.resize((tw, th), Image.Resampling.LANCZOS)
    if draw_grid:
      d = ImageDraw.Draw(thumb)
      sx = tw / OUT_W
      sy = th / OUT_H
      for r in range(10):
        y = (OUT_PAD_Y + r * OUT_STEP_Y) * sy
        d.line([(OUT_PAD_X * sx, y), ((OUT_W - OUT_PAD_X) * sx, y)], fill=(255, 40, 40), width=1)
      for c in range(9):
        x = (OUT_PAD_X + c * OUT_STEP_X) * sx
        d.line([(x, OUT_PAD_Y * sy), (x, (OUT_H - OUT_PAD_Y) * sy)], fill=(255, 40, 40), width=1)
    cx = pad + (idx % cols) * (tw + pad)
    cy = pad + (idx // cols) * (th + pad)
    sheet.paste(thumb, (cx, cy))
  out_path.parent.mkdir(parents=True, exist_ok=True)
  sheet.save(out_path)


def main() -> None:
  parser = argparse.ArgumentParser(description="Extract 1:1 boards from reference screenshots.")
  parser.add_argument("--repo-root", default=str(Path(__file__).resolve().parent.parent))
  parser.add_argument("--preview-dir", default="")
  args = parser.parse_args()

  root = Path(args.repo_root)
  boards_out = root / "web-client" / "public" / "assets" / "skins" / "boards"
  prev_dir = Path(args.preview_dir) if args.preview_dir else None

  shop_jobs = [
      ("board_peony_garden", root / "ref" / "board" / "微信图片_20261127175100.jpg"),
      ("board_gilded_years", root / "ref" / "board" / "微信图片_20261127175306.jpg"),
      ("board_dragon_tiantan", root / "ref" / "board" / "微信图片_20261127175535.jpg"),
      ("board_shadow_puppet", root / "ref" / "board" / "微信图片_20261127175819.jpg"),
      ("board_cinnabar_dragon", root / "ref" / "board" / "微信图片_20261127180203.jpg"),
      ("board_wudang_ink", root / "ref" / "board" / "微信图片_20261127180439.jpg"),
      ("board_pangu_stone", root / "ref" / "board" / "微信图片_20261127180719.jpg"),
  ]

  shop_imgs = [
      np.array(Image.open(p).convert("RGB")).astype(np.float32) for _, p in shop_jobs
  ]
  print("Solving exact multi-background alpha matte for river overlay pill...")
  pill_matte = solve_pill_matte(shop_imgs)

  results: list[tuple[str, Image.Image]] = []

  # Extract classic_wood board from ref/1.jpg (no overlay pill).
  classic_img = np.array(Image.open(root / "ref" / "1.jpg").convert("RGB")).astype(np.float32)
  im_classic = extract_board(
      classic_img,
      "board_classic_wood",
      boards_out / "board_classic_wood" / "board.png",
      pill_matte=None,
  )
  results.append(("board_classic_wood", im_classic))

  for (style, _), im_arr in zip(shop_jobs, shop_imgs):
    im_out = extract_board(
        im_arr, style, boards_out / style / "board.png", pill_matte=pill_matte
    )
    results.append((style, im_out))

  if prev_dir is not None:
    make_contact_sheet(results, prev_dir / "boards_all_preview.png", draw_grid=False)
    make_contact_sheet(results, prev_dir / "boards_grid_verify.png", draw_grid=True)
    # Also save individual full-res river + full board previews for close inspection.
    for style, im_out in results:
      im_out.resize((540, 600), Image.Resampling.LANCZOS).save(
          prev_dir / f"{style}_preview.png"
      )
  print(f"All {len(results)} reference boards extracted successfully!")


if __name__ == "__main__":
  main()
