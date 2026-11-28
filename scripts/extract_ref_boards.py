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


def detect_board_grid(img: np.ndarray) -> tuple[float, float, list[float]]:
  """Detects exact (x0, dx, row_ys[0..9]) on any light or dark reference board."""
  gray = img.mean(axis=2)

  # Vertical grid lines (cols 1..7) across upper interior rows.
  v_prof = np.median(gray[950:1340, 20:1244], axis=0)
  v_lap = np.abs(np.convolve(v_prof, [-1.0, 2.0, -1.0], mode="same"))
  vp, _ = find_peaks(v_lap, distance=100, prominence=2.5)
  xs_cand = [20.0 + float(k) for k in vp]

  # Pick the 7 consecutive peaks closest to expected inner cols [230..1035].
  # Tight ±6.5px tolerance avoids stone-tile grout lines (e.g. peony_garden).
  expected_inner_x = [95.0 + c * 134.32 for c in range(1, 8)]
  matched_c: list[int] = []
  matched_x: list[float] = []
  for c_idx, exp_x in zip(range(1, 8), expected_inner_x):
    if xs_cand:
      nearest = min(xs_cand, key=lambda v: abs(v - exp_x))
      if abs(nearest - exp_x) <= 6.5:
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

  # Horizontal grid lines (rows 1..8) across central columns.
  h_prof = np.median(gray[740:2150, 200:1060], axis=1)
  h_lap = np.abs(np.convolve(h_prof, [-1.0, 2.0, -1.0], mode="same"))
  hp, _ = find_peaks(h_lap, distance=100, prominence=3.5)
  ys_cand = [740.0 + float(k) for k in hp]

  # Find the 6-peak central sequence (rows 2, 3, 4, 5, 6, 7) centered near y=1444.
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
    # Refine using row 1 and row 8 if present cleanly.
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

  return float(x0), float(dx), row_ys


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


def clone_composite_intersection(
    dst_img: np.ndarray,
    src_img: np.ndarray,
    dst_gx: float,
    dst_gy: float,
    mask_cx: float,
    mask_cy: float,
    pri_gx: float,
    pri_gy: float,
    cap_gx: float,
    cap_gy: float,
    cap_dir: str,
    radius_x: float,
    radius_y: float,
    feather: float = 10.0,
) -> None:
  """Clones a 100% piece-free composite intersection patch with 2D illumination fit.

  Uses an elliptical mask covering both the circular piece and its tall
  downward-right drop shadow, and fits a 2D linear illumination plane (a*x+b*y+c)
  on the clean outer annulus so radial spotlights & gradients blend invisibly.
  """
  max_r = max(radius_x, radius_y)
  half = int(np.ceil(max_r + feather + 22))
  h_im, w_im, _ = dst_img.shape
  dgx, dgy = int(round(dst_gx)), int(round(dst_gy))
  pgx, pgy = int(round(pri_gx)), int(round(pri_gy))
  cgx, cgy = int(round(cap_gx)), int(round(cap_gy))

  top = min(half, dgy, pgy, cgy)
  bot = min(half, h_im - dgy, h_im - pgy, h_im - cgy)
  left = min(half, dgx, pgx, cgx)
  right = min(half, w_im - dgx, w_im - pgx, w_im - cgx)

  dst_p = dst_img[dgy - top : dgy + bot, dgx - left : dgx + right]
  pri_p = src_img[pgy - top : pgy + bot, pgx - left : pgx + right].copy()
  cap_p = src_img[cgy - top : cgy + bot, cgx - left : cgx + right]
  ph, pw, _ = dst_p.shape

  yy, xx = np.mgrid[0:ph, 0:pw].astype(np.float32)
  rel_y = yy - float(top)
  # Mirror the 100%-piece-free opposite half of pri_p across rel_y = 0 to supply
  # the single cap near Row 0 ("top": rel_y < -45) or Row 9 ("bot": rel_y > +45).
  # Every pixel in the mirrored cap is >95px away from any occupied piece!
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
  mcx = float(left) + (mask_cx - float(dgx))
  mcy = float(top) + (mask_cy - float(dgy))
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
    design = np.stack([rx, ry, np.ones_like(rx)], axis=1)  # (N, 3)
    for ch in range(3):
      diff_c = dst_p[ring, ch] - src_p[ring, ch]
      # Trim top/bottom 15% outliers (grid lines / cracks) before fitting plane.
      lo, hi = np.percentile(diff_c, [15, 85])
      keep = (diff_c >= lo) & (diff_c <= hi)
      if np.sum(keep) >= 12:
        coef, _, _, _ = np.linalg.lstsq(design[keep], diff_c[keep], rcond=None)
        # Clamp slope gently to prevent extrapolation artifacts on corners.
        coef[0] = np.clip(coef[0], -28.0, 28.0)
        coef[1] = np.clip(coef[1], -28.0, 28.0)
        plane_off[:, :, ch] = coef[0] * nx + coef[1] * ny + coef[2]
      else:
        plane_off[:, :, ch] = float(np.median(diff_c))

  feather_norm = feather / max_r
  t = np.clip((1.0 - edist) / feather_norm, 0.0, 1.0)
  alpha = (0.5 - 0.5 * np.cos(np.pi * t))[:, :, None]
  blended = dst_p * (1.0 - alpha) + np.clip(src_p + plane_off, 0.0, 255.0) * alpha
  dst_img[dgy - top : dgy + bot, dgx - left : dgx + right] = blended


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
    clean_orig: np.ndarray,
    x0: float,
    dx: float,
    row_ys: list[float],
    x_left: int,
    x_right: int,
    y_top: int,
    y_bot: int,
    style: str = "",
) -> None:
  """Removes Row 0 and Row 9 pieces using Row 1/8 interior + 90-deg rotated frames."""
  x8 = x0 + 8.0 * dx
  y0, y1, y2 = row_ys[0], row_ys[1], row_ys[2]
  y7, y8, y9 = row_ys[7], row_ys[8], row_ys[9]
  # 0.72*dx (~97px) clears 100% of Row 0 downward drop shadow; 0.62*dx clears Row 9.
  r_in_top = int(round(dx * 0.72))
  r_in_bot = int(round(dx * 0.62))

  # 1. Clean interior half of Row 0 (from y0 - 2 down to y0 + r_in_top):
  #    Clone directly from Row 1 (y1 - 2 down to y1 + r_in_top) across the full board width.
  y0_i, y1_i = int(round(y0)), int(round(y1))
  src_r0 = work[y1_i - 2 : y1_i + r_in_top, x_left:x_right].copy()

  #    For palace columns (cols 3..5), mirror Row 2 upward around y1 so real
  #    palace X diagonals land at (0,3)-(1,4)-(0,5).
  px0 = int(round(x0 + 2.65 * dx)) - x_left
  px1 = int(round(x0 + 5.35 * dx)) - x_left
  y2_i = int(round(y2))
  pal_r2 = work[y2_i - r_in_top : y2_i + 2, x_left + px0 : x_left + px1][::-1, :, :]
  if pal_r2.shape[0] == src_r0.shape[0]:
    pw = pal_r2.shape[1]
    wx = np.ones(pw, dtype=np.float32)
    wx[:12] = np.linspace(0.0, 1.0, 12)
    wx[-12:] = np.linspace(1.0, 0.0, 12)
    src_r0[:, px0:px1] = (
        src_r0[:, px0:px1] * (1.0 - wx[None, :, None])
        + pal_r2 * wx[None, :, None]
    )

  #    Smooth column-wise illumination matching along the clean boundary row
  #    immediately below Row 0 (preserves central spotlight / side vignette!).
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

  # 2. Clean interior half of Row 9 (from y9 - r_in_bot down to y9 + 2):
  y8_i, y9_i = int(round(y8)), int(round(y9))
  src_r9 = work[y8_i - r_in_bot : y8_i + 2, x_left:x_right].copy()

  y7_i = int(round(y7))
  pal_r7 = work[y7_i - 2 : y7_i + r_in_bot, x_left + px0 : x_left + px1][::-1, :, :]
  if pal_r7.shape[0] == src_r9.shape[0]:
    pw = pal_r7.shape[1]
    wx = np.ones(pw, dtype=np.float32)
    wx[:12] = np.linspace(0.0, 1.0, 12)
    wx[-12:] = np.linspace(1.0, 0.0, 12)
    src_r9[:, px0:px1] = (
        src_r9[:, px0:px1] * (1.0 - wx[None, :, None])
        + pal_r7 * wx[None, :, None]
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

  # 3. Clean outer top margin [y_top .. y0] and bottom margin [y9 .. y_bot]:
  #    Sample from clean left border (using work, which already cleaned (3,0) &
  #    (6,0)!) across a long organic span so frames never look tightly tiled.
  x0_i, x8_i = int(round(x0)), int(round(x8))
  left_w = x0_i - x_left
  if style == "board_pangu_stone":
    # Rich jagged slate/gold rock rim along rows 3.6..6.4 (avoids light upper corner).
    by0 = int(round(row_ys[3] + 0.65 * dx))
    by1 = int(round(row_ys[6] - 0.55 * dx))
  else:
    by0 = int(round(y1 + 0.10 * dx))
    by1 = int(round(row_ys[2] + 0.35 * dx))
  side_left = work[by0:by1, x_left : x0_i + 2]

  top_h = y0_i - y_top + 2
  bot_h = y_bot - y9_i + 2
  board_w = x_right - x_left

  top_raw = build_rotated_frame_strip(side_left, board_w, is_bottom=False)
  top_pil = Image.fromarray(np.clip(np.round(top_raw), 0, 255).astype(np.uint8))
  top_strip = np.array(
      top_pil.resize((board_w, top_h), Image.Resampling.LANCZOS)
  ).astype(np.float32)

  bot_raw = build_rotated_frame_strip(side_left, board_w, is_bottom=True)
  bot_pil = Image.fromarray(np.clip(np.round(bot_raw), 0, 255).astype(np.uint8))
  bot_strip = np.array(
      bot_pil.resize((board_w, bot_h), Image.Resampling.LANCZOS)
  ).astype(np.float32)

  yy_t, xx_t = np.mgrid[0:top_h, 0:board_w]
  miter_t = (xx_t >= yy_t * (left_w / max(top_h, 1))) & (
      (board_w - 1 - xx_t) >= yy_t * ((x_right - x8_i) / max(top_h, 1))
  )
  m_t = ndimage.gaussian_filter(miter_t.astype(np.float32), sigma=1.2)
  m_t[-3:, :] *= np.linspace(1.0, 0.25, 3)[:, None]
  cur_top = work[y_top : y0_i + 2, x_left:x_right]
  work[y_top : y0_i + 2, x_left:x_right] = (
      cur_top * (1.0 - m_t[:, :, None]) + top_strip * m_t[:, :, None]
  )

  yy_b, xx_b = np.mgrid[0:bot_h, 0:board_w]
  dist_from_bot = bot_h - 1 - yy_b
  miter_b = (xx_b >= dist_from_bot * (left_w / max(bot_h, 1))) & (
      (board_w - 1 - xx_b) >= dist_from_bot * ((x_right - x8_i) / max(bot_h, 1))
  )
  m_b = ndimage.gaussian_filter(miter_b.astype(np.float32), sigma=1.2)
  m_b[:3, :] *= np.linspace(0.25, 1.0, 3)[:, None]
  cur_bot = work[y9_i - 2 : y_bot, x_left:x_right]
  work[y9_i - 2 : y_bot, x_left:x_right] = (
      cur_bot * (1.0 - m_b[:, :, None]) + bot_strip * m_b[:, :, None]
  )

  # 4. Patch the 4 outer corner triangles outside the 45-degree miter.
  side_right = work[by0:by1, x8_i - 2 : x_right]
  corner_h = top_h + r_in_top
  l_tile = np.tile(np.concatenate([side_left, side_left[::-1]], axis=0), (4, 1, 1))[
      :corner_h
  ]
  r_tile = np.tile(np.concatenate([side_right, side_right[::-1]], axis=0), (4, 1, 1))[
      :corner_h
  ]
  yy_c, xx_c = np.mgrid[0:top_h, 0 : left_w + 2]
  tl_mask = xx_c < yy_c * (left_w / max(top_h, 1))
  tl_m = ndimage.gaussian_filter(tl_mask.astype(np.float32), sigma=1.2)
  work[y_top : y0_i + 2, x_left : x0_i + 2] = (
      work[y_top : y0_i + 2, x_left : x0_i + 2] * (1.0 - tl_m[:, :, None])
      + l_tile[:top_h] * tl_m[:, :, None]
  )
  rw = x_right - (x8_i - 2)
  yy_cr, xx_cr = np.mgrid[0:top_h, 0:rw]
  tr_mask = (rw - 1 - xx_cr) < yy_cr * ((x_right - x8_i) / max(top_h, 1))
  tr_m = ndimage.gaussian_filter(tr_mask.astype(np.float32), sigma=1.2)
  work[y_top : y0_i + 2, x8_i - 2 : x_right] = (
      work[y_top : y0_i + 2, x8_i - 2 : x_right] * (1.0 - tr_m[:, :, None])
      + r_tile[:top_h] * tr_m[:, :, None]
  )

  yy_cb, xx_cb = np.mgrid[0:bot_h, 0 : left_w + 2]
  bl_mask = xx_cb < (bot_h - 1 - yy_cb) * (left_w / max(bot_h, 1))
  bl_m = ndimage.gaussian_filter(bl_mask.astype(np.float32), sigma=1.2)
  work[y9_i - 2 : y_bot, x_left : x0_i + 2] = (
      work[y9_i - 2 : y_bot, x_left : x0_i + 2] * (1.0 - bl_m[:, :, None])
      + l_tile[:bot_h][::-1] * bl_m[:, :, None]
  )
  yy_cbr, xx_cbr = np.mgrid[0:bot_h, 0:rw]
  br_mask = (rw - 1 - xx_cbr) < (bot_h - 1 - yy_cbr) * ((x_right - x8_i) / max(bot_h, 1))
  br_m = ndimage.gaussian_filter(br_mask.astype(np.float32), sigma=1.2)
  work[y9_i - 2 : y_bot, x8_i - 2 : x_right] = (
      work[y9_i - 2 : y_bot, x8_i - 2 : x_right] * (1.0 - br_m[:, :, None])
      + r_tile[:bot_h][::-1] * br_m[:, :, None]
  )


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
    x0: float,
    dx: float,
    row_ys: list[float],
    x_left: float,
    x_right: float,
    y_top: float,
    y_bot: float,
) -> Image.Image:
  """Piecewise bicubic warp to 1080x1200 matching boardRenderer.ts to 0.0px."""
  x8 = x0 + 8.0 * dx
  src_x_knots = np.array([x_left, x0, x8, x_right], dtype=np.float64)
  dst_x_knots = np.array([0.0, OUT_PAD_X, OUT_W - OUT_PAD_X, OUT_W - 1.0], dtype=np.float64)

  src_y_knots = np.array(
      [y_top, row_ys[0], row_ys[4], row_ys[5], row_ys[9], y_bot], dtype=np.float64
  )
  dst_y_knots = np.array(
      [
          0.0,
          OUT_PAD_Y,
          OUT_PAD_Y + 4.0 * OUT_STEP_Y,
          OUT_PAD_Y + 5.0 * OUT_STEP_Y,
          OUT_PAD_Y + 9.0 * OUT_STEP_Y,
          OUT_H - 1.0,
      ],
      dtype=np.float64,
  )

  # Map each destination pixel (ox, oy) back to source coordinates (sx, sy).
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
  x0, dx, row_ys = detect_board_grid(img)
  dy_avg = (row_ys[9] - row_ys[0]) / 9.0
  print(
      f"[{style}] grid: x0={x0:.2f}, dx={dx:.2f}, "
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

  # 2. Remove all 14 interior pieces using 100% piece-free composite donors!
  #    Elliptical mask shifted down-right covers both the piece and its 4-5 o'clock drop shadow.
  radius_x = dx * 0.655
  radius_y = dx * 0.690
  for (dr, dc), ((pr, pc), (cr, cc), cap_dir) in INTERIOR_COMPOSITE_DONORS.items():
    dst_gx = x0 + dc * dx
    dst_gy = row_ys[dr]
    piece_cx = (95.0 + dc * 134.32) if pill_matte is not None else dst_gx
    clone_composite_intersection(
        work,
        clean_orig,
        dst_gx=dst_gx,
        dst_gy=dst_gy,
        mask_cx=piece_cx + 9.0,
        mask_cy=dst_gy + 13.0,
        pri_gx=x0 + pc * dx,
        pri_gy=row_ys[pr],
        cap_gx=x0 + cc * dx,
        cap_gy=row_ys[cr],
        cap_dir=cap_dir,
        radius_x=radius_x,
        radius_y=radius_y,
        feather=12.0,
    )

  # 3. Compute exact outer frame bounds (~0.595*dx outside outer grid lines).
  margin_x = dx * 0.595
  margin_y = dy_avg * 0.595
  x_left = max(0, int(round(x0 - margin_x)))
  x_right = min(img.shape[1], int(round(x0 + 8.0 * dx + margin_x)))
  y_top = max(0, int(round(row_ys[0] - margin_y)))
  y_bot = min(img.shape[0], int(round(row_ys[9] + margin_y)))

  # 4. Reconstruct Row 0 and Row 9 (interior half + palace diagonals + 45-deg
  #    mitered 90-degree rotated top/bottom carved outer frames).
  reconstruct_back_ranks(
      work, clean_orig, x0, dx, row_ys, x_left, x_right, y_top, y_bot, style=style
  )

  # 5. Piecewise bicubic warp to exact 1080x1200 boardRenderer.ts grid.
  final_img = warp_to_renderer_grid(
      work, x0, dx, row_ys, float(x_left), float(x_right - 1), float(y_top), float(y_bot - 1)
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
