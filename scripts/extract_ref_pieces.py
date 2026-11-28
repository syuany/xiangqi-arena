#!/usr/bin/env python3
"""Pixel-accurate 1:1 piece extractor from Tiantian Xiangqi reference screenshots.

Supports both:
  - Circular 3D piece sets (classic wood, Song bronze coin, forest stone,
    beacon gilded lacquer): exact radial-edge circle localization + clean
    anti-aliased cutout + neutral soft drop shadow.
  - Irregular ink-splatter sets (Wudang ink): color-difference alpha matting
    with wood-background decontamination preserving every brush-splatter edge.
  - Direct face-down hidden-piece extraction (from ref/2.jpg for classic wood)
    or texture-matched hidden-back synthesis preserving the extracted outer rim.
"""

from __future__ import annotations

import argparse
import math
from pathlib import Path

import numpy as np
from PIL import Image, ImageDraw, ImageFilter
from scipy import ndimage
from scipy.signal import find_peaks


# Standard Xiangqi starting-board coordinates (row 0..9, col 0..8) for 14 pieces.
PIECE_SLOTS: dict[str, tuple[int, int]] = {
    "b_chariot": (0, 0),
    "b_horse": (0, 1),
    "b_elephant": (0, 2),
    "b_advisor": (0, 3),
    "b_general": (0, 4),
    "b_cannon": (2, 1),
    "b_soldier": (3, 4),
    "r_soldier": (6, 4),
    "r_cannon": (7, 1),
    "r_chariot": (9, 0),
    "r_horse": (9, 1),
    "r_elephant": (9, 2),
    "r_advisor": (9, 3),
    "r_general": (9, 4),
}

# Isolated hidden pieces in ref/2.jpg (Jieqi startpos).
HIDDEN_SLOTS: dict[str, tuple[int, int]] = {
    "b_hidden": (2, 1),
    "r_hidden": (7, 1),
}


def detect_grid(img: np.ndarray) -> tuple[float, float, list[float]]:
  """Detects exact (x0, dx, row_ys[0..9]) of the 9x10 board intersections."""
  wood = (
      (img[:, :, 0] > 175)
      & (img[:, :, 1] > 135)
      & (img[:, :, 2] > 85)
      & ((img[:, :, 0] - img[:, :, 2]) > 35)
  )
  # Bridge thin dark grid lines (2..4px) and piece rows so the entire wood board
  # forms one contiguous vertical span, immune to UI buttons above/below.
  row_mask = ndimage.binary_closing(wood.mean(axis=1) > 0.35, structure=np.ones(25))
  labeled_r, n_runs = ndimage.label(row_mask)
  best_run = max(range(1, n_runs + 1), key=lambda k: int((labeled_r == k).sum()))
  ys = np.where(labeled_r == best_run)[0]
  y_top, y_bot = int(ys[0]), int(ys[-1])
  xs = np.where(wood[y_top:y_bot, :].mean(axis=0) > 0.40)[0]
  x_left, x_right = int(xs[0]), int(xs[-1])

  board_w = x_right - x_left
  board_h = y_bot - y_top
  gray = img.mean(axis=2)

  # Find vertical grid lines using median vertically across upper half of board
  # (immune to pieces on individual rows; inner 7 columns 1..7 are exact).
  y_band0 = int(y_top + 0.15 * board_h)
  y_band1 = int(y_top + 0.45 * board_h)
  v_prof = np.median(gray[y_band0:y_band1, x_left:x_right], axis=0)
  peaks_x, _ = find_peaks(-v_prof, distance=int(board_w * 0.08), prominence=8.0)
  xs_lines = np.array([x_left + p for p in peaks_x], dtype=np.float64)
  if len(xs_lines) >= 9:
    mid_x = xs_lines[1:8]
    cols = np.arange(1, 8, dtype=np.float64)
  else:
    mid_x = xs_lines
    cols = np.arange(len(xs_lines), dtype=np.float64)
  dx, x0 = np.polyfit(cols, mid_x, 1)

  # Detect unobstructed horizontal grid lines across the central columns.
  # Rows 2, 3, 4 (above river) and 5, 6, 7 (below river) always expose clean
  # dark horizontal lines; the river gap (row 4 -> 5) is ~4-6px wider than dy.
  h_prof = np.median(
      gray[y_top:y_bot, int(x_left + 0.12 * board_w) : int(x_right - 0.12 * board_w)],
      axis=1,
  )
  peaks_y, _ = find_peaks(-h_prof, distance=int(dx * 0.78), prominence=10.0)
  ys_cand = [float(y_top + p) for p in peaks_y]

  board_mid_y = (y_top + y_bot) / 2.0
  best_seq: list[float] | None = None
  best_err = 1e9
  for i in range(len(ys_cand) - 5):
    seq = ys_cand[i : i + 6]
    diffs = [seq[k + 1] - seq[k] for k in range(5)]
    if all(dx * 0.90 <= d <= dx * 1.10 for d in diffs):
      river_center = (seq[2] + seq[3]) / 2.0
      # Prefer sequence whose river is centered in the board and slightly wider.
      err = abs(river_center - board_mid_y)
      if err < best_err:
        best_err = err
        best_seq = seq

  if best_seq is not None:
    y2, _, y4, y5, _, y7 = best_seq
    dy_top = (y4 - y2) / 2.0
    dy_bot = (y7 - y5) / 2.0
    row_ys = [y4 - (4 - r) * dy_top for r in range(5)] + [
        y5 + (r - 5) * dy_bot for r in range(5, 10)
    ]
  else:
    # Fallback uniform grid if horizontal lines are obscured.
    y0_est = y_top + 0.575 * dx
    row_ys = [y0_est + r * dx for r in range(10)]

  return float(x0), float(dx), row_ys


def refine_circular_piece(
    img: np.ndarray, cx: float, cy: float, step: float
) -> tuple[float, float, float]:
  """Finds exact (center_x, center_y, radius) of a circular piece via radial Sobel edge score."""
  half = int(round(step * 0.66))
  ix, iy = int(round(cx)), int(round(cy))
  patch = img[iy - half : iy + half, ix - half : ix + half]
  ph, pw, _ = patch.shape
  gray = 0.299 * patch[:, :, 0] + 0.587 * patch[:, :, 1] + 0.114 * patch[:, :, 2]

  # Gradient magnitude emphasizes the sharp circular bevel boundary of the piece.
  gx = ndimage.sobel(gray, axis=1)
  gy = ndimage.sobel(gray, axis=0)
  gmag = np.hypot(gx, gy)

  # Sample upper/side arcs (-165 deg to +15 deg, avoiding bottom-right drop shadow)
  # to maximize radial edge alignment.
  angles = np.linspace(-math.pi * 0.92, math.pi * 0.08, 72)
  cos_a = np.cos(angles)
  sin_a = np.sin(angles)

  best_score = -1.0
  best_dx, best_dy, best_r = 0.0, 0.0, step * 0.452

  # Coarse-to-fine search around grid intersection.
  r_min = step * 0.425
  r_max = step * 0.478
  for r in np.linspace(r_min, r_max, 23):
    for ddy in np.linspace(-8.0, 8.0, 9):
      for ddx in np.linspace(-8.0, 8.0, 9):
        xs = np.clip(np.round(half + ddx + r * cos_a).astype(int), 0, pw - 1)
        ys = np.clip(np.round(half + ddy + r * sin_a).astype(int), 0, ph - 1)
        score = float(gmag[ys, xs].mean())
        if score > best_score:
          best_score = score
          best_dx, best_dy, best_r = float(ddx), float(ddy), float(r)

  # Fine 1px polish around coarse optimum.
  c_dx, c_dy, c_r = best_dx, best_dy, best_r
  for r in np.linspace(c_r - 1.5, c_r + 1.5, 7):
    for ddy in np.linspace(c_dy - 2.0, c_dy + 2.0, 5):
      for ddx in np.linspace(c_dx - 2.0, c_dx + 2.0, 5):
        xs = np.clip(np.round(half + ddx + r * cos_a).astype(int), 0, pw - 1)
        ys = np.clip(np.round(half + ddy + r * sin_a).astype(int), 0, ph - 1)
        score = float(gmag[ys, xs].mean())
        if score > best_score:
          best_score = score
          best_dx, best_dy, best_r = float(ddx), float(ddy), float(r)

  return cx + best_dx, cy + best_dy, best_r


def extract_circular_piece(
    img: np.ndarray,
    cx: float,
    cy: float,
    step: float,
    fixed_radius: float | None = None,
    out_size: int = 160,
) -> tuple[Image.Image, float]:
  """Extracts a circular 3D chess piece with crisp anti-aliased rim and clean drop shadow."""
  rcx, rcy, detected_r = refine_circular_piece(img, cx, cy, step)
  radius = fixed_radius if fixed_radius is not None else detected_r

  # Slightly trim 1.0px inside outer rim to eliminate any 1px wood-halo fringe.
  cut_r = radius - 0.8
  half = int(math.ceil(radius + 8))
  ix, iy = int(round(rcx)), int(round(rcy))
  sub_x = rcx - ix
  sub_y = rcy - iy

  patch = img[iy - half : iy + half, ix - half : ix + half].copy()
  ph, pw, _ = patch.shape
  yy, xx = np.mgrid[0:ph, 0:pw]
  dist = np.hypot(xx - (half + sub_x), yy - (half + sub_y))

  # Crisp 1.8px anti-aliased alpha transition at cut_r.
  alpha = np.clip((cut_r + 0.9 - dist) / 1.8, 0.0, 1.0)

  rgba = np.zeros((ph, pw, 4), dtype=np.uint8)
  rgba[:, :, :3] = np.clip(np.round(patch), 0, 255).astype(np.uint8)
  rgba[:, :, 3] = np.clip(np.round(alpha * 255.0), 0, 255).astype(np.uint8)

  # Crop tightly around the circle (2 * cut_r + 4px) before resizing to uniform diameter.
  crop_half = int(math.ceil(cut_r + 2))
  x0 = max(0, half - crop_half)
  y0 = max(0, half - crop_half)
  x1 = min(pw, half + crop_half)
  y1 = min(ph, half + crop_half)
  disc = Image.fromarray(rgba[y0:y1, x0:x1], mode="RGBA")

  # Place disc at exact consistent diameter (88% of 160px = 141px) with subtle neutral shadow.
  disc_diam = int(round(out_size * 0.88))
  disc_resized = disc.resize((disc_diam, disc_diam), Image.Resampling.LANCZOS)

  canvas = Image.new("RGBA", (out_size, out_size), (0, 0, 0, 0))
  # Subtle soft neutral drop shadow shifted slightly down-right.
  shadow = Image.new("RGBA", (out_size, out_size), (0, 0, 0, 0))
  sdraw = ImageDraw.Draw(shadow)
  sx0 = (out_size - disc_diam) // 2 + 2
  sy0 = (out_size - disc_diam) // 2 + 4
  sdraw.ellipse((sx0, sy0, sx0 + disc_diam, sy0 + disc_diam), fill=(0, 0, 0, 88))
  shadow = shadow.filter(ImageFilter.GaussianBlur(radius=3.5))
  canvas.alpha_composite(shadow)

  px = (out_size - disc_diam) // 2
  py = (out_size - disc_diam) // 2 - 1
  canvas.alpha_composite(disc_resized, (px, py))
  return canvas, detected_r


def synthesize_circular_hidden(
    base_piece: Image.Image, style: str, is_red: bool
) -> Image.Image:
  """Creates a matching face-down hidden piece for a circular extracted set.

  Keeps 100% of the real extracted 3D bevel, rim, and inner ring, replaces only
  the central glyph with sampled real surface texture + matching style motif.
  """
  arr = np.array(base_piece).astype(np.float32)
  size = arr.shape[0]
  cx = (size - 1) / 2.0
  cy = (size - 1) / 2.0 - 1.0
  yy, xx = np.mgrid[0:size, 0:size]
  dist = np.hypot(xx - cx, yy - cy)

  # Sample real face color (excluding bright/gold/white calligraphy glyph strokes).
  luma = 0.299 * arr[:, :, 0] + 0.587 * arr[:, :, 1] + 0.114 * arr[:, :, 2]
  inner = (dist < size * 0.30) & (arr[:, :, 3] > 240)
  if style == "song_coin":
    # Bronze/copper coin face is darker than the raised light-bronze calligraphy.
    face_mask = inner & (luma < np.percentile(luma[inner], 55))
    fill_r = size * 0.402
    accent = (196, 152, 108, 225) if is_red else (164, 162, 128, 225)
  elif style == "forest_stone":
    # Terracotta / dark slate stone face is darker than ivory calligraphy.
    face_mask = inner & (luma < np.percentile(luma[inner], 60))
    fill_r = size * 0.355
    accent = (224, 198, 178, 200) if is_red else (196, 206, 204, 200)
  elif style == "beacon_gold":
    # Deep crimson/ebony lacquer face is much darker than gold calligraphy.
    face_mask = inner & (luma < np.percentile(luma[inner], 55))
    fill_r = size * 0.345
    accent = (232, 196, 120, 230) if is_red else (228, 198, 128, 230)
  else:
    face_mask = inner
    fill_r = size * 0.30
    accent = (220, 200, 160, 210)

  face_rgb = np.median(arr[face_mask, :3], axis=0)
  rng = np.random.default_rng((101 if is_red else 202) + len(style))
  grain_c = ndimage.gaussian_filter(rng.normal(0.0, 6.5, (size, size)), sigma=3.0)
  grain_f = ndimage.gaussian_filter(rng.normal(0.0, 3.0, (size, size)), sigma=1.0)
  # Subtle concave/convex lighting matching top-left illumination.
  light = ((cx - xx) * 0.08 + (cy - yy) * 0.08)
  blend = np.clip((fill_r - dist) / 3.0, 0.0, 1.0)
  for ch in range(3):
    target = np.clip(face_rgb[ch] + grain_c + grain_f + light, 0.0, 255.0)
    arr[:, :, ch] = arr[:, :, ch] * (1.0 - blend) + target * blend

  out = Image.fromarray(np.clip(np.round(arr), 0, 255).astype(np.uint8), mode="RGBA")

  # Draw style-authentic emblem at 2x supersampling.
  scale = 2
  ss = size * scale
  ov = Image.new("RGBA", (ss, ss), (0, 0, 0, 0))
  draw = ImageDraw.Draw(ov)
  scx, scy = cx * scale, cy * scale

  if style == "song_coin":
    # Classic Song Dynasty ancient coin square-hole relief + subtle corner dots.
    r_ring = ss * 0.22
    draw.ellipse((scx - r_ring, scy - r_ring, scx + r_ring, scy + r_ring), outline=accent, width=4)
    sq = ss * 0.085
    dark_hole = (int(face_rgb[0] * 0.55), int(face_rgb[1] * 0.55), int(face_rgb[2] * 0.55), 255)
    draw.rectangle((scx - sq, scy - sq, scx + sq, scy + sq), fill=dark_hole, outline=accent, width=5)
    for ang_deg in [0, 90, 180, 270]:
      rad = math.radians(ang_deg)
      dx_p = math.cos(rad) * ss * 0.155
      dy_p = math.sin(rad) * ss * 0.155
      draw.ellipse((scx + dx_p - 4, scy + dy_p - 4, scx + dx_p + 4, scy + dy_p + 4), fill=accent)
  elif style == "forest_stone":
    # Zen stone garden concentric ripple rings + subtle leaf diamond.
    for frac, w in [(0.23, 4), (0.16, 3), (0.09, 3)]:
      r = ss * frac
      draw.ellipse((scx - r, scy - r, scx + r, scy + r), outline=accent, width=w)
    draw.ellipse((scx - 5, scy - 5, scx + 5, scy + 5), fill=accent)
  elif style == "beacon_gold":
    # Gilded 8-point beacon armor emblem.
    r_out = ss * 0.21
    r_in = ss * 0.105
    pts: list[tuple[float, float]] = []
    for k in range(16):
      ang = k * math.pi / 8.0 - math.pi / 2.0
      rad = r_out if k % 2 == 0 else r_in
      pts.append((scx + math.cos(ang) * rad, scy + math.sin(ang) * rad))
    draw.polygon(pts, outline=accent, width=4)
    r_mid = ss * 0.065
    draw.ellipse((scx - r_mid, scy - r_mid, scx + r_mid, scy + r_mid), outline=accent, width=4)

  out.alpha_composite(ov.resize((size, size), Image.Resampling.LANCZOS))
  return out


def refine_wudang_center(patch: np.ndarray, is_red: bool) -> tuple[float, float]:
  """Refines piece center within a square patch using its ink core centroid."""
  h, w, _ = patch.shape
  yy, xx = np.mgrid[0:h, 0:w]
  r0, c0 = h / 2.0, w / 2.0
  search = np.hypot(xx - c0, yy - r0) < (w * 0.42)
  r, g, b = patch[:, :, 0], patch[:, :, 1], patch[:, :, 2]
  if is_red:
    core = search & (r > 95) & (g < 85) & ((r - g) > 45)
  else:
    core = search & (r < 85) & (g < 85) & (b < 85)
  if core.sum() < 100:
    return c0, r0
  filled = ndimage.binary_fill_holes(core)
  cy, cx = ndimage.center_of_mass(filled)
  return float(cx), float(cy)


def extract_wudang_piece(
    img: np.ndarray, cx: float, cy: float, step: float, is_red: bool, out_size: int = 160
) -> Image.Image:
  """Extracts a single Wudang ink-wash piece with smooth anti-aliased alpha."""
  half = int(round(step * 0.56))
  ix, iy = int(round(cx)), int(round(cy))
  raw = img[iy - half : iy + half, ix - half : ix + half].copy()
  rcx, rcy = refine_wudang_center(raw, is_red)
  ix2 = int(round(cx + (rcx - half)))
  iy2 = int(round(cy + (rcy - half)))
  half_out = int(round(step * 0.53))
  patch = img[iy2 - half_out : iy2 + half_out, ix2 - half_out : ix2 + half_out].copy()

  ph, pw, _ = patch.shape
  yy, xx = np.mgrid[0:ph, 0:pw]
  dist = np.hypot(xx - (pw - 1) / 2.0, yy - (ph - 1) / 2.0)

  r_solid = step * 0.392
  r_max = step * 0.505
  r, g, b = patch[:, :, 0], patch[:, :, 1], patch[:, :, 2]
  rb = r - b
  gb = g - b
  luma = 0.299 * r + 0.587 * g + 0.114 * b

  if is_red:
    red_excess = (r - g) - 1.25 * np.maximum(gb, 0.0)
    sat_warm = np.maximum(rb, 0.0)
    crimson_alpha = np.clip((red_excess - 6.0) / 28.0, 0.0, 1.0)
    white_rim = (
        (dist < step * 0.465) & (luma > 165.0) & (sat_warm < 55.0)
    ).astype(np.float32) * np.clip((58.0 - sat_warm) / 22.0, 0.0, 1.0)
    raw_alpha = np.maximum(crimson_alpha, white_rim)
    is_wood_grid = (gb > 20.0) & (red_excess < 12.0) & (luma < 195.0)
    raw_alpha = np.where(is_wood_grid, raw_alpha * 0.15, raw_alpha)
  else:
    neutral_alpha = np.clip((74.0 - rb - 10.0) / 48.0, 0.0, 1.0)
    dark_alpha = np.clip((125.0 - luma) / 55.0, 0.0, 1.0)
    raw_alpha = np.maximum(neutral_alpha, dark_alpha)
    is_wood_grid = (rb > 40.0) & (gb > 20.0) & (luma > 105.0)
    raw_alpha = np.where(is_wood_grid, 0.0, raw_alpha)

  alpha = np.where(dist <= r_solid, 1.0, raw_alpha)
  radial_fade = np.clip((r_max - dist) / (step * 0.025), 0.0, 1.0)
  alpha = np.where(dist <= r_solid, 1.0, alpha * radial_fade)

  fg_mask = ndimage.binary_fill_holes(alpha > 0.12)
  labeled, _ = ndimage.label(fg_mask)
  center_label = labeled[ph // 2, pw // 2]
  if center_label > 0:
    keep_soft = ndimage.gaussian_filter(
        ndimage.binary_dilation(labeled == center_label, iterations=1).astype(np.float32),
        sigma=0.9,
    )
    alpha = alpha * np.clip(keep_soft * 1.4, 0.0, 1.0)

  alpha = np.clip(np.where(dist <= r_solid, 1.0, ndimage.gaussian_filter(alpha, sigma=0.6)), 0.0, 1.0)

  wood_bg = np.array([214.0, 181.0, 138.0], dtype=np.float32)
  out_rgb = patch.copy()
  fringe = (alpha > 0.02) & (alpha < 0.98) & (dist > r_solid)
  if np.any(fringe):
    a_col = alpha[fringe, None]
    denom = np.maximum(a_col, 0.25)
    out_rgb[fringe] = np.clip(
        (patch[fringe] - (1.0 - a_col) * wood_bg[None, :]) / denom, 0.0, 255.0
    )

  rgba = np.zeros((ph, pw, 4), dtype=np.uint8)
  rgba[:, :, :3] = np.clip(np.round(out_rgb), 0, 255).astype(np.uint8)
  rgba[:, :, 3] = np.clip(np.round(alpha * 255.0), 0, 255).astype(np.uint8)

  target_inner = int(round(out_size * 0.96))
  resized = Image.fromarray(rgba, mode="RGBA").resize((target_inner, target_inner), Image.Resampling.LANCZOS)
  canvas = Image.new("RGBA", (out_size, out_size), (0, 0, 0, 0))
  offset = (out_size - target_inner) // 2
  canvas.paste(resized, (offset, offset), resized)
  return canvas


def synthesize_wudang_hidden(base_piece: Image.Image, is_red: bool) -> Image.Image:
  """Synthesizes Wudang ink hidden piece preserving authentic outer brush rim."""
  arr = np.array(base_piece).astype(np.float32)
  size = arr.shape[0]
  c = (size - 1) / 2.0
  cy_disc = c - size * 0.022
  yy, xx = np.mgrid[0:size, 0:size]
  dist_disc = np.hypot(xx - c, yy - cy_disc)

  inner_zone = dist_disc < (size * 0.34)
  luma = 0.299 * arr[:, :, 0] + 0.587 * arr[:, :, 1] + 0.114 * arr[:, :, 2]
  ink_pixels = arr[inner_zone & (luma < 115.0), :3]
  median_ink = np.median(ink_pixels, axis=0) if len(ink_pixels) > 20 else (
      np.array([138.0, 42.0, 40.0]) if is_red else np.array([34.0, 36.0, 38.0])
  )

  rng = np.random.default_rng(42 if is_red else 99)
  noise_c = ndimage.gaussian_filter(rng.normal(0.0, 11.0, (size, size)), sigma=3.5)
  noise_f = ndimage.gaussian_filter(rng.normal(0.0, 5.0, (size, size)), sigma=1.2)
  radial_shade = -10.0 * np.clip((dist_disc / (size * 0.36)) ** 2, 0.0, 1.0) + 4.0
  blend = np.clip((size * 0.355 - dist_disc) / 3.2, 0.0, 1.0)
  for ch in range(3):
    target = np.clip(median_ink[ch] + noise_c + noise_f + radial_shade, 0.0, 255.0)
    arr[:, :, ch] = arr[:, :, ch] * (1.0 - blend) + target * blend

  out = Image.fromarray(np.clip(np.round(arr), 0, 255).astype(np.uint8), mode="RGBA")
  scale = 2
  ss = size * scale
  ov = Image.new("RGBA", (ss, ss), (0, 0, 0, 0))
  draw = ImageDraw.Draw(ov)
  scx, scy = ss / 2.0, cy_disc * scale
  R = ss * 0.215
  ink_white = (238, 234, 224, 232)
  dark_fill = tuple(int(v) for v in median_ink) + (255,)
  draw.ellipse((scx - R, scy - R, scx + R, scy + R), outline=ink_white, width=6)
  draw.pieslice((scx - R, scy - R, scx + R, scy + R), start=-90, end=90, fill=ink_white)
  hr = R / 2.0
  draw.ellipse((scx - hr, scy - R, scx + hr, scy), fill=ink_white)
  draw.ellipse((scx - hr, scy, scx + hr, scy + R), fill=dark_fill)
  er = R * 0.165
  draw.ellipse((scx - er, scy - hr - er, scx + er, scy - hr + er), fill=dark_fill)
  draw.ellipse((scx - er, scy + hr - er, scx + er, scy + hr + er), fill=ink_white)
  draw.ellipse((scx - R, scy - R, scx + R, scy + R), outline=ink_white, width=6)
  out.alpha_composite(ov.resize((size, size), Image.Resampling.LANCZOS))
  return out


def make_preview_sheet(pieces: dict[str, Image.Image], out_path: Path) -> None:
  """Builds a preview sheet on both dark and wood backgrounds."""
  order = [
      "r_general", "r_advisor", "r_elephant", "r_horse",
      "r_chariot", "r_cannon", "r_soldier", "r_hidden",
      "b_general", "b_advisor", "b_elephant", "b_horse",
      "b_chariot", "b_cannon", "b_soldier", "b_hidden",
  ]
  cell = 176
  cols, rows = 8, 2
  sheet = Image.new("RGBA", (cols * cell, rows * cell * 2 + 24), (24, 26, 30, 255))
  wood_bg = Image.new("RGBA", (cols * cell, rows * cell), (214, 181, 138, 255))
  sheet.paste(wood_bg, (0, rows * cell + 24))
  for y_off in (0, rows * cell + 24):
    for idx, name in enumerate(order):
      im = pieces[name]
      px = (idx % cols) * cell + (cell - im.width) // 2
      py = y_off + (idx // cols) * cell + (cell - im.height) // 2
      sheet.alpha_composite(im, (px, py))
  out_path.parent.mkdir(parents=True, exist_ok=True)
  sheet.save(out_path)


def extract_set(
    input_path: Path,
    output_dir: Path,
    style: str,
    hidden_input_path: Path | None = None,
    preview_path: Path | None = None,
) -> None:
  """Extracts a complete 16-piece skin pack from reference screenshot(s)."""
  img = np.array(Image.open(input_path).convert("RGB")).astype(np.float32)
  x0, dx, row_ys = detect_grid(img)
  step = dx
  print(f"[{style}] grid: x0={x0:.2f}, dx={dx:.2f}, y0={row_ys[0]:.2f}, y4={row_ys[4]:.2f}, y5={row_ys[5]:.2f}, y9={row_ys[9]:.2f}")

  output_dir.mkdir(parents=True, exist_ok=True)
  extracted: dict[str, Image.Image] = {}

  if style == "wudang_ink":
    for name, (row, col) in PIECE_SLOTS.items():
      im = extract_wudang_piece(img, x0 + col * dx, row_ys[row], step, is_red=name.startswith("r_"))
      im.save(output_dir / f"{name}.png")
      extracted[name] = im
    r_hid = synthesize_wudang_hidden(extracted["r_advisor"], is_red=True)
    b_hid = synthesize_wudang_hidden(extracted["b_advisor"], is_red=False)
  else:
    # First measure median radius on the 4 isolated pieces (cannons & soldiers)
    # for rock-solid uniform diameter across all 14 pieces!
    sample_radii: list[float] = []
    for iso_name in ("b_cannon", "b_soldier", "r_soldier", "r_cannon"):
      r_idx, c_idx = PIECE_SLOTS[iso_name]
      _, _, rad = refine_circular_piece(img, x0 + c_idx * dx, row_ys[r_idx], step)
      sample_radii.append(rad)
    uniform_r = float(np.median(sample_radii))
    print(f"[{style}] uniform radius={uniform_r:.2f}px (samples={[round(v, 1) for v in sample_radii]})")

    for name, (row, col) in PIECE_SLOTS.items():
      im, _ = extract_circular_piece(
          img, x0 + col * dx, row_ys[row], step, fixed_radius=uniform_r
      )
      im.save(output_dir / f"{name}.png")
      extracted[name] = im

    if hidden_input_path is not None and hidden_input_path.exists():
      h_img = np.array(Image.open(hidden_input_path).convert("RGB")).astype(np.float32)
      hx0, hdx, h_row_ys = detect_grid(h_img)
      hstep = hdx
      hr_list = []
      for _, (hr, hc) in HIDDEN_SLOTS.items():
        _, _, hrad = refine_circular_piece(h_img, hx0 + hc * hdx, h_row_ys[hr], hstep)
        hr_list.append(hrad)
      h_uniform_r = float(np.median(hr_list))
      r_hid, _ = extract_circular_piece(
          h_img,
          hx0 + HIDDEN_SLOTS["r_hidden"][1] * hdx,
          h_row_ys[HIDDEN_SLOTS["r_hidden"][0]],
          hstep,
          fixed_radius=h_uniform_r,
      )
      b_hid, _ = extract_circular_piece(
          h_img,
          hx0 + HIDDEN_SLOTS["b_hidden"][1] * hdx,
          h_row_ys[HIDDEN_SLOTS["b_hidden"][0]],
          hstep,
          fixed_radius=h_uniform_r,
      )
    else:
      r_hid = synthesize_circular_hidden(extracted["r_advisor"], style=style, is_red=True)
      b_hid = synthesize_circular_hidden(extracted["b_advisor"], style=style, is_red=False)

  r_hid.save(output_dir / "r_hidden.png")
  b_hid.save(output_dir / "b_hidden.png")
  extracted["r_hidden"] = r_hid
  extracted["b_hidden"] = b_hid

  if preview_path is not None:
    make_preview_sheet(extracted, preview_path)


def main() -> None:
  parser = argparse.ArgumentParser(description="Extract 1:1 pieces from reference screenshots.")
  parser.add_argument("--all", action="store_true", help="Extract all 5 reference piece sets.")
  parser.add_argument("--repo-root", default=str(Path(__file__).resolve().parent.parent))
  parser.add_argument("--preview-dir", default="", help="Optional folder for preview sheets.")
  parser.add_argument("--input", default="")
  parser.add_argument("--output-dir", default="")
  parser.add_argument("--style", default="wudang_ink")
  parser.add_argument("--hidden-input", default="")
  parser.add_argument("--preview", default="")
  args = parser.parse_args()

  if args.all:
    root = Path(args.repo_root)
    pieces_out = root / "web-client" / "public" / "assets" / "skins" / "pieces"
    prev_dir = Path(args.preview_dir) if args.preview_dir else None

    jobs = [
        (
            "classic_wood",
            root / "ref" / "1.jpg",
            root / "ref" / "2.jpg",
            pieces_out / "piece_classic_wood",
        ),
        (
            "song_coin",
            root / "ref" / "pieces" / "微信图片_20261127175141.jpg",
            None,
            pieces_out / "piece_song_coin",
        ),
        (
            "forest_stone",
            root / "ref" / "pieces" / "微信图片_20261127180027.jpg",
            None,
            pieces_out / "piece_forest_stone",
        ),
        (
            "beacon_gold",
            root / "ref" / "pieces" / "微信图片_20261127180900.jpg",
            None,
            pieces_out / "piece_beacon_gold",
        ),
        (
            "wudang_ink",
            root / "ref" / "pieces" / "微信图片_20261127180931.jpg",
            None,
            pieces_out / "piece_wudang_ink",
        ),
    ]
    for style, src, hidden_src, dst in jobs:
      prev = (prev_dir / f"{style}_preview.png") if prev_dir else None
      extract_set(src, dst, style=style, hidden_input_path=hidden_src, preview_path=prev)
    print("All 5 reference piece sets extracted successfully!")
    return

  extract_set(
      Path(args.input),
      Path(args.output_dir),
      style=args.style,
      hidden_input_path=Path(args.hidden_input) if args.hidden_input else None,
      preview_path=Path(args.preview) if args.preview else None,
  )


if __name__ == "__main__":
  main()
