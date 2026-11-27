#!/usr/bin/env python3
"""Generates high-resolution static PNG board & piece skin packs for Xiangqi Arena.

Produces:
- 3 original board packs (`board_classic_wood`, `board_blue_porcelain`, `board_jade_gold`)
- 7 Tiantian Xiangqi 1:1 reference board packs from `ref/board/`:
  * `board_peony_garden`    (游园惊梦, 175100.jpg)
  * `board_gilded_years`    (鎏金岁月, 175306.jpg)
  * `board_dragon_tiantan`  (龙腾天坛, 175535.jpg)
  * `board_shadow_puppet`   (皮影戏,   175819.jpg)
  * `board_cinnabar_dragon` (朱漆雕龙, 180203.jpg)
  * `board_wudang_ink`      (问道武当, 180439.jpg)
  * `board_pangu_stone`     (盘古开天, 180719.jpg)
- 3 original piece packs (`piece_classic_wood`, `piece_emerald_jade`, `piece_obsidian_iron`)
- 4 Tiantian Xiangqi 1:1 reference piece packs from `ref/pieces/`:
  * `piece_song_coin`       (宋韵通宝, 175141.jpg)
  * `piece_forest_stone`    (林间石径, 180027.jpg)
  * `piece_beacon_gold`     (烽火棋驹, 180900.jpg)
  * `piece_wudang_ink`      (墨染武当, 180931.jpg)

All boards strictly adhere to 1080x1200 (PAD_X=96, PAD_Y=96, STEP_X=111, STEP_Y=112)
and all pieces strictly adhere to 160x160 transparent RGBA (2x supersampled at 320x320).
"""

from __future__ import annotations

import math
import os
import random
from dataclasses import dataclass
from pathlib import Path
from typing import Optional, Tuple

import numpy as np
from PIL import Image, ImageChops, ImageDraw, ImageFilter, ImageFont

ROOT_DIR = Path(__file__).resolve().parent.parent
SKINS_ROOT = ROOT_DIR / "web-client" / "public" / "assets" / "skins"

# 2x HiDPI board matching Canvas logical 540x600 (padX=48, padY=48).
# Grid intersections sit on exact integer pixels: stepX=111, stepY=112.
BOARD_W = 1080
BOARD_H = 1200
PAD_X = 96
PAD_Y = 96
STEP_X = (BOARD_W - 2 * PAD_X) // 8  # 111
STEP_Y = (BOARD_H - 2 * PAD_Y) // 9  # 112

PIECE_SIZE = 160
PIECE_SUPER = 2  # Render at 320x320 then LANCZOS downsample for silky AA.

FONTS_DIR = Path(r"C:\Windows\Fonts")

RED_GLYPHS = {
    "general": "帥",
    "advisor": "仕",
    "elephant": "相",
    "horse": "馬",
    "chariot": "車",
    "cannon": "炮",
    "soldier": "兵",
}

BLACK_GLYPHS = {
    "general": "將",
    "advisor": "士",
    "elephant": "象",
    "horse": "馬",
    "chariot": "車",
    "cannon": "炮",
    "soldier": "卒",
}

STAR_COORDS = [
    (2, 1), (2, 7), (7, 1), (7, 7),
    (3, 0), (3, 2), (3, 4), (3, 6), (3, 8),
    (6, 0), (6, 2), (6, 4), (6, 6), (6, 8),
]


def load_font(candidates: list[str], size: int) -> ImageFont.FreeTypeFont:
    """Loads the first available TrueType font from Windows Fonts."""
    for name in candidates:
        path = FONTS_DIR / name
        if path.exists():
            return ImageFont.truetype(str(path), size=size)
    return ImageFont.load_default()  # type: ignore[return-value]


def clamp_byte(v: float) -> int:
    return max(0, min(255, int(round(v))))


def lerp_rgb_np(
    c1: Tuple[int, int, int], c2: Tuple[int, int, int], t: np.ndarray
) -> np.ndarray:
    """Vectorized RGB interpolation returning float32 array (..., 3)."""
    tc = np.clip(t, 0.0, 1.0)[..., None]
    a = np.array(c1, dtype=np.float32)
    b = np.array(c2, dtype=np.float32)
    return a + (b - a) * tc


def lerp3_rgb_np(
    dark: Tuple[int, int, int],
    mid: Tuple[int, int, int],
    light: Tuple[int, int, int],
    t: np.ndarray,
) -> np.ndarray:
    """Piecewise-linear 3-stop RGB ramp for t in [0, 1]."""
    tc = np.clip(t, 0.0, 1.0)
    lo = lerp_rgb_np(dark, mid, tc * 2.0)
    hi = lerp_rgb_np(mid, light, (tc - 0.5) * 2.0)
    return np.where((tc < 0.5)[..., None], lo, hi)


def fbm_noise(h: int, w: int, seed: int, octaves: Tuple[Tuple[int, float], ...]) -> np.ndarray:
    """Fast multi-octave smooth value noise in [0, 1] using bilinear upsampling."""
    rng = np.random.default_rng(seed)
    acc = np.zeros((h, w), dtype=np.float32)
    total_w = 0.0
    for grid_sz, weight in octaves:
        gh = max(2, grid_sz)
        gw = max(2, int(round(grid_sz * (w / h))))
        low = rng.random((gh, gw), dtype=np.float32)
        pil = Image.fromarray((low * 255.0).astype(np.uint8), mode="L").resize(
            (w, h), Image.Resampling.BICUBIC
        )
        acc += (np.asarray(pil, dtype=np.float32) / 255.0) * weight
        total_w += weight
    return np.clip(acc / max(total_w, 1e-6), 0.0, 1.0)


# =============================================================================
# BOARD PALETTES & RENDERERS
# =============================================================================

@dataclass(frozen=True)
class BoardPalette:
    asset_key: str
    base_light: Tuple[int, int, int]
    base_mid: Tuple[int, int, int]
    base_dark: Tuple[int, int, int]
    frame_outer: Tuple[int, int, int]
    frame_highlight: Tuple[int, int, int]
    frame_shadow: Tuple[int, int, int]
    grid_line: Tuple[int, int, int]
    outer_border: Tuple[int, int, int]
    star_line: Tuple[int, int, int]
    river_text: Tuple[int, int, int]
    texture_mode: str
    river_font_candidates: Tuple[str, ...] = ("STKAITI.TTF", "simkai.ttf", "SIMLI.TTF")
    river_font_size: int = 68
    grid_highlight: Optional[Tuple[int, int, int]] = None
    grid_highlight_alpha: int = 0
    river_shadow: Optional[Tuple[int, int, int]] = None
    river_glow: Optional[Tuple[int, int, int]] = None
    subtle_stars: bool = False


BOARD_PALETTES = [
    # --- Original 3 shop boards (preserved intact) ---
    BoardPalette(
        asset_key="board_classic_wood",
        base_light=(226, 198, 154),
        base_mid=(214, 181, 134),
        base_dark=(195, 158, 110),
        frame_outer=(168, 128, 84),
        frame_highlight=(234, 210, 168),
        frame_shadow=(128, 92, 56),
        grid_line=(112, 80, 50),
        outer_border=(96, 66, 39),
        star_line=(116, 84, 54),
        river_text=(100, 74, 48),
        texture_mode="wood",
    ),
    BoardPalette(
        asset_key="board_blue_porcelain",
        base_light=(241, 246, 250),
        base_mid=(227, 236, 245),
        base_dark=(208, 221, 236),
        frame_outer=(46, 84, 138),
        frame_highlight=(248, 251, 255),
        frame_shadow=(32, 62, 108),
        grid_line=(42, 78, 134),
        outer_border=(31, 60, 108),
        star_line=(54, 92, 148),
        river_text=(38, 72, 126),
        texture_mode="porcelain",
    ),
    BoardPalette(
        asset_key="board_jade_gold",
        base_light=(36, 46, 44),
        base_mid=(26, 35, 34),
        base_dark=(18, 25, 25),
        frame_outer=(124, 102, 58),
        frame_highlight=(166, 140, 86),
        frame_shadow=(11, 16, 16),
        grid_line=(176, 148, 88),
        outer_border=(198, 168, 102),
        star_line=(184, 156, 94),
        river_text=(206, 178, 114),
        texture_mode="jade",
    ),
    # --- 7 Tiantian Xiangqi 1:1 Reference Boards ---
    # 1. 游园惊梦 (175100.jpg): Suzhou marble courtyard + slate-blue side bands
    BoardPalette(
        asset_key="board_peony_garden",
        base_light=(226, 227, 224),
        base_mid=(213, 214, 211),
        base_dark=(194, 196, 194),
        frame_outer=(96, 100, 102),
        frame_highlight=(242, 244, 243),
        frame_shadow=(112, 116, 118),
        grid_line=(124, 129, 133),
        outer_border=(96, 104, 114),
        star_line=(134, 139, 143),
        river_text=(92, 100, 108),
        texture_mode="peony_garden",
        river_font_candidates=("STKAITI.TTF", "simkai.ttf"),
        river_font_size=72,
        grid_highlight=(246, 248, 247),
        grid_highlight_alpha=120,
        subtle_stars=True,
    ),
    # 2. 鎏金岁月 (175306.jpg): Obsidian ebony lacquer + luminous brushed gold lines & filigree
    BoardPalette(
        asset_key="board_gilded_years",
        base_light=(56, 52, 43),
        base_mid=(39, 36, 30),
        base_dark=(24, 22, 19),
        frame_outer=(74, 68, 52),
        frame_highlight=(124, 108, 72),
        frame_shadow=(14, 13, 11),
        grid_line=(184, 156, 86),
        outer_border=(204, 174, 96),
        star_line=(172, 144, 78),
        river_text=(218, 188, 104),
        texture_mode="gilded_years",
        river_font_candidates=("STKAITI.TTF", "simkai.ttf"),
        river_font_size=74,
        river_shadow=(16, 14, 10),
        river_glow=(178, 146, 68),
        subtle_stars=True,
    ),
    # 3. 龙腾天坛 (175535.jpg): Imperial cream parchment + carved antique gold dragon-scale margins
    BoardPalette(
        asset_key="board_dragon_tiantan",
        base_light=(238, 229, 206),
        base_mid=(224, 211, 184),
        base_dark=(202, 186, 154),
        frame_outer=(124, 98, 58),
        frame_highlight=(234, 214, 162),
        frame_shadow=(88, 66, 36),
        grid_line=(138, 100, 48),
        outer_border=(120, 84, 38),
        star_line=(146, 108, 56),
        river_text=(136, 88, 28),
        texture_mode="dragon_tiantan",
        river_font_candidates=("STKAITI.TTF", "simkai.ttf"),
        river_font_size=74,
        river_glow=(235, 208, 144),
        subtle_stars=True,
    ),
    # 4. 皮影戏 (175819.jpg): Backlit lantern-glow parchment + walnut pleated puppet-stage frame
    BoardPalette(
        asset_key="board_shadow_puppet",
        base_light=(249, 224, 156),
        base_mid=(228, 185, 118),
        base_dark=(178, 126, 68),
        frame_outer=(74, 34, 14),
        frame_highlight=(138, 76, 38),
        frame_shadow=(38, 16, 6),
        grid_line=(92, 48, 22),
        outer_border=(72, 36, 14),
        star_line=(104, 58, 28),
        river_text=(72, 34, 14),
        texture_mode="shadow_puppet",
        river_font_candidates=("STKAITI.TTF", "simkai.ttf"),
        river_font_size=74,
        river_glow=(246, 214, 138),
        subtle_stars=True,
    ),
    # 5. 朱漆雕龙 (180203.jpg): Imperial cinnabar carved lacquer + champagne-gold grid + gold corners
    BoardPalette(
        asset_key="board_cinnabar_dragon",
        base_light=(168, 82, 62),
        base_mid=(146, 66, 48),
        base_dark=(116, 46, 32),
        frame_outer=(112, 34, 22),
        frame_highlight=(194, 96, 70),
        frame_shadow=(68, 18, 12),
        grid_line=(212, 164, 108),
        outer_border=(222, 174, 116),
        star_line=(202, 154, 100),
        river_text=(218, 172, 112),
        texture_mode="cinnabar_dragon",
        river_font_candidates=("STKAITI.TTF", "simkai.ttf"),
        river_font_size=74,
        river_shadow=(88, 26, 18),
        subtle_stars=True,
    ),
    # 6. 问道武当 (180439.jpg): Xuan paper scroll + misty sumi-ink mountains + dry-brush ink border
    BoardPalette(
        asset_key="board_wudang_ink",
        base_light=(241, 240, 234),
        base_mid=(231, 230, 224),
        base_dark=(214, 214, 208),
        frame_outer=(34, 38, 37),
        frame_highlight=(245, 244, 240),
        frame_shadow=(164, 168, 166),
        grid_line=(74, 79, 77),
        outer_border=(40, 44, 43),
        star_line=(86, 92, 90),
        river_text=(30, 34, 33),
        texture_mode="wudang_ink",
        river_font_candidates=("STKAITI.TTF", "simkai.ttf"),
        river_font_size=76,
        subtle_stars=True,
    ),
    # 7. 盘古开天 (180719.jpg): Primordial carved bluestone tablet + rock cracks + chiseled cliff border
    BoardPalette(
        asset_key="board_pangu_stone",
        base_light=(154, 158, 153),
        base_mid=(130, 134, 131),
        base_dark=(102, 106, 104),
        frame_outer=(58, 62, 60),
        frame_highlight=(186, 190, 182),
        frame_shadow=(38, 42, 40),
        grid_line=(48, 53, 51),
        outer_border=(38, 43, 41),
        star_line=(56, 61, 59),
        river_text=(38, 42, 41),
        texture_mode="pangu_stone",
        river_font_candidates=("SIMLI.TTF", "STKAITI.TTF"),
        river_font_size=74,
        grid_highlight=(178, 182, 177),
        grid_highlight_alpha=95,
        river_glow=(172, 176, 170),
        subtle_stars=True,
    ),
]


def _make_xy_grids() -> Tuple[np.ndarray, np.ndarray]:
    y = np.linspace(0.0, 1.0, BOARD_H, dtype=np.float32)[:, None]
    x = np.linspace(0.0, 1.0, BOARD_W, dtype=np.float32)[None, :]
    return x, y


def _draw_dragon_cloud_medallion(
    img: Image.Image,
    cx: int,
    cy: int,
    radius: int,
    light_col: Tuple[int, int, int, int],
    dark_col: Tuple[int, int, int, int],
) -> None:
    """Draws an intricate classical Chinese coiled-cloud & imperial medallion watermark."""
    overlay = Image.new("RGBA", img.size, (0, 0, 0, 0))
    d = ImageDraw.Draw(overlay, "RGBA")

    # Concentric ornamental rings
    for frac, w in ((1.0, 5), (0.93, 3), (0.72, 3), (0.44, 3)):
        r = radius * frac
        d.ellipse([cx - r, cy - r, cx + r, cy + r], outline=dark_col, width=w)
        d.ellipse([cx - r - 2, cy - r - 2, cx + r - 2, cy + r - 2], outline=light_col, width=max(2, w - 1))

    # Scrolling dragon/ruyi cloud spirals around outer & inner rings
    for ring_frac, count, amp in ((0.83, 12, 18), (0.58, 8, 22)):
        r_mid = radius * ring_frac
        for k in range(count):
            a0 = (k / count) * math.tau
            a1 = ((k + 1) / count) * math.tau
            pts = []
            for s in range(21):
                t = s / 20.0
                ang = a0 + (a1 - a0) * t
                rr = r_mid + math.sin(t * math.tau) * amp
                pts.append((cx + math.cos(ang) * rr, cy + math.sin(ang) * rr))
            d.line(pts, fill=dark_col, width=5, joint="curve")
            pts_hi = [(px - 2, py - 2) for px, py in pts]
            d.line(pts_hi, fill=light_col, width=3, joint="curve")
            # Cloud head curls
            for frac, sign in ((0.25, 1.0), (0.75, -1.0)):
                ang = a0 + (a1 - a0) * frac
                rc = r_mid + sign * amp * 0.65
                px_c = cx + math.cos(ang) * rc
                py_c = cy + math.sin(ang) * rc
                cr = amp * 0.45
                d.ellipse([px_c - cr, py_c - cr, px_c + cr, py_c + cr], outline=light_col, width=3)

    # Central S-coiled dragon/taiji body motif
    for sign in (-1.0, 1.0):
        pts = []
        for s in range(40):
            t = s / 39.0
            ang = t * math.pi * 1.65 + (0.0 if sign > 0 else math.pi)
            rr = radius * (0.08 + 0.30 * t)
            pts.append((cx + math.cos(ang) * rr, cy + math.sin(ang) * rr))
        d.line(pts, fill=dark_col, width=8, joint="curve")
        d.line([(px - 2, py - 2) for px, py in pts], fill=light_col, width=4, joint="curve")

    overlay = overlay.filter(ImageFilter.GaussianBlur(radius=1.2))
    img.paste(Image.alpha_composite(img.convert("RGBA"), overlay).convert("RGB"))


def _decorate_peony_garden_frame(img: Image.Image, pal: BoardPalette) -> None:
    """Suzhou white-stone courtyard tile shading + slate-blue vertical side bands (175100.jpg)."""
    draw = ImageDraw.Draw(img, "RGBA")
    rng = random.Random(175100)

    # Subtle per-square courtyard stone tile variation inside the grid
    for r in range(9):
        if r == 4:  # keep river clean & bright
            continue
        for c in range(8):
            x0 = PAD_X + c * STEP_X + 2
            y0 = PAD_Y + r * STEP_Y + 2
            x1 = x0 + STEP_X - 4
            y1 = y0 + STEP_Y - 4
            delta = rng.randint(-6, 5)
            col = (255, 255, 255, abs(delta) * 4) if delta > 0 else (90, 96, 102, abs(delta) * 4)
            draw.rectangle([x0, y0, x1, y1], fill=col)

    # Outer pale stone slab rim & shadow
    draw.rectangle([0, 0, BOARD_W - 1, BOARD_H - 1], outline=(82, 86, 90, 235), width=8)
    draw.rectangle([8, 8, BOARD_W - 9, BOARD_H - 9], outline=(244, 246, 245, 210), width=6)
    draw.rectangle([16, 16, BOARD_W - 17, BOARD_H - 17], outline=(156, 160, 164, 150), width=3)

    # Signature vertical slate-blue side bands running along left & right margins
    band_col = (94, 108, 126, 232)
    band_dark = (62, 74, 90, 225)
    band_hi = (140, 154, 170, 160)
    y0, y1 = PAD_Y - 26, PAD_Y + 9 * STEP_Y + 26
    for bx0, bx1 in ((44, 62), (BOARD_W - 62, BOARD_W - 44)):
        draw.rectangle([bx0, y0, bx1, y1], fill=band_col, outline=band_dark, width=2)
        draw.line([(bx0 + 3, y0 + 2), (bx0 + 3, y1 - 2)], fill=band_hi, width=2)

    # Delicate stone corner moldings top & bottom
    for by in (44, BOARD_H - 48):
        draw.line([(44, by), (BOARD_W - 44, by)], fill=(124, 130, 136, 145), width=3)


def _apply_relief_border(
    img: Image.Image,
    border_w: int,
    height_map: np.ndarray,
    dark_col: Tuple[int, int, int],
    mid_col: Tuple[int, int, int],
    light_col: Tuple[int, int, int],
    accent_col: Optional[Tuple[int, int, int]] = None,
    accent_mask: Optional[np.ndarray] = None,
) -> None:
    """Renders a 3D bump-lit carved relief frame around the perimeter of `img`."""
    arr = np.asarray(img, dtype=np.float32).copy()
    h, w = BOARD_H, BOARD_W

    # Directional lighting (top-left light source) via finite differences
    gx = np.zeros_like(height_map)
    gy = np.zeros_like(height_map)
    gx[:, 1:-1] = (height_map[:, 2:] - height_map[:, :-2]) * 0.5
    gy[1:-1, :] = (height_map[2:, :] - height_map[:-2, :]) * 0.5
    shade = np.clip(0.46 + (height_map - 0.5) * 0.55 - (gx * 2.8 + gy * 3.1), 0.0, 1.0)
    relief_rgb = lerp3_rgb_np(dark_col, mid_col, light_col, shade)

    if accent_col is not None and accent_mask is not None:
        am = np.clip(accent_mask, 0.0, 1.0)[..., None]
        acc = np.array(accent_col, dtype=np.float32) * (0.55 + shade[..., None] * 0.85)
        relief_rgb = relief_rgb * (1.0 - am) + acc * am

    # Distance from nearest board edge
    yy, xx = np.mgrid[0:h, 0:w].astype(np.float32)
    edge_dist = np.minimum(np.minimum(xx, w - 1 - xx), np.minimum(yy, h - 1 - yy))
    mask = np.clip((border_w - edge_dist) / 2.5, 0.0, 1.0)[..., None]
    out = arr * (1.0 - mask) + relief_rgb * mask
    img.paste(Image.fromarray(np.clip(out, 0, 255).astype(np.uint8), mode="RGB"))


def _decorate_gilded_years_frame(img: Image.Image, pal: BoardPalette) -> None:
    """Nocturnal obsidian woven relief + antique gold cloud-filigree margin frame (175306.jpg)."""
    overlay = Image.new("RGBA", img.size, (0, 0, 0, 0))
    draw = ImageDraw.Draw(overlay, "RGBA")

    # Subtle dark diamond-brocade embossed strip at top/bottom margins
    for y_band in (range(20, 74, 14), range(BOARD_H - 74, BOARD_H - 20, 14)):
        for yy in y_band:
            for xx in range(36, BOARD_W - 36, 20):
                draw.polygon(
                    [(xx, yy - 5), (xx + 8, yy), (xx, yy + 5), (xx - 8, yy)],
                    outline=(96, 84, 56, 48),
                )

    # Soft dark rounded bronze outer bevel
    for i in range(16):
        alpha = int(170 * (1.0 - i / 16.0))
        draw.rectangle([i, i, BOARD_W - 1 - i, BOARD_H - 1 - i], outline=(62, 56, 44, alpha), width=1)
    draw.rectangle([4, 4, BOARD_W - 5, BOARD_H - 5], outline=(114, 98, 64, 175), width=2)

    # Delicate layered gold cloud-scroll (祥云) filigree wisps & subtle lantern shimmer on side margins
    rng = random.Random(175306)
    for side_x, sgn in ((28, 1.0), (BOARD_W - 28, -1.0)):
        for cy in (230, 480, 720, 970):
            # Subtle warm golden aura glow behind side cloud flourish
            draw.ellipse([side_x - 24, cy - 68, side_x + 24, cy + 68], fill=(186, 152, 68, 22))
            # Layered cloud scroll curls
            for dy_off, rad in ((-34, 12), (0, 16), (34, 12)):
                cx_c = side_x + sgn * (4 if dy_off == 0 else -2)
                cy_c = cy + dy_off
                draw.arc([cx_c - rad, cy_c - rad, cx_c + rad, cy_c + rad], start=30, end=310, fill=(204, 174, 96, 110), width=2)
                draw.arc([cx_c - rad + 4, cy_c - rad + 4, cx_c + rad - 4, cy_c + rad - 4], start=110, end=350, fill=(232, 204, 124, 95), width=2)
            # Fine gold dust motes
            for _ in range(12):
                gx = side_x + rng.uniform(-22, 22)
                gy = cy + rng.uniform(-75, 75)
                gr = rng.uniform(0.9, 2.2)
                draw.ellipse([gx - gr, gy - gr, gx + gr, gy + gr], fill=(228, 198, 118, rng.randint(50, 140)))

    # Crisp outer antique-gold hairline frame around the board
    m = 56
    draw.rectangle([m, m, BOARD_W - m, BOARD_H - m], outline=(186, 156, 84, 180), width=3)
    draw.rectangle([m + 6, m + 6, BOARD_W - m - 6, BOARD_H - m - 6], outline=(144, 118, 62, 115), width=1)
    img.paste(Image.alpha_composite(img.convert("RGBA"), overlay).convert("RGB"))


def _decorate_dragon_tiantan_frame(img: Image.Image, pal: BoardPalette) -> None:
    """Imperial cream parchment + 3D relief-carved bronze-gold dragon-scale frame (175535.jpg)."""
    _draw_dragon_cloud_medallion(
        img,
        BOARD_W // 2,
        BOARD_H // 2,
        radius=275,
        light_col=(246, 238, 214, 70),
        dark_col=(184, 164, 126, 56),
    )

    # Procedural 3D carved dragon-scale + rolling cloud relief heightmap around 0..60px border
    yy, xx = np.mgrid[0:BOARD_H, 0:BOARD_W].astype(np.float32)
    noise = fbm_noise(BOARD_H, BOARD_W, 175535, ((12, 0.35), (36, 0.35), (108, 0.30)))
    # Interlocking dragon-scale wave pattern (staggered scalloped ridges)
    sx = xx / 26.0
    sy = yy / 22.0
    row_shift = (np.floor(sy) % 2) * 0.5
    fx = (sx + row_shift) % 1.0 - 0.5
    fy = sy % 1.0 - 0.35
    scale_dome = np.clip(1.0 - (fx * fx * 3.0 + fy * fy * 2.2), 0.0, 1.0)
    # Swirling baroque cloud-vine modulation layered with scales
    swirl = np.sin(xx * 0.055 + np.sin(yy * 0.045) * 2.4) * 0.5 + 0.5
    hmap = np.clip(scale_dome * 0.52 + swirl * 0.28 + noise * 0.26, 0.0, 1.0)

    border_w = 58
    _apply_relief_border(
        img,
        border_w=border_w,
        height_map=hmap,
        dark_col=(94, 74, 42),
        mid_col=(168, 146, 96),
        light_col=(236, 216, 156),
    )

    draw = ImageDraw.Draw(img, "RGBA")
    draw.rectangle([0, 0, BOARD_W - 1, BOARD_H - 1], outline=(86, 66, 34, 250), width=6)
    draw.rectangle([6, 6, BOARD_W - 7, BOARD_H - 7], outline=(238, 218, 158, 220), width=3)
    draw.rectangle([border_w, border_w, BOARD_W - border_w, BOARD_H - border_w], outline=(108, 78, 38, 240), width=4)
    draw.rectangle([border_w + 5, border_w + 5, BOARD_W - border_w - 5, BOARD_H - border_w - 5], outline=(240, 222, 168, 185), width=2)


def _decorate_shadow_puppet_frame(img: Image.Image, pal: BoardPalette) -> None:
    """Dark lacquered walnut wooden puppet-stage frame + pleated vertical side curtains (175819.jpg)."""
    draw = ImageDraw.Draw(img, "RGBA")

    bw_x = 68
    bw_y = 48
    draw.rectangle([0, 0, BOARD_W, bw_y], fill=(68, 30, 12, 255))
    draw.rectangle([0, BOARD_H - bw_y, BOARD_W, BOARD_H], fill=(68, 30, 12, 255))
    draw.rectangle([0, 0, bw_x, BOARD_H], fill=(64, 27, 10, 255))
    draw.rectangle([BOARD_W - bw_x, 0, BOARD_W, BOARD_H], fill=(64, 27, 10, 255))

    # Subtle horizontal lacquered wood grain ribs on top & bottom rails
    for y_rail in (14, 26, 36, BOARD_H - 36, BOARD_H - 26, BOARD_H - 14):
        draw.line([(bw_x, y_rail), (BOARD_W - bw_x, y_rail)], fill=(96, 46, 20, 130), width=2)
        draw.line([(bw_x, y_rail + 2), (BOARD_W - bw_x, y_rail + 2)], fill=(38, 14, 5, 160), width=2)

    # Pleated vertical bamboo/stage-curtain ribs on left & right edges (signature of 175819.jpg)
    for start_x in (8, BOARD_W - bw_x + 4):
        for i in range(6):
            rx = start_x + i * 9
            draw.rectangle([rx, bw_y - 10, rx + 4, BOARD_H - bw_y + 10], fill=(116, 56, 24, 232))
            draw.line([(rx + 1, bw_y - 10), (rx + 1, BOARD_H - bw_y + 10)], fill=(166, 98, 48, 165), width=1)
            draw.line([(rx + 5, bw_y - 10), (rx + 5, BOARD_H - bw_y + 10)], fill=(34, 12, 4, 238), width=2)
        for ty in (190, 440, 760, 1010):
            draw.rectangle([start_x - 2, ty - 4, start_x + 54, ty + 4], fill=(182, 124, 56, 178), outline=(44, 18, 6, 215), width=1)

    draw.rectangle([0, 0, BOARD_W - 1, BOARD_H - 1], outline=(38, 16, 6, 255), width=8)
    draw.rectangle([7, 7, BOARD_W - 8, BOARD_H - 8], outline=(146, 82, 40, 195), width=3)
    draw.rectangle([bw_x, bw_y, BOARD_W - bw_x, BOARD_H - bw_y], outline=(48, 20, 8, 240), width=4)

    for i in range(1, 18):
        a = int(85 * (1.0 - i / 18.0))
        draw.rectangle(
            [bw_x + i, bw_y + i, BOARD_W - bw_x - i, BOARD_H - bw_y - i],
            outline=(56, 24, 8, a),
            width=1,
        )


def _decorate_cinnabar_dragon_frame(img: Image.Image, pal: BoardPalette) -> None:
    """3D carved cinnabar lacquer (剔红雕漆) relief border + gold corner mounts + dragon medallion (180203.jpg)."""
    _draw_dragon_cloud_medallion(
        img,
        BOARD_W // 2,
        BOARD_H // 2,
        radius=295,
        light_col=(186, 94, 70, 72),
        dark_col=(96, 30, 20, 68),
    )

    # Procedural carved cinnabar lacquer (剔红) cloud-vine relief heightmap
    yy, xx = np.mgrid[0:BOARD_H, 0:BOARD_W].astype(np.float32)
    n1 = fbm_noise(BOARD_H, BOARD_W, 180203, ((14, 0.35), (42, 0.35), (120, 0.30)))
    # Intertwining scrolling peony-cloud lacquer carvings
    vine1 = np.sin(xx * 0.075 + np.cos(yy * 0.065) * 2.8)
    vine2 = np.cos(yy * 0.075 - np.sin(xx * 0.065) * 2.8)
    carved = np.abs(vine1 * vine2)
    hmap = np.clip((1.0 - carved) * 0.56 + n1 * 0.44, 0.0, 1.0)

    bw = 62
    _apply_relief_border(
        img,
        border_w=bw,
        height_map=hmap,
        dark_col=(68, 15, 10),
        mid_col=(138, 38, 26),
        light_col=(204, 78, 54),
    )

    draw = ImageDraw.Draw(img, "RGBA")
    draw.rectangle([0, 0, BOARD_W - 1, BOARD_H - 1], outline=(68, 15, 10, 255), width=6)
    draw.rectangle([bw, bw, BOARD_W - bw, BOARD_H - bw], outline=(76, 18, 12, 240), width=4)
    draw.rectangle([bw + 4, bw + 4, BOARD_W - bw - 4, BOARD_H - bw - 4], outline=(218, 170, 106, 195), width=2)

    # Antique gilded-brass corner protector brackets (包金护角) at all 4 corners
    gold_fill = (212, 172, 92, 248)
    gold_hi = (246, 220, 144, 240)
    gold_sh = (118, 82, 28, 245)
    arm = 70
    thick = 16
    corners = [
        (0, 0, 1, 1),
        (BOARD_W - 1, 0, -1, 1),
        (0, BOARD_H - 1, 1, -1),
        (BOARD_W - 1, BOARD_H - 1, -1, -1),
    ]
    for cx0, cy0, dx, dy in corners:
        h_box = [min(cx0, cx0 + dx * arm), min(cy0, cy0 + dy * thick), max(cx0, cx0 + dx * arm), max(cy0, cy0 + dy * thick)]
        v_box = [min(cx0, cx0 + dx * thick), min(cy0, cy0 + dy * arm), max(cx0, cx0 + dx * thick), max(cy0, cy0 + dy * arm)]
        draw.rectangle(h_box, fill=gold_fill, outline=gold_sh, width=2)
        draw.rectangle(v_box, fill=gold_fill, outline=gold_sh, width=2)
        draw.line([(cx0 + dx * 4, cy0 + dy * 4), (cx0 + dx * (arm - 4), cy0 + dy * 4)], fill=gold_hi, width=2)
        draw.line([(cx0 + dx * 4, cy0 + dy * 4), (cx0 + dx * 4, cy0 + dy * (arm - 4))], fill=gold_hi, width=2)


def _decorate_wudang_ink_frame(img: Image.Image, pal: BoardPalette) -> None:
    """Misty sumi-ink mountain wash + smooth hand-brushed dry-ink (飞白) border (180439.jpg)."""
    wash = Image.new("RGBA", img.size, (0, 0, 0, 0))
    wdraw = ImageDraw.Draw(wash, "RGBA")

    # Distant misty mountain peaks across lower third & upper-right horizon
    for base_y, amp, freq, phase, alpha in (
        (260, 105, 0.0046, 0.7, 34),
        (345, 72, 0.0066, 2.2, 24),
        (900, 130, 0.0042, 1.3, 40),
        (1005, 90, 0.0060, 3.8, 30),
    ):
        pts = [(0, BOARD_H)] if base_y > 600 else [(0, 0)]
        for x in range(0, BOARD_W + 16, 16):
            y = base_y - (
                math.sin(x * freq + phase) * amp
                + math.sin(x * freq * 2.3 + phase * 1.7) * (amp * 0.35)
                + math.cos(x * freq * 0.5) * (amp * 0.25)
            )
            pts.append((x, y))
        pts.append((BOARD_W, BOARD_H if base_y > 600 else 0))
        wdraw.polygon(pts, fill=(96, 104, 102, alpha))

    # Soft cloud wash wisps near river & corners
    for cx, cy, rx, ry, a in (
        (180, 600, 220, 60, 32),
        (890, 600, 220, 60, 28),
        (860, 190, 240, 84, 28),
        (220, 1020, 260, 90, 28),
    ):
        wdraw.ellipse([cx - rx, cy - ry, cx + rx, cy + ry], fill=(124, 132, 130, a))

    wash = wash.filter(ImageFilter.GaussianBlur(radius=22))
    img.paste(Image.alpha_composite(img.convert("RGBA"), wash).convert("RGB"))

    # Smooth continuous organic dry-brush (飞白) calligraphic ink frame via numpy mask
    yy, xx = np.mgrid[0:BOARD_H, 0:BOARD_W].astype(np.float32)
    bnoise = fbm_noise(BOARD_H, BOARD_W, 180439, ((18, 0.35), (60, 0.35), (180, 0.30)))
    bristle = fbm_noise(BOARD_H, BOARD_W, 180440, ((40, 0.40), (140, 0.60)))

    bx0, by0 = 36.0, 42.0
    bx1, by1 = BOARD_W - 36.0, BOARD_H - 42.0

    # Organic hand-drawn wobble along each of the 4 ink brush strokes
    wob_top = np.sin(xx * 0.017) * 2.4 + np.sin(xx * 0.049) * 1.2 + (bnoise - 0.5) * 4.5
    wob_bot = np.sin(xx * 0.019 + 1.4) * 2.4 + np.cos(xx * 0.053) * 1.2 + (bnoise - 0.5) * 4.5
    wob_lft = np.sin(yy * 0.016 + 0.8) * 2.4 + np.sin(yy * 0.047) * 1.2 + (bnoise - 0.5) * 4.5
    wob_rgt = np.sin(yy * 0.018 + 2.3) * 2.4 + np.cos(yy * 0.051) * 1.2 + (bnoise - 0.5) * 4.5

    # Variable brush stroke half-width (4..7.5px) with feathered dry-brush edges
    half_w = 4.4 + (bnoise * 3.0)
    d_top = np.where((xx >= bx0 - 16) & (xx <= bx1 + 16), np.abs(yy - (by0 + wob_top)), 999.0)
    d_bot = np.where((xx >= bx0 - 16) & (xx <= bx1 + 16), np.abs(yy - (by1 + wob_bot)), 999.0)
    d_lft = np.where((yy >= by0 - 16) & (yy <= by1 + 16), np.abs(xx - (bx0 + wob_lft)), 999.0)
    d_rgt = np.where((yy >= by0 - 16) & (yy <= by1 + 16), np.abs(xx - (bx1 + wob_rgt)), 999.0)

    d_min = np.minimum(np.minimum(d_top, d_bot), np.minimum(d_lft, d_rgt))
    core = np.clip((half_w - d_min) / 2.2, 0.0, 1.0)
    # Feibai dry-brush gaps on outer half of stroke
    feibai = np.clip(0.55 + bristle * 0.75, 0.0, 1.0)
    outer_wash = np.clip((half_w + 5.0 - d_min) / 6.5, 0.0, 1.0) * 0.24 * bristle
    ink_alpha = np.clip(core * feibai * 0.94 + outer_wash, 0.0, 0.96)

    ink_rgba = np.zeros((BOARD_H, BOARD_W, 4), dtype=np.uint8)
    ink_rgba[..., 0] = 24
    ink_rgba[..., 1] = 28
    ink_rgba[..., 2] = 27
    ink_rgba[..., 3] = np.clip(ink_alpha * 255.0, 0, 255).astype(np.uint8)
    ink_layer = Image.fromarray(ink_rgba, mode="RGBA")

    # Add tasteful temple-eave ink accent & tiny calligraphic ink droplets
    idraw = ImageDraw.Draw(ink_layer, "RGBA")
    eave_pts = [(748, 41), (842, 35), (930, 32), (1002, 22), (968, 42), (758, 45)]
    idraw.polygon(eave_pts, fill=(26, 30, 29, 215))
    rng = random.Random(180439)
    for _ in range(42):
        edge = rng.randint(0, 3)
        if edge == 0:
            sx, sy = rng.uniform(bx0, bx1), by0 + rng.uniform(-16, 16)
        elif edge == 1:
            sx, sy = rng.uniform(bx0, bx1), by1 + rng.uniform(-16, 16)
        elif edge == 2:
            sx, sy = bx0 + rng.uniform(-16, 16), rng.uniform(by0, by1)
        else:
            sx, sy = bx1 + rng.uniform(-16, 16), rng.uniform(by0, by1)
        sr = rng.uniform(1.0, 2.8)
        idraw.ellipse([sx - sr, sy - sr, sx + sr, sy + sr], fill=(32, 36, 35, rng.randint(80, 185)))

    img.paste(Image.alpha_composite(img.convert("RGBA"), ink_layer).convert("RGB"))


def _decorate_pangu_stone_frame(img: Image.Image, pal: BoardPalette) -> None:
    """Organic branching stone fissures + 3D ridge-lit rough-hewn basalt cliff border (180719.jpg)."""
    # 1. Realistic multi-segment jagged stone fissure cracks carved into the basalt tablet
    crack_overlay = Image.new("RGBA", img.size, (0, 0, 0, 0))
    cdraw = ImageDraw.Draw(crack_overlay, "RGBA")
    rng = random.Random(180719)

    def draw_fissure(start: Tuple[float, float], waypoints: list[Tuple[float, float]], base_w: float) -> None:
        pts = [start]
        cur = start
        for wp in waypoints:
            segs = 7
            for i in range(1, segs + 1):
                t = i / segs
                jx = rng.uniform(-7.5, 7.5) if i < segs else 0.0
                jy = rng.uniform(-7.5, 7.5) if i < segs else 0.0
                pts.append((cur[0] + (wp[0] - cur[0]) * t + jx, cur[1] + (wp[1] - cur[1]) * t + jy))
            cur = wp
        n = len(pts) - 1
        for i in range(n):
            frac = i / max(1, n - 1)
            taper = math.sin(frac * math.pi * 0.85 + 0.15)
            w_dark = max(1, int(round(base_w * taper)))
            p0, p1 = pts[i], pts[i + 1]
            cdraw.line([(p0[0] + 2, p0[1] + 2), (p1[0] + 2, p1[1] + 2)], fill=(182, 186, 180, int(125 * taper)), width=w_dark + 1)
            cdraw.line([p0, p1], fill=(32, 36, 35, int(220 * taper)), width=w_dark)

    draw_fissure((196, 102), [(234, 174), (218, 240), (266, 302)], 3.2)
    draw_fissure((674, 658), [(636, 720), (650, 774), (602, 836), (566, 916)], 3.8)
    draw_fissure((638, 722), [(698, 754), (748, 804)], 2.4)
    draw_fissure((158, 686), [(206, 738), (196, 796), (242, 852)], 2.6)
    draw_fissure((854, 242), [(810, 294), (824, 348)], 2.2)
    img.paste(Image.alpha_composite(img.convert("RGBA"), crack_overlay).convert("RGB"))

    # 2. Continuous 3D ridge-lit rough-hewn basalt cliff frame with mineral ochre strata
    n_coarse = fbm_noise(BOARD_H, BOARD_W, 180720, ((10, 0.45), (26, 0.35), (68, 0.20)))
    n_fine = fbm_noise(BOARD_H, BOARD_W, 180721, ((22, 0.35), (64, 0.35), (160, 0.30)))
    # Sharp ridged crags: 1 - |2*n - 1| creates authentic fractured stone cliff ridges!
    ridged = 1.0 - np.abs(n_coarse * 2.0 - 1.0)
    crag = np.clip((ridged ** 1.35) * 0.68 + n_fine * 0.36, 0.0, 1.0)
    ochre_vein = np.clip((n_coarse - 0.58) * 2.6, 0.0, 0.65)

    bw = 60
    _apply_relief_border(
        img,
        border_w=bw,
        height_map=crag,
        dark_col=(36, 41, 39),
        mid_col=(104, 110, 106),
        light_col=(188, 192, 184),
        accent_col=(154, 134, 88),
        accent_mask=ochre_vein,
    )

    # Inner chiseled shadow & dark stone ledge framing the playable slab
    ledge = Image.new("RGBA", img.size, (0, 0, 0, 0))
    ldraw = ImageDraw.Draw(ledge, "RGBA")
    for i in range(1, 16):
        a = int(125 * (1.0 - i / 16.0))
        ldraw.rectangle([bw + i, bw + i, BOARD_W - bw - i, BOARD_H - bw - i], outline=(26, 30, 29, a), width=1)
    ldraw.rectangle([bw, bw, BOARD_W - bw, BOARD_H - bw], outline=(32, 36, 35, 240), width=4)
    ldraw.rectangle([bw + 4, bw + 4, BOARD_W - bw - 4, BOARD_H - bw - 4], outline=(186, 190, 184, 130), width=2)
    ldraw.rectangle([0, 0, BOARD_W - 1, BOARD_H - 1], outline=(28, 32, 31, 245), width=4)
    img.paste(Image.alpha_composite(img.convert("RGBA"), ledge).convert("RGB"))


def make_board_texture(pal: BoardPalette) -> Image.Image:
    """Vectorized synthesis of board surface textures for all 10 themes."""
    seed = sum(ord(ch) * (i + 17) for i, ch in enumerate(pal.asset_key)) & 0xFFFFFFFF
    x, y = _make_xy_grids()
    dx = (x - 0.5) * 2.0
    dy = (y - 0.5) * 2.0
    r2 = dx * dx + dy * dy

    if pal.texture_mode == "wood":
        rng = random.Random(seed)
        plank_shifts = np.array([rng.uniform(-0.07, 0.07) for _ in range(7)], dtype=np.float32)
        xs = np.arange(BOARD_W, dtype=np.float32)
        ys = np.arange(BOARD_H, dtype=np.float32)
        plank_idx = np.minimum(6, (xs * 7 // BOARD_W).astype(np.int32))
        seam = np.where((xs.astype(np.int32) % (BOARD_W // 7)) < 2, -0.05, 0.0).astype(np.float32)
        w_sum = np.zeros(BOARD_W, dtype=np.float32)
        for _ in range(5):
            w_sum += np.sin(xs * rng.uniform(0.012, 0.032) + rng.uniform(0, math.tau)) * rng.uniform(0.4, 1.0)
        grain = np.sin(xs * 0.21 + w_sum * 1.4) * 0.5 + 0.5
        fine = np.sin(xs * 0.73 + w_sum * 2.2) * 0.5 + 0.5
        x_base = 0.45 + plank_shifts[plank_idx] + seam + (grain - 0.5) * 0.24 + (fine - 0.5) * 0.10

        drift = np.round(np.sin(ys * 0.0085) * 6.0 + np.sin(ys * 0.023) * 2.5).astype(np.int32)
        sx = (np.arange(BOARD_W)[None, :] + drift[:, None]) % BOARD_W
        v_grad = ((0.5 - y) * 0.10 + np.sin(y * math.pi * 3.0) * 0.03)
        t = x_base[sx] + v_grad - r2 * 0.06
        rgb = lerp3_rgb_np(pal.base_dark, pal.base_mid, pal.base_light, t)

    elif pal.texture_mode == "porcelain":
        dist = np.sqrt(((x - 0.45) * 1.4) ** 2 + ((y - 0.40) * 1.4) ** 2)
        cloud = np.sin(x * 14.0 + np.cos(y * 10.0)) * 0.03
        t = 0.85 - dist * 0.42 + cloud
        rgb = lerp_rgb_np(pal.base_dark, pal.base_light, t)

    elif pal.texture_mode == "jade":
        vein = np.sin((x * 6.0 + y * 4.5) * math.pi + np.sin(x * 16.0) * 0.6)
        mist = np.cos(y * 9.0 - x * 5.0) * 0.15
        t = 0.52 + vein * 0.16 + mist - r2 * 0.10
        rgb = lerp3_rgb_np(pal.base_dark, pal.base_mid, pal.base_light, t)

    elif pal.texture_mode == "peony_garden":
        # Fine Suzhou marble/limestone slab grain
        n = fbm_noise(BOARD_H, BOARD_W, seed, ((10, 0.35), (28, 0.30), (90, 0.20), (220, 0.15)))
        t = 0.58 + (n - 0.5) * 0.58 - r2 * 0.10
        rgb = lerp3_rgb_np(pal.base_dark, pal.base_mid, pal.base_light, t)

    elif pal.texture_mode == "gilded_years":
        # Rich nocturnal dark lacquer with warm top-center lantern glow & subtle dark wood grain
        n = fbm_noise(BOARD_H, BOARD_W, seed, ((8, 0.45), (24, 0.30), (80, 0.25)))
        lantern = np.exp(-(((x - 0.5) * 1.5) ** 2 + ((y - 0.38) * 1.25) ** 2))
        t = 0.28 + lantern * 0.48 + (n - 0.5) * 0.24 - r2 * 0.10
        rgb = lerp3_rgb_np(pal.base_dark, pal.base_mid, pal.base_light, t)

    elif pal.texture_mode == "dragon_tiantan":
        # Warm imperial ivory stone/parchment patina
        n = fbm_noise(BOARD_H, BOARD_W, seed, ((10, 0.40), (32, 0.30), (110, 0.30)))
        t = 0.62 + (n - 0.5) * 0.42 - r2 * 0.14
        rgb = lerp3_rgb_np(pal.base_dark, pal.base_mid, pal.base_light, t)

    elif pal.texture_mode == "shadow_puppet":
        # Radiant backlit oil-paper / cowhide lantern screen (strong warm center glow + toasted edges)
        n = fbm_noise(BOARD_H, BOARD_W, seed, ((12, 0.30), (42, 0.35), (140, 0.35)))
        glow = np.exp(-(((x - 0.5) * 1.35) ** 2 + ((y - 0.50) * 1.15) ** 2))
        fiber = np.sin(y * 190.0 + n * 4.0) * 0.015
        t = 0.16 + glow * 0.80 + (n - 0.5) * 0.18 + fiber
        rgb = lerp3_rgb_np(pal.base_dark, pal.base_mid, pal.base_light, t)

    elif pal.texture_mode == "cinnabar_dragon":
        # Satin imperial cinnabar vermilion lacquer
        n = fbm_noise(BOARD_H, BOARD_W, seed, ((8, 0.40), (28, 0.35), (96, 0.25)))
        t = 0.60 + (n - 0.5) * 0.34 - r2 * 0.20
        rgb = lerp3_rgb_np(pal.base_dark, pal.base_mid, pal.base_light, t)

    elif pal.texture_mode == "wudang_ink":
        # Crisp textured Xuan rice paper
        n = fbm_noise(BOARD_H, BOARD_W, seed, ((10, 0.35), (36, 0.35), (150, 0.30)))
        t = 0.68 + (n - 0.5) * 0.38 - r2 * 0.08
        rgb = lerp3_rgb_np(pal.base_dark, pal.base_mid, pal.base_light, t)

    elif pal.texture_mode == "pangu_stone":
        # Weathered basalt / bluestone slab with coarse mineral mottling
        n = fbm_noise(BOARD_H, BOARD_W, seed, ((8, 0.35), (24, 0.30), (72, 0.20), (190, 0.15)))
        t = 0.52 + (n - 0.5) * 0.85 - r2 * 0.12
        rgb = lerp3_rgb_np(pal.base_dark, pal.base_mid, pal.base_light, t)
    else:
        rgb = np.full((BOARD_H, BOARD_W, 3), pal.base_mid, dtype=np.float32)

    img = Image.fromarray(np.clip(rgb, 0, 255).astype(np.uint8), mode="RGB")
    img = img.filter(ImageFilter.GaussianBlur(radius=0.45))
    return img


def draw_board_bevel(img: Image.Image, pal: BoardPalette) -> None:
    """Adds theme-specific beveled or decorative outer frame."""
    if pal.texture_mode == "peony_garden":
        _decorate_peony_garden_frame(img, pal)
        return
    if pal.texture_mode == "gilded_years":
        _decorate_gilded_years_frame(img, pal)
        return
    if pal.texture_mode == "dragon_tiantan":
        _decorate_dragon_tiantan_frame(img, pal)
        return
    if pal.texture_mode == "shadow_puppet":
        _decorate_shadow_puppet_frame(img, pal)
        return
    if pal.texture_mode == "cinnabar_dragon":
        _decorate_cinnabar_dragon_frame(img, pal)
        return
    if pal.texture_mode == "wudang_ink":
        _decorate_wudang_ink_frame(img, pal)
        return
    if pal.texture_mode == "pangu_stone":
        _decorate_pangu_stone_frame(img, pal)
        return

    # Classic bevel for wood / porcelain / jade
    draw = ImageDraw.Draw(img, "RGBA")
    bevel = 14
    for i in range(bevel):
        alpha_hi = int(130 * (1.0 - i / bevel))
        alpha_sh = int(155 * (1.0 - i / bevel))
        draw.line([(i, i), (BOARD_W - 1 - i, i)], fill=(*pal.frame_highlight, alpha_hi))
        draw.line([(i, i), (i, BOARD_H - 1 - i)], fill=(*pal.frame_highlight, alpha_hi))
        draw.line([(i, BOARD_H - 1 - i), (BOARD_W - 1 - i, BOARD_H - 1 - i)], fill=(*pal.frame_shadow, alpha_sh))
        draw.line([(BOARD_W - 1 - i, i), (BOARD_W - 1 - i, BOARD_H - 1 - i)], fill=(*pal.frame_shadow, alpha_sh))
    draw.rectangle([0, 0, BOARD_W - 1, BOARD_H - 1], outline=(*pal.frame_outer, 230), width=2)


def draw_star_mark(
    draw: ImageDraw.ImageDraw,
    cx: int,
    cy: int,
    col_idx: int,
    color: Tuple[int, int, int],
    alpha: int = 230,
    arm: int = 18,
    width: int = 3,
) -> None:
    """Draws traditional Xiangqi corner crosshairs around cannon/soldier points."""
    gap = 9
    corners: list[Tuple[int, int]] = []
    if col_idx > 0:
        corners.extend([(-1, -1), (-1, 1)])
    if col_idx < 8:
        corners.extend([(1, -1), (1, 1)])
    fill = (*color, alpha)
    for dx, dy in corners:
        x0 = cx + dx * gap
        y0 = cy + dy * gap
        draw.line([(x0, y0), (x0 + dx * arm, y0)], fill=fill, width=width)
        draw.line([(x0, y0), (x0, y0 + dy * arm)], fill=fill, width=width)


def generate_board(pal: BoardPalette) -> Path:
    img = make_board_texture(pal)
    draw_board_bevel(img, pal)
    draw = ImageDraw.Draw(img, "RGBA")

    x_left = PAD_X
    x_right = PAD_X + 8 * STEP_X
    y_top = PAD_Y
    y_bottom = PAD_Y + 9 * STEP_Y
    y_river_top = PAD_Y + 4 * STEP_Y
    y_river_bot = PAD_Y + 5 * STEP_Y

    # Optional subtle engraved highlight or luminous gold glow behind grid lines
    if pal.texture_mode == "gilded_years":
        glow_layer = Image.new("RGBA", img.size, (0, 0, 0, 0))
        gdraw = ImageDraw.Draw(glow_layer, "RGBA")
        gcol = (206, 172, 82, 72)
        for r in range(10):
            y = PAD_Y + r * STEP_Y
            gdraw.line([(x_left, y), (x_right, y)], fill=gcol, width=7)
        for c in range(9):
            x = PAD_X + c * STEP_X
            if c in (0, 8):
                gdraw.line([(x, y_top), (x, y_bottom)], fill=gcol, width=7)
            else:
                gdraw.line([(x, y_top), (x, y_river_top)], fill=gcol, width=6)
                gdraw.line([(x, y_river_bot), (x, y_bottom)], fill=gcol, width=6)
        glow_layer = glow_layer.filter(ImageFilter.GaussianBlur(radius=3.5))
        img = Image.alpha_composite(img.convert("RGBA"), glow_layer).convert("RGB")
        draw = ImageDraw.Draw(img, "RGBA")

    if pal.grid_highlight and pal.grid_highlight_alpha > 0:
        hcol = (*pal.grid_highlight, pal.grid_highlight_alpha)
        for r in range(10):
            y = PAD_Y + r * STEP_Y + 2
            draw.line([(x_left + 1, y), (x_right + 1, y)], fill=hcol, width=2)
        for c in range(9):
            x = PAD_X + c * STEP_X + 2
            if c in (0, 8):
                draw.line([(x, y_top + 1), (x, y_bottom + 1)], fill=hcol, width=2)
            else:
                draw.line([(x, y_top + 1), (x, y_river_top + 1)], fill=hcol, width=2)
                draw.line([(x, y_river_bot + 1), (x, y_bottom + 1)], fill=hcol, width=2)

    # Outer double frame around the 9x10 grid
    inset = 16
    if pal.texture_mode != "wudang_ink":
        draw.rectangle(
            [x_left - inset, y_top - inset, x_right + inset, y_bottom + inset],
            outline=(*pal.outer_border, 225),
            width=6,
        )
        draw.rectangle(
            [x_left - inset + 8, y_top - inset + 8, x_right + inset - 8, y_bottom + inset - 8],
            outline=(*pal.outer_border, 150),
            width=2,
        )
    else:
        # Wudang ink uses a sleeker single ink hairline around the grid inside the dry-brush frame
        draw.rectangle(
            [x_left - 12, y_top - 12, x_right + 12, y_bottom + 12],
            outline=(*pal.outer_border, 175),
            width=3,
        )

    # 10 horizontal lines
    for r in range(10):
        y = PAD_Y + r * STEP_Y
        width = 4 if r in (0, 9) else 3
        draw.line([(x_left, y), (x_right, y)], fill=(*pal.grid_line, 232), width=width)

    # 9 vertical lines (inner 7 broken across Chu River / Han Border)
    for c in range(9):
        x = PAD_X + c * STEP_X
        if c in (0, 8):
            draw.line([(x, y_top), (x, y_bottom)], fill=(*pal.grid_line, 232), width=4)
        else:
            draw.line([(x, y_top), (x, y_river_top)], fill=(*pal.grid_line, 232), width=3)
            draw.line([(x, y_river_bot), (x, y_bottom)], fill=(*pal.grid_line, 232), width=3)

    # Palace diagonals
    for top_r in (0, 7):
        px1 = PAD_X + 3 * STEP_X
        px2 = PAD_X + 5 * STEP_X
        py1 = PAD_Y + top_r * STEP_Y
        py2 = PAD_Y + (top_r + 2) * STEP_Y
        draw.line([(px1, py1), (px2, py2)], fill=(*pal.grid_line, 205), width=3)
        draw.line([(px2, py1), (px1, py2)], fill=(*pal.grid_line, 205), width=3)

    # Star marks on cannon & soldier positions
    star_alpha = 155 if pal.subtle_stars else 230
    star_arm = 15 if pal.subtle_stars else 18
    star_w = 2 if pal.subtle_stars else 3
    for r, c in STAR_COORDS:
        draw_star_mark(draw, PAD_X + c * STEP_X, PAD_Y + r * STEP_Y, c, pal.star_line, star_alpha, star_arm, star_w)

    # River calligraphy ("楚 河" / "漢 界") using full-CJK font
    river_font = load_font(list(pal.river_font_candidates), size=pal.river_font_size)
    river_y = (y_river_top + y_river_bot) // 2
    left_x = PAD_X + int(2.05 * STEP_X)
    right_x = PAD_X + int(5.95 * STEP_X)

    for text_x, label in ((left_x, "楚 河"), (right_x, "漢 界")):
        if pal.river_glow:
            draw.text(
                (text_x, river_y + 2),
                label,
                font=river_font,
                fill=(*pal.river_glow, 95),
                anchor="mm",
                stroke_width=3,
                stroke_fill=(*pal.river_glow, 70),
            )
        if pal.river_shadow:
            draw.text(
                (text_x + 2, river_y + 3),
                label,
                font=river_font,
                fill=(*pal.river_shadow, 195),
                anchor="mm",
                stroke_width=2,
                stroke_fill=(*pal.river_shadow, 130),
            )
        draw.text(
            (text_x, river_y),
            label,
            font=river_font,
            fill=(*pal.river_text, 232),
            anchor="mm",
            stroke_width=1,
            stroke_fill=(*pal.river_text, 110),
        )

    out_dir = SKINS_ROOT / "boards" / pal.asset_key
    out_dir.mkdir(parents=True, exist_ok=True)
    out_path = out_dir / "board.png"
    img.save(out_path, format="PNG", optimize=True)
    return out_path


# =============================================================================
# PIECE PALETTES & RENDERERS
# =============================================================================

@dataclass(frozen=True)
class SideMaterial:
    rim_light: Tuple[int, int, int]
    rim_mid: Tuple[int, int, int]
    rim_dark: Tuple[int, int, int]
    face_light: Tuple[int, int, int]
    face_mid: Tuple[int, int, int]
    face_edge: Tuple[int, int, int]
    groove_dark: Tuple[int, int, int]
    groove_light: Tuple[int, int, int]
    glyph: Tuple[int, int, int]
    glyph_shadow: Tuple[int, int, int]
    ring: Tuple[int, int, int]
    hidden_ink: Tuple[int, int, int]
    halo_color: Tuple[int, int, int] = (0, 0, 0)  # Used by ink_splash outer feather


@dataclass(frozen=True)
class PiecePackSpec:
    asset_key: str
    style: str  # "wood" | "smooth" | "coin" | "stone" | "lacquer_gold" | "ink_splash"
    hidden_motif: str  # "scroll" | "coin_back" | "stone_ripple" | "beacon_armor" | "wudang_taiji"
    red: SideMaterial
    black: SideMaterial
    font_candidates: Tuple[str, ...] = ("SIMLI.TTF", "STKAITI.TTF", "simkai.ttf")
    font_size: int = 146
    glyph_stroke: int = 2


def _shared_material_pack(
    asset_key: str,
    style: str,
    rim_light: Tuple[int, int, int],
    rim_mid: Tuple[int, int, int],
    rim_dark: Tuple[int, int, int],
    face_light: Tuple[int, int, int],
    face_mid: Tuple[int, int, int],
    face_edge: Tuple[int, int, int],
    groove_dark: Tuple[int, int, int],
    groove_light: Tuple[int, int, int],
    red_glyph: Tuple[int, int, int],
    black_glyph: Tuple[int, int, int],
    red_ring: Tuple[int, int, int],
    black_ring: Tuple[int, int, int],
    hidden_red_ink: Tuple[int, int, int],
    hidden_black_ink: Tuple[int, int, int],
) -> PiecePackSpec:
    return PiecePackSpec(
        asset_key=asset_key,
        style=style,
        hidden_motif="scroll",
        red=SideMaterial(
            rim_light, rim_mid, rim_dark, face_light, face_mid, face_edge,
            groove_dark, groove_light, red_glyph, groove_light, red_ring, hidden_red_ink,
        ),
        black=SideMaterial(
            rim_light, rim_mid, rim_dark, face_light, face_mid, face_edge,
            groove_dark, groove_light, black_glyph, groove_light, black_ring, hidden_black_ink,
        ),
    )


PIECE_SPECS = [
    # --- Original 3 shop piece sets (preserved intact) ---
    _shared_material_pack(
        asset_key="piece_classic_wood",
        style="wood",
        rim_light=(240, 212, 164),
        rim_mid=(198, 152, 98),
        rim_dark=(122, 82, 42),
        face_light=(247, 224, 180),
        face_mid=(232, 198, 144),
        face_edge=(210, 168, 112),
        groove_dark=(142, 98, 56),
        groove_light=(252, 236, 200),
        red_glyph=(146, 30, 20),
        black_glyph=(28, 25, 22),
        red_ring=(146, 46, 34),
        black_ring=(54, 44, 34),
        hidden_red_ink=(126, 48, 32),
        hidden_black_ink=(66, 52, 38),
    ),
    _shared_material_pack(
        asset_key="piece_emerald_jade",
        style="smooth",
        rim_light=(214, 242, 228),
        rim_mid=(124, 182, 154),
        rim_dark=(56, 108, 86),
        face_light=(236, 250, 242),
        face_mid=(198, 232, 214),
        face_edge=(156, 204, 180),
        groove_dark=(68, 122, 96),
        groove_light=(244, 254, 248),
        red_glyph=(158, 26, 44),
        black_glyph=(18, 66, 48),
        red_ring=(154, 42, 58),
        black_ring=(32, 88, 66),
        hidden_red_ink=(134, 42, 54),
        hidden_black_ink=(36, 86, 66),
    ),
    _shared_material_pack(
        asset_key="piece_obsidian_iron",
        style="smooth",
        rim_light=(108, 116, 128),
        rim_mid=(58, 64, 74),
        rim_dark=(22, 26, 32),
        face_light=(78, 84, 94),
        face_mid=(52, 57, 66),
        face_edge=(36, 40, 48),
        groove_dark=(18, 20, 24),
        groove_light=(126, 134, 146),
        red_glyph=(228, 102, 88),
        black_glyph=(224, 228, 234),
        red_ring=(198, 94, 80),
        black_ring=(158, 166, 178),
        hidden_red_ink=(184, 92, 76),
        hidden_black_ink=(148, 156, 168),
    ),
    # --- 4 Tiantian Xiangqi 1:1 Reference Piece Packs ---
    # 1. 宋韵通宝 (175141.jpg): Red copper-bronze coin & Black tarnished olive-brass coin
    PiecePackSpec(
        asset_key="piece_song_coin",
        style="coin",
        hidden_motif="coin_back",
        red=SideMaterial(
            rim_light=(204, 146, 106),
            rim_mid=(136, 86, 56),
            rim_dark=(58, 30, 18),
            face_light=(104, 62, 40),
            face_mid=(76, 43, 27),
            face_edge=(48, 25, 16),
            groove_dark=(36, 18, 10),
            groove_light=(214, 162, 122),
            glyph=(214, 162, 122),
            glyph_shadow=(38, 18, 10),
            ring=(194, 136, 98),
            hidden_ink=(204, 148, 108),
        ),
        black=SideMaterial(
            rim_light=(174, 168, 128),
            rim_mid=(106, 104, 76),
            rim_dark=(40, 42, 30),
            face_light=(74, 76, 58),
            face_mid=(52, 56, 42),
            face_edge=(34, 38, 28),
            groove_dark=(22, 24, 18),
            groove_light=(188, 182, 138),
            glyph=(196, 190, 140),
            glyph_shadow=(24, 26, 18),
            ring=(168, 162, 118),
            hidden_ink=(180, 174, 128),
        ),
        font_candidates=("SIMLI.TTF", "STZHONGS.TTF", "STKAITI.TTF"),
        font_size=142,
        glyph_stroke=3,
    ),
    # 2. 林间石径 (180027.jpg): Polished terracotta pebble (Red) & bluestone slate pebble (Black)
    PiecePackSpec(
        asset_key="piece_forest_stone",
        style="stone",
        hidden_motif="stone_ripple",
        red=SideMaterial(
            rim_light=(196, 126, 108),
            rim_mid=(146, 74, 58),
            rim_dark=(78, 34, 24),
            face_light=(182, 104, 86),
            face_mid=(152, 78, 62),
            face_edge=(116, 54, 40),
            groove_dark=(82, 36, 26),
            groove_light=(230, 190, 176),
            glyph=(250, 244, 232),
            glyph_shadow=(84, 36, 26),
            ring=(226, 184, 168),
            hidden_ink=(238, 214, 200),
        ),
        black=SideMaterial(
            rim_light=(136, 142, 142),
            rim_mid=(86, 92, 92),
            rim_dark=(38, 42, 42),
            face_light=(114, 120, 120),
            face_mid=(86, 92, 92),
            face_edge=(58, 64, 64),
            groove_dark=(34, 38, 38),
            groove_light=(194, 200, 198),
            glyph=(244, 247, 242),
            glyph_shadow=(32, 36, 36),
            ring=(188, 194, 192),
            hidden_ink=(214, 220, 216),
        ),
        font_candidates=("STKAITI.TTF", "simkai.ttf", "SIMLI.TTF"),
        font_size=148,
        glyph_stroke=2,
    ),
    # 3. 烽火棋驹 (180900.jpg): Glossy crimson lacquer & obsidian lacquer with imperial gilt-gold
    PiecePackSpec(
        asset_key="piece_beacon_gold",
        style="lacquer_gold",
        hidden_motif="beacon_armor",
        red=SideMaterial(
            rim_light=(198, 68, 52),
            rim_mid=(136, 30, 20),
            rim_dark=(62, 10, 6),
            face_light=(174, 46, 34),
            face_mid=(136, 28, 18),
            face_edge=(94, 16, 10),
            groove_dark=(68, 12, 8),
            groove_light=(248, 222, 150),
            glyph=(238, 206, 130),
            glyph_shadow=(68, 12, 8),
            ring=(224, 188, 108),
            hidden_ink=(232, 198, 120),
        ),
        black=SideMaterial(
            rim_light=(110, 102, 94),
            rim_mid=(52, 48, 46),
            rim_dark=(16, 14, 14),
            face_light=(72, 66, 62),
            face_mid=(40, 36, 34),
            face_edge=(22, 20, 20),
            groove_dark=(10, 10, 10),
            groove_light=(248, 222, 150),
            glyph=(238, 208, 134),
            glyph_shadow=(12, 10, 10),
            ring=(222, 188, 110),
            hidden_ink=(230, 198, 122),
        ),
        font_candidates=("STKAITI.TTF", "SIMLI.TTF"),
        font_size=150,
        glyph_stroke=3,
    ),
    # 4. 墨染武当 (180931.jpg): Cinnabar seal-ink & sumi-ink splashed-edge medallions with white brush ring
    PiecePackSpec(
        asset_key="piece_wudang_ink",
        style="ink_splash",
        hidden_motif="wudang_taiji",
        red=SideMaterial(
            rim_light=(176, 76, 68),
            rim_mid=(138, 42, 36),
            rim_dark=(96, 22, 18),
            face_light=(154, 46, 40),
            face_mid=(126, 30, 26),
            face_edge=(94, 18, 16),
            groove_dark=(82, 18, 16),
            groove_light=(246, 242, 236),
            glyph=(250, 248, 244),
            glyph_shadow=(82, 16, 14),
            ring=(242, 238, 232),
            hidden_ink=(244, 240, 234),
            halo_color=(166, 76, 70),
        ),
        black=SideMaterial(
            rim_light=(108, 114, 118),
            rim_mid=(58, 62, 66),
            rim_dark=(22, 24, 26),
            face_light=(52, 56, 58),
            face_mid=(30, 33, 35),
            face_edge=(18, 20, 22),
            groove_dark=(12, 14, 15),
            groove_light=(244, 246, 245),
            glyph=(250, 251, 250),
            glyph_shadow=(12, 14, 16),
            ring=(240, 242, 242),
            hidden_ink=(242, 244, 244),
            halo_color=(96, 102, 106),
        ),
        font_candidates=("STKAITI.TTF", "simkai.ttf"),
        font_size=152,
        glyph_stroke=3,
    ),
]


def make_piece_base(spec: PiecePackSpec, mat: SideMaterial, is_red: bool) -> Image.Image:
    """Vectorized 2x supersampled 320x320 piece base tailored to each material style."""
    sz = PIECE_SIZE * PIECE_SUPER  # 320
    cx = sz * 0.5
    cy = sz * 0.485
    outer_r = sz * 0.445
    face_r = sz * 0.375

    yy, xx = np.mgrid[0:sz, 0:sz].astype(np.float32)
    dx = xx - cx
    dy = yy - cy
    dist = np.hypot(dx, dy)
    ang = np.arctan2(dy, dx)

    nx = dx / np.maximum(dist, 1e-5)
    ny = dy / np.maximum(dist, 1e-5)
    light = np.clip(-(nx * 0.62 + ny * 0.78), -1.0, 1.0)

    # ---- Special Style: Wudang Ink-Splash Medallion (180931.jpg) ----
    if spec.style == "ink_splash":
        seed = (180931 + (17 if is_red else 53))
        noise = fbm_noise(sz, sz, seed, ((6, 0.40), (16, 0.35), (42, 0.25)))

        # Organic wavy ink-splash outer boundary (multi-harmonic angular perturbation)
        phase_off = 0.4 if is_red else 1.9
        wobble = (
            np.sin(ang * 5.0 + phase_off) * 4.5
            + np.sin(ang * 11.0 - phase_off * 1.7) * 3.2
            + np.cos(ang * 19.0 + phase_off * 2.3) * 2.2
            + np.sin(ang * 31.0) * 1.3
            + (noise - 0.5) * 10.0
        )
        eff_outer = sz * 0.435 + wobble
        ring_outer = sz * 0.382 + wobble * 0.25
        ring_inner = sz * 0.354 + wobble * 0.18

        # Soft paper drop shadow
        shadow = Image.new("RGBA", (sz, sz), (0, 0, 0, 0))
        sdraw = ImageDraw.Draw(shadow)
        sx, sy = cx + 5, cy + 8
        sr = sz * 0.41
        sdraw.ellipse([sx - sr, sy - sr, sx + sr, sy + sr], fill=(22, 18, 16, 72))
        shadow = shadow.filter(ImageFilter.GaussianBlur(radius=8))

        # Build wet-ink feathered disc
        rgba = np.zeros((sz, sz, 4), dtype=np.float32)

        # Outer ink-bleed halo zone (ring_outer .. eff_outer)
        halo_t = np.clip((eff_outer - dist) / np.maximum(eff_outer - ring_outer, 1.0), 0.0, 1.0)
        halo_alpha = np.clip((halo_t ** 0.72) * 235.0 * (0.78 + 0.35 * noise), 0.0, 245.0)
        halo_rgb = lerp_rgb_np(mat.halo_color, mat.rim_mid, halo_t * 0.7 + noise * 0.25)

        # Core wet-ink seal disc (dist <= ring_inner)
        r_ratio = np.clip(dist / np.maximum(ring_inner, 1.0), 0.0, 1.0)
        core_t = np.clip(0.55 + light * r_ratio * 0.14 - (r_ratio ** 2.0) * 0.22 + (noise - 0.5) * 0.32, 0.0, 1.0)
        core_rgb = lerp3_rgb_np(mat.face_edge, mat.face_mid, mat.face_light, core_t)

        # Hand-brushed crisp white Xuan-paper inner ring (ring_inner .. ring_outer)
        white_mask = np.clip(
            np.minimum((dist - ring_inner + 2.0) / 3.0, (ring_outer - dist + 2.0) / 3.0),
            0.0,
            1.0,
        )
        # Subtle dry-brush modulation along white ring
        white_strength = white_mask * np.clip(0.84 + 0.22 * np.sin(ang * 9.0 + noise * 5.0), 0.65, 1.0)
        ring_rgb = np.array(mat.ring, dtype=np.float32)

        in_core = dist <= ring_inner
        in_halo = (dist > ring_inner) & (dist <= eff_outer + 2.0)

        rgb = np.where(in_core[..., None], core_rgb, halo_rgb)
        alpha = np.where(in_core, 255.0, np.where(in_halo, halo_alpha, 0.0))

        # Blend white Xuan-paper ring on top
        rgb = rgb * (1.0 - white_strength[..., None]) + ring_rgb * white_strength[..., None]
        alpha = np.maximum(alpha, white_strength * 252.0)

        rgba[..., :3] = np.clip(rgb, 0, 255)
        rgba[..., 3] = np.clip(alpha, 0, 255)
        disc = Image.fromarray(rgba.astype(np.uint8), mode="RGBA")
        return Image.alpha_composite(shadow, disc)

    # ---- Standard 3D Circular Pieces (wood / smooth / coin / stone / lacquer_gold) ----
    shadow = Image.new("RGBA", (sz, sz), (0, 0, 0, 0))
    sdraw = ImageDraw.Draw(shadow)
    sx, sy = cx + 8, cy + 12
    sdraw.ellipse(
        [sx - outer_r * 0.99, sy - outer_r * 0.99, sx + outer_r * 0.99, sy + outer_r * 0.99],
        fill=(22, 14, 8, 132),
    )
    shadow = shadow.filter(ImageFilter.GaussianBlur(radius=9))

    # Anti-aliased outer edge alpha
    alpha = np.where(
        dist > outer_r + 1.0,
        0.0,
        np.where(dist > outer_r - 1.0, (outer_r + 1.0 - dist) * 127.5, 255.0),
    )

    # Optional subtle procedural surface noise for stone / coin patina
    seed = (sum(ord(c) for c in spec.asset_key) * 31 + (11 if is_red else 29)) & 0xFFFFFFFF
    tex_noise = fbm_noise(sz, sz, seed, ((8, 0.35), (28, 0.35), (84, 0.30)))

    if spec.style == "coin":
        # Cast Song Dynasty ancient bronze/copper coin: bold raised rim + recessed flat patinated interior
        face_r = sz * 0.356
        bevel_t = np.clip((dist - face_r) / max(1.0, outer_r - face_r), 0.0, 1.0)
        # Raised rounded coin lip profile peaking mid-rim
        lip_ridge = np.sin(bevel_t * math.pi) * 0.24
        rim_shade = np.clip(0.46 + light * 0.42 + lip_ridge - (bevel_t ** 1.7) * 0.34, 0.0, 1.0)
        rim_rgb = lerp3_rgb_np(mat.rim_dark, mat.rim_mid, mat.rim_light, rim_shade)
        # Fine metallic brushed sheen on coin rim
        brush = np.sin(dist * 1.2 + ang * 2.0) * 5.0 + (tex_noise - 0.5) * 14.0
        rim_rgb = rim_rgb + brush[..., None]

        # Recessed flat coin center with subtle antique patina & inner rim cast shadow
        r_ratio = np.clip(dist / face_r, 0.0, 1.0)
        recess_shadow = np.clip((r_ratio ** 4.5) * (-light * 0.30 + 0.20), 0.0, 0.45)
        face_shade = np.clip(0.56 + light * 0.14 - recess_shadow + (tex_noise - 0.5) * 0.28, 0.0, 1.0)
        face_rgb = lerp3_rgb_np(mat.face_edge, mat.face_mid, mat.face_light, face_shade)
        rgb = np.where((dist > face_r)[..., None], rim_rgb, face_rgb)

    elif spec.style == "stone":
        # Smoothly domed polished river-stone pebble (180027.jpg)
        bevel_t = np.clip((dist - face_r) / max(1.0, outer_r - face_r), 0.0, 1.0)
        rim_shade = np.clip(0.50 + light * 0.38 - (bevel_t ** 1.3) * 0.44, 0.0, 1.0)
        rim_rgb = lerp3_rgb_np(mat.rim_dark, mat.rim_mid, mat.rim_light, rim_shade)

        r_ratio = np.clip(dist / face_r, 0.0, 1.0)
        # Soft stone specular glow near top-left
        spec_d = np.hypot((xx - (cx - sz * 0.13)) / (sz * 0.26), (yy - (cy - sz * 0.14)) / (sz * 0.26))
        spec_hi = np.exp(-(spec_d ** 2) * 1.6) * 0.22
        dome = np.clip(0.54 + light * r_ratio * 0.18 - (r_ratio ** 2.2) * 0.24 + spec_hi + (tex_noise - 0.5) * 0.16, 0.0, 1.0)
        face_rgb = lerp3_rgb_np(mat.face_edge, mat.face_mid, mat.face_light, dome)
        # Fine mineral speckle
        speck = (tex_noise - 0.5) * 11.0
        rgb = np.where((dist > face_r)[..., None], rim_rgb + speck[..., None] * 0.6, face_rgb + speck[..., None])

    elif spec.style == "lacquer_gold":
        # Glossy imperial lacquer with sleek high-contrast specular highlight (180900.jpg)
        face_r = sz * 0.382
        bevel_t = np.clip((dist - face_r) / max(1.0, outer_r - face_r), 0.0, 1.0)
        rim_shade = np.clip(0.46 + light * 0.44 - (bevel_t ** 1.4) * 0.48, 0.0, 1.0)
        rim_rgb = lerp3_rgb_np(mat.rim_dark, mat.rim_mid, mat.rim_light, rim_shade)

        r_ratio = np.clip(dist / face_r, 0.0, 1.0)
        spec_d = np.hypot((xx - (cx - sz * 0.14)) / (sz * 0.22), (yy - (cy - sz * 0.16)) / (sz * 0.18))
        lacquer_glint = np.exp(-(spec_d ** 2) * 2.2) * 0.30
        dome = np.clip(0.52 + light * r_ratio * 0.22 - (r_ratio ** 2.1) * 0.26 + lacquer_glint, 0.0, 1.0)
        face_rgb = lerp3_rgb_np(mat.face_edge, mat.face_mid, mat.face_light, dome)
        rgb = np.where((dist > face_r)[..., None], rim_rgb, face_rgb)

    else:
        # Original wood & smooth jade/iron shaders
        bevel_t = np.clip((dist - face_r) / max(1.0, outer_r - face_r), 0.0, 1.0)
        rim_shade = np.clip(0.52 + light * 0.38 - (bevel_t ** 1.35) * 0.42, 0.0, 1.0)
        rim_rgb = lerp3_rgb_np(mat.rim_dark, mat.rim_mid, mat.rim_light, rim_shade)
        if spec.style == "wood":
            turn = np.sin(dist * 0.85) * 4.5
            rim_rgb = rim_rgb + np.stack([turn, turn * 0.85, turn * 0.65], axis=-1)

        r_ratio = np.clip(dist / face_r, 0.0, 1.0)
        dome = np.clip(0.58 + light * r_ratio * 0.18 - (r_ratio ** 2.4) * 0.22, 0.0, 1.0)
        face_rgb = lerp3_rgb_np(mat.face_edge, mat.face_mid, mat.face_light, dome)
        if spec.style == "wood":
            grain = np.sin((xx * 0.11 + yy * 0.03) + np.sin(yy * 0.04) * 1.2) * 5.0
            lathe = np.sin(dist * 0.55) * 2.0
            delta = grain + lathe
            face_rgb = face_rgb + np.stack([delta, delta * 0.85, delta * 0.62], axis=-1)
        else:
            sheen = np.sin(dist * 0.32) * 2.2
            face_rgb = face_rgb + sheen[..., None]
        rgb = np.where((dist > face_r)[..., None], rim_rgb, face_rgb)

    rgba = np.zeros((sz, sz, 4), dtype=np.uint8)
    rgba[..., :3] = np.clip(rgb, 0, 255).astype(np.uint8)
    rgba[..., 3] = np.clip(alpha, 0, 255).astype(np.uint8)
    disc = Image.fromarray(rgba, mode="RGBA")
    composed = Image.alpha_composite(shadow, disc)
    draw = ImageDraw.Draw(composed, "RGBA")

    # Chamfer transition between bevel and top face (composited via overlay so alpha never corrupts)
    chamfer = Image.new("RGBA", (sz, sz), (0, 0, 0, 0))
    cdraw = ImageDraw.Draw(chamfer, "RGBA")
    if spec.style in ("coin", "stone", "lacquer_gold"):
        cdraw.ellipse(
            [cx - face_r, cy - face_r, cx + face_r, cy + face_r],
            outline=(*mat.groove_dark, 105),
            width=3 if spec.style == "coin" else 2,
        )
        cdraw.ellipse(
            [cx - face_r + 2, cy - face_r + 2, cx + face_r - 2, cy + face_r - 2],
            outline=(*mat.rim_light, 55),
            width=2,
        )
    else:
        cdraw.ellipse(
            [cx - face_r, cy - face_r, cx + face_r, cy + face_r],
            outline=(*mat.groove_dark, 85),
            width=2,
        )
        cdraw.ellipse(
            [cx - face_r + 2, cy - face_r + 2, cx + face_r - 2, cy + face_r - 2],
            outline=(*mat.groove_light, 55),
            width=2,
        )
    return Image.alpha_composite(composed, chamfer)


def render_face_piece(
    base: Image.Image,
    spec: PiecePackSpec,
    mat: SideMaterial,
    glyph: str,
    font: ImageFont.FreeTypeFont,
) -> Image.Image:
    """Renders a revealed piece with style-matched decorative ring & embossed/carved glyph."""
    img = base.copy()
    sz = img.width
    cx = sz * 0.5
    cy = sz * 0.485
    ring_layer = Image.new("RGBA", (sz, sz), (0, 0, 0, 0))
    draw = ImageDraw.Draw(ring_layer, "RGBA")

    if spec.style == "coin":
        # Raised antique metallic inner coin rim (matching 175141.jpg)
        r_in = sz * 0.334
        draw.ellipse([cx - r_in + 2, cy - r_in + 2, cx + r_in + 2, cy + r_in + 2], outline=(*mat.groove_dark, 175), width=5)
        draw.ellipse([cx - r_in, cy - r_in, cx + r_in, cy + r_in], outline=(*mat.ring, 238), width=5)
        draw.ellipse([cx - r_in + 4, cy - r_in + 4, cx + r_in - 4, cy + r_in - 4], outline=(*mat.groove_light, 90), width=2)

    elif spec.style == "lacquer_gold":
        # Luminous recessed imperial gold ring (matching 180900.jpg)
        r_in = sz * 0.342
        draw.ellipse([cx - r_in + 2, cy - r_in + 3, cx + r_in + 2, cy + r_in + 3], outline=(*mat.groove_dark, 185), width=6)
        draw.ellipse([cx - r_in, cy - r_in, cx + r_in, cy + r_in], outline=(*mat.ring, 245), width=6)
        draw.ellipse([cx - r_in - 1, cy - r_in - 1, cx + r_in - 1, cy + r_in - 1], outline=(*mat.groove_light, 145), width=2)

    elif spec.style == "stone":
        # Crisp carved river-stone inner ring (matching 180027.jpg)
        r_in = sz * 0.336
        draw.ellipse([cx - r_in + 2, cy - r_in + 2, cx + r_in + 2, cy + r_in + 2], outline=(*mat.groove_dark, 145), width=4)
        draw.ellipse([cx - r_in, cy - r_in, cx + r_in, cy + r_in], outline=(*mat.ring, 205), width=4)

    elif spec.style == "ink_splash":
        # White hand-brushed ring already rendered into base disc; add faint inner seal hairline
        r_in = sz * 0.326
        draw.ellipse([cx - r_in, cy - r_in, cx + r_in, cy + r_in], outline=(*mat.ring, 55), width=2)

    else:
        # Original recessed ring for classic wood / emerald jade / obsidian iron
        r_in = sz * 0.326
        draw.ellipse([cx - r_in + 1.5, cy - r_in + 2.0, cx + r_in + 1.5, cy + r_in + 2.0], outline=(*mat.groove_light, 85), width=4)
        draw.ellipse([cx - r_in, cy - r_in, cx + r_in, cy + r_in], outline=(*mat.ring, 215), width=4)

    img = Image.alpha_composite(img, ring_layer)

    # Render glyph with style-matched relief/carved depth
    glyph_layer = Image.new("RGBA", (sz, sz), (0, 0, 0, 0))
    gdraw = ImageDraw.Draw(glyph_layer, "RGBA")
    sw = spec.glyph_stroke

    if spec.style in ("coin", "lacquer_gold"):
        gdraw.text(
            (cx + 3.0, cy + 4.0), glyph, font=font,
            fill=(*mat.glyph_shadow, 200), anchor="mm",
            stroke_width=sw + 1, stroke_fill=(*mat.glyph_shadow, 150),
        )
        gdraw.text(
            (cx - 1.2, cy - 1.0), glyph, font=font,
            fill=(*mat.groove_light, 150), anchor="mm",
            stroke_width=sw, stroke_fill=(*mat.groove_light, 110),
        )
        gdraw.text(
            (cx, cy + 1.0), glyph, font=font,
            fill=(*mat.glyph, 252), anchor="mm",
            stroke_width=sw, stroke_fill=(*mat.glyph, 225),
        )
    elif spec.style in ("stone", "ink_splash"):
        gdraw.text(
            (cx + 2.0, cy + 3.0), glyph, font=font,
            fill=(*mat.glyph_shadow, 155), anchor="mm",
            stroke_width=sw, stroke_fill=(*mat.glyph_shadow, 110),
        )
        gdraw.text(
            (cx, cy + 1.0), glyph, font=font,
            fill=(*mat.glyph, 252), anchor="mm",
            stroke_width=sw, stroke_fill=(*mat.glyph, 220),
        )
    else:
        gdraw.text(
            (cx + 1.5, cy + 2.5), glyph, font=font,
            fill=(*mat.glyph_shadow, 95), anchor="mm",
            stroke_width=sw, stroke_fill=(*mat.glyph_shadow, 60),
        )
        gdraw.text(
            (cx, cy + 1.0), glyph, font=font,
            fill=(*mat.glyph, 248), anchor="mm",
            stroke_width=sw, stroke_fill=(*mat.glyph, 210),
        )

    if glyph_layer.getbbox() is None:
        raise RuntimeError(f"Glyph {glyph!r} rendered empty for {spec.asset_key}")
    img = Image.alpha_composite(img, glyph_layer)
    return img.resize((PIECE_SIZE, PIECE_SIZE), Image.Resampling.LANCZOS)


def render_hidden_piece(
    base: Image.Image, spec: PiecePackSpec, mat: SideMaterial
) -> Image.Image:
    """Renders a Jieqi hidden back matching each piece pack's authentic material theme.

    All decorative strokes and fills are drawn onto a separate RGBA overlay and
    composited with `Image.alpha_composite` so semi-transparent elements never
    overwrite the piece base alpha channel.
    """
    img = base.copy()
    sz = img.width
    cx = sz * 0.5
    cy = sz * 0.485
    ink = mat.hidden_ink

    overlay = Image.new("RGBA", (sz, sz), (0, 0, 0, 0))
    draw = ImageDraw.Draw(overlay, "RGBA")

    if spec.hidden_motif == "coin_back":
        # Authentic Song Dynasty square-hole bronze coin reverse (方孔通宝)
        r_outer = sz * 0.338
        r_inner = sz * 0.268
        draw.ellipse([cx - r_outer + 2, cy - r_outer + 2, cx + r_outer + 2, cy + r_outer + 2], outline=(*mat.groove_dark, 175), width=5)
        draw.ellipse([cx - r_outer, cy - r_outer, cx + r_outer, cy + r_outer], outline=(*ink, 235), width=5)
        draw.ellipse([cx - r_inner, cy - r_inner, cx + r_inner, cy + r_inner], outline=(*ink, 165), width=3)

        # Recessed dark bronze central square coin rim (方孔) - properly alpha-composited!
        sq = sz * 0.112
        draw.rectangle([cx - sq - 3, cy - sq - 3, cx + sq + 3, cy + sq + 3], fill=(*mat.groove_dark, 195), outline=(*ink, 242), width=6)
        draw.rectangle([cx - sq + 6, cy - sq + 6, cx + sq - 6, cy + sq - 6], outline=(*mat.groove_light, 115), width=2)

        # 4 cardinal Song auspicious cloud/ruyi studs around the square hole
        r_card = sz * 0.208
        for k in range(4):
            a = k * (math.pi * 0.5)
            px = cx + math.cos(a) * r_card
            py = cy + math.sin(a) * r_card
            draw.ellipse([px - 11, py - 11, px + 11, py + 11], outline=(*ink, 215), width=4)
            draw.ellipse([px - 4, py - 4, px + 4, py + 4], fill=(*mat.groove_light, 200))

        # 8 diagonal relief beads between outer & inner rings
        for k in range(8):
            a = (k + 0.5) * (math.tau / 8.0)
            px = cx + math.cos(a) * ((r_outer + r_inner) * 0.5)
            py = cy + math.sin(a) * ((r_outer + r_inner) * 0.5)
            draw.ellipse([px - 4, py - 4, px + 4, py + 4], fill=(*ink, 200))

    elif spec.hidden_motif == "stone_ripple":
        # Polished garden pebble concentric zen stone ripples & 8-petal floral rosette
        for rad, w, al in ((sz * 0.336, 4, 215), (sz * 0.258, 3, 180), (sz * 0.165, 3, 155)):
            draw.ellipse([cx - rad + 2, cy - rad + 2, cx + rad + 2, cy + rad + 2], outline=(*mat.groove_dark, 120), width=w)
            draw.ellipse([cx - rad, cy - rad, cx + rad, cy + rad], outline=(*ink, al), width=w)
        for k in range(8):
            a = k * (math.tau / 8.0)
            p1 = (cx + math.cos(a) * sz * 0.04, cy + math.sin(a) * sz * 0.04)
            p2 = (cx + math.cos(a) * sz * 0.135, cy + math.sin(a) * sz * 0.135)
            draw.line([p1, p2], fill=(*ink, 178), width=4)
            px = cx + math.cos(a) * sz * 0.21
            py = cy + math.sin(a) * sz * 0.21
            draw.ellipse([px - 6, py - 6, px + 6, py + 6], outline=(*ink, 175), width=3)
        draw.ellipse([cx - 10, cy - 10, cx + 10, cy + 10], fill=(*ink, 200))

    elif spec.hidden_motif == "beacon_armor":
        # Imperial gilt-gold war-beacon & cloud-scroll armor back (properly alpha-composited!)
        r_outer = sz * 0.342
        r_inner = sz * 0.242
        for rad, w in ((r_outer, 6), (r_inner, 4)):
            draw.ellipse([cx - rad + 2, cy - rad + 3, cx + rad + 2, cy + rad + 3], outline=(*mat.groove_dark, 185), width=w)
            draw.ellipse([cx - rad, cy - rad, cx + rad, cy + rad], outline=(*ink, 240), width=w)

        r_mid = (r_outer + r_inner) * 0.5
        amp = (r_outer - r_inner) * 0.32
        for k in range(12):
            a0 = (k / 12.0) * math.tau
            a1 = ((k + 1) / 12.0) * math.tau
            pts = []
            for s in range(16):
                t = s / 15.0
                ang = a0 + (a1 - a0) * t
                rr = r_mid + math.sin(t * math.tau) * amp
                pts.append((cx + math.cos(ang) * rr, cy + math.sin(ang) * rr))
            draw.line(pts, fill=(*ink, 228), width=4, joint="curve")

        # Central gilded 8-point war-shield compass star (tinted translucent gold over lacquer)
        star_pts = []
        for k in range(16):
            a = k * (math.tau / 16.0) - math.pi * 0.5
            rr = sz * (0.172 if k % 2 == 0 else 0.080)
            star_pts.append((cx + math.cos(a) * rr, cy + math.sin(a) * rr))
        draw.polygon([(x + 2, y + 3) for x, y in star_pts], fill=(*mat.groove_dark, 145))
        draw.polygon(star_pts, outline=(*ink, 242), fill=(*ink, 72))
        draw.ellipse([cx - 15, cy - 15, cx + 15, cy + 15], fill=(*ink, 238), outline=(*mat.groove_light, 220), width=2)

    elif spec.hidden_motif == "wudang_taiji":
        # Wudang white-brushed Taiji cloud-scroll medallion inside splashed-ink disc
        r_out = sz * 0.285
        r_in = sz * 0.195
        draw.ellipse([cx - r_out, cy - r_out, cx + r_out, cy + r_out], outline=(*ink, 220), width=5)
        draw.ellipse([cx - r_in, cy - r_in, cx + r_in, cy + r_in], outline=(*ink, 175), width=3)

        s_pts = []
        for s in range(36):
            t = s / 35.0
            if t < 0.5:
                u = t * 2.0
                a2 = -math.pi * 0.5 + u * math.pi
                px = cx + math.cos(a2) * (r_in * 0.5)
                py = cy - r_in * 0.5 + math.sin(a2) * (r_in * 0.5)
            else:
                u = (t - 0.5) * 2.0
                a2 = -math.pi * 0.5 - u * math.pi
                px = cx + math.cos(a2) * (r_in * 0.5)
                py = cy + r_in * 0.5 + math.sin(a2) * (r_in * 0.5)
            s_pts.append((px, py))
        draw.line(s_pts, fill=(*ink, 225), width=5, joint="curve")
        draw.ellipse([cx - 8, cy - r_in * 0.5 - 8, cx + 8, cy - r_in * 0.5 + 8], fill=(*ink, 230))
        draw.ellipse([cx - 8, cy + r_in * 0.5 - 8, cx + 8, cy + r_in * 0.5 + 8], outline=(*ink, 230), width=4)

        r_mid = (r_out + r_in) * 0.5
        for k in range(8):
            a = k * (math.tau / 8.0)
            tx, ty = -math.sin(a), math.cos(a)
            mx = cx + math.cos(a) * r_mid
            my = cy + math.sin(a) * r_mid
            draw.line([(mx - tx * 12, my - ty * 12), (mx + tx * 12, my + ty * 12)], fill=(*ink, 200), width=4)

    else:
        # Classic Huiwen scroll ring matching ref/2.jpg
        r_outer = sz * 0.342
        r_inner = sz * 0.252
        r_mid = (r_outer + r_inner) * 0.5
        for rad, w in ((r_outer, 4), (r_inner, 4)):
            draw.ellipse([cx - rad + 1.2, cy - rad + 1.8, cx + rad + 1.2, cy + rad + 1.8], outline=(*mat.groove_light, 115), width=w)
            draw.ellipse([cx - rad, cy - rad, cx + rad, cy + rad], outline=(*ink, 215), width=w)

        band = Image.new("RGBA", (sz, sz), (0, 0, 0, 0))
        bdraw = ImageDraw.Draw(band)
        bdraw.ellipse([cx - r_outer + 2, cy - r_outer + 2, cx + r_outer - 2, cy + r_outer - 2], fill=(*ink, 22))
        bdraw.ellipse([cx - r_inner - 2, cy - r_inner - 2, cx + r_inner + 2, cy + r_inner + 2], fill=(0, 0, 0, 0))
        img = Image.alpha_composite(img, band)

        units = 12
        band_half = (r_outer - r_inner) * 0.35
        for k in range(units):
            a0 = (k / units) * math.tau
            a1 = ((k + 1) / units) * math.tau
            amid = (a0 + a1) * 0.5
            pts = []
            for s in range(19):
                t = s / 18.0
                ang = a0 + (a1 - a0) * t
                rad = r_mid + math.sin(t * math.tau) * band_half
                pts.append((cx + math.cos(ang) * rad, cy + math.sin(ang) * rad))
            draw.line(pts, fill=(*ink, 195), width=3, joint="curve")
            for frac, sign in ((0.25, 1.0), (0.75, -1.0)):
                ang = a0 + (a1 - a0) * frac
                rc = r_mid + sign * band_half * 0.55
                px_c = cx + math.cos(ang) * rc
                py_c = cy + math.sin(ang) * rc
                draw.ellipse([px_c - 4.2, py_c - 4.2, px_c + 4.2, py_c + 4.2], outline=(*ink, 185), width=2)
            dot_x = cx + math.cos(amid) * r_mid
            dot_y = cy + math.sin(amid) * r_mid
            draw.ellipse([dot_x - 2.2, dot_y - 2.2, dot_x + 2.2, dot_y + 2.2], fill=(*ink, 200))

        r_medallion = r_inner - 6
        draw.ellipse([cx - r_medallion, cy - r_medallion, cx + r_medallion, cy + r_medallion], outline=(*mat.groove_light, 90), width=2)

    img = Image.alpha_composite(img, overlay)
    return img.resize((PIECE_SIZE, PIECE_SIZE), Image.Resampling.LANCZOS)


def generate_piece_pack(spec: PiecePackSpec) -> list[Path]:
    out_dir = SKINS_ROOT / "pieces" / spec.asset_key
    out_dir.mkdir(parents=True, exist_ok=True)

    glyph_font = load_font(list(spec.font_candidates), size=spec.font_size)
    red_base = make_piece_base(spec, spec.red, is_red=True)
    black_base = red_base if spec.red == spec.black else make_piece_base(spec, spec.black, is_red=False)
    written: list[Path] = []

    for name, glyph in RED_GLYPHS.items():
        p = out_dir / f"r_{name}.png"
        render_face_piece(red_base, spec, spec.red, glyph, font=glyph_font).save(
            p, format="PNG", optimize=True
        )
        written.append(p)

    for name, glyph in BLACK_GLYPHS.items():
        p = out_dir / f"b_{name}.png"
        render_face_piece(black_base, spec, spec.black, glyph, font=glyph_font).save(
            p, format="PNG", optimize=True
        )
        written.append(p)

    for prefix, base_img, mat in (
        ("r_hidden", red_base, spec.red),
        ("b_hidden", black_base, spec.black),
    ):
        p = out_dir / f"{prefix}.png"
        render_hidden_piece(base_img, spec, mat).save(p, format="PNG", optimize=True)
        written.append(p)

    return written


def main() -> None:
    print(f"[skins] Generating static skin assets -> {SKINS_ROOT}")
    for bpal in BOARD_PALETTES:
        path = generate_board(bpal)
        print(f"  board:  {path.relative_to(ROOT_DIR)} ({os.path.getsize(path) // 1024} KB)")
    for pspec in PIECE_SPECS:
        paths = generate_piece_pack(pspec)
        total_kb = sum(os.path.getsize(p) for p in paths) // 1024
        print(f"  pieces: {pspec.asset_key} ({len(paths)} PNGs, {total_kb} KB total)")
    print(f"[skins] Done ({len(BOARD_PALETTES)} boards, {len(PIECE_SPECS)} piece sets).")


if __name__ == "__main__":
    main()
