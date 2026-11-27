#!/usr/bin/env python3
"""Generates high-resolution static PNG board & piece skin packs for Xiangqi Arena.

Classic Wood (`board_classic_wood` + `piece_classic_wood`) faithfully reproduces
the warm maple wood board, carved Lishu traditional glyphs (`ref/1.jpg`), and
concentric scroll-pattern hidden backs (`ref/2.jpg`). Also generates matching
static asset packs for Blue Porcelain, Jade Gold, Emerald Jade, and Obsidian Iron
so all 6 shop skins switch seamlessly via static PNGs.
"""

from __future__ import annotations

import math
import os
import random
from dataclasses import dataclass
from pathlib import Path
from typing import Tuple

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


def load_font(candidates: list[str], size: int) -> ImageFont.FreeTypeFont:
    """Loads the first available TrueType font from Windows Fonts or system."""
    for name in candidates:
        path = FONTS_DIR / name
        if path.exists():
            return ImageFont.truetype(str(path), size=size)
    return ImageFont.load_default()  # type: ignore[return-value]


def clamp_byte(v: float) -> int:
    return max(0, min(255, int(round(v))))


def lerp_rgb(
    c1: Tuple[int, int, int], c2: Tuple[int, int, int], t: float
) -> Tuple[int, int, int]:
    t = max(0.0, min(1.0, t))
    return (
        clamp_byte(c1[0] + (c2[0] - c1[0]) * t),
        clamp_byte(c1[1] + (c2[1] - c1[1]) * t),
        clamp_byte(c1[2] + (c2[2] - c1[2]) * t),
    )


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
    texture_mode: str  # "wood" | "porcelain" | "jade"


BOARD_PALETTES = [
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
]


@dataclass(frozen=True)
class PiecePalette:
    asset_key: str
    rim_light: Tuple[int, int, int]
    rim_mid: Tuple[int, int, int]
    rim_dark: Tuple[int, int, int]
    face_light: Tuple[int, int, int]
    face_mid: Tuple[int, int, int]
    face_edge: Tuple[int, int, int]
    groove_dark: Tuple[int, int, int]
    groove_light: Tuple[int, int, int]
    red_glyph: Tuple[int, int, int]
    black_glyph: Tuple[int, int, int]
    red_ring: Tuple[int, int, int]
    black_ring: Tuple[int, int, int]
    hidden_red_ink: Tuple[int, int, int]
    hidden_black_ink: Tuple[int, int, int]
    wood_grain: bool


PIECE_PALETTES = [
    PiecePalette(
        asset_key="piece_classic_wood",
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
        wood_grain=True,
    ),
    PiecePalette(
        asset_key="piece_emerald_jade",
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
        wood_grain=False,
    ),
    PiecePalette(
        asset_key="piece_obsidian_iron",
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
        wood_grain=False,
    ),
]


def make_board_texture(pal: BoardPalette) -> Image.Image:
    """Synthesizes a warm wood / porcelain / dark jade board background."""
    rng = random.Random(hash(pal.asset_key) & 0xFFFFFFFF)
    img = Image.new("RGB", (BOARD_W, BOARD_H), pal.base_mid)
    px = img.load()

    if pal.texture_mode == "wood":
        # Natural vertical maple/beech wood grain with subtle plank seams.
        plank_shifts = [rng.uniform(-0.07, 0.07) for _ in range(7)]
        col_waves = [
            (rng.uniform(0.012, 0.032), rng.uniform(0, math.tau), rng.uniform(0.4, 1.0))
            for _ in range(5)
        ]
        # Build a 1D horizontal profile + slow vertical modulation for speed.
        x_base = []
        for x in range(BOARD_W):
            plank_idx = min(6, x * 7 // BOARD_W)
            seam_dist = abs((x * 7) % BOARD_W - BOARD_W // 2)
            seam = 0.0
            if x % (BOARD_W // 7) < 2:
                seam = -0.05
            w = 0.0
            for freq, phase, amp in col_waves:
                w += math.sin(x * freq + phase) * amp
            grain = math.sin(x * 0.21 + w * 1.4) * 0.5 + 0.5
            fine = math.sin(x * 0.73 + w * 2.2) * 0.5 + 0.5
            t = 0.45 + plank_shifts[plank_idx] + seam + (grain - 0.5) * 0.24 + (fine - 0.5) * 0.10
            x_base.append((t, seam_dist))

        for y in range(BOARD_H):
            ny = y / BOARD_H
            v_grad = (0.5 - ny) * 0.10 + math.sin(ny * math.pi * 3.0) * 0.03
            drift = int(round(math.sin(y * 0.0085) * 6.0 + math.sin(y * 0.023) * 2.5))
            for x in range(BOARD_W):
                sx = (x + drift) % BOARD_W
                t = x_base[sx][0] + v_grad
                # Subtle radial warmth near board center.
                dx = (x - BOARD_W * 0.5) / (BOARD_W * 0.5)
                dy = (y - BOARD_H * 0.5) / (BOARD_H * 0.5)
                t -= (dx * dx + dy * dy) * 0.06
                if t < 0.5:
                    col = lerp_rgb(pal.base_dark, pal.base_mid, t * 2.0)
                else:
                    col = lerp_rgb(pal.base_mid, pal.base_light, (t - 0.5) * 2.0)
                px[x, y] = col
    elif pal.texture_mode == "porcelain":
        for y in range(BOARD_H):
            ny = y / BOARD_H
            for x in range(BOARD_W):
                nx = x / BOARD_W
                dx = (nx - 0.45) * 1.4
                dy = (ny - 0.40) * 1.4
                dist = math.sqrt(dx * dx + dy * dy)
                cloud = math.sin(nx * 14.0 + math.cos(ny * 10.0)) * 0.03
                t = 0.85 - dist * 0.42 + cloud
                col = lerp_rgb(pal.base_dark, pal.base_light, t)
                px[x, y] = col
    else:  # jade
        for y in range(BOARD_H):
            ny = y / BOARD_H
            for x in range(BOARD_W):
                nx = x / BOARD_W
                vein = math.sin((nx * 6.0 + ny * 4.5) * math.pi + math.sin(nx * 16.0) * 0.6)
                mist = math.cos(ny * 9.0 - nx * 5.0) * 0.15
                t = 0.52 + vein * 0.16 + mist
                dx = (nx - 0.5) * 1.8
                dy = (ny - 0.5) * 1.8
                t -= (dx * dx + dy * dy) * 0.12
                if t < 0.5:
                    col = lerp_rgb(pal.base_dark, pal.base_mid, t * 2.0)
                else:
                    col = lerp_rgb(pal.base_mid, pal.base_light, (t - 0.5) * 2.0)
                px[x, y] = col

    # Soften microscopic banding for an organic finish.
    img = img.filter(ImageFilter.GaussianBlur(radius=0.5))
    return img


def draw_board_bevel(img: Image.Image, pal: BoardPalette) -> None:
    """Adds a subtle 3D wooden/stone beveled outer frame matching ref/1.jpg."""
    draw = ImageDraw.Draw(img, "RGBA")
    bevel = 14
    for i in range(bevel):
        alpha_hi = int(130 * (1.0 - i / bevel))
        alpha_sh = int(155 * (1.0 - i / bevel))
        # Top and left bevel highlight
        draw.line([(i, i), (BOARD_W - 1 - i, i)], fill=(*pal.frame_highlight, alpha_hi))
        draw.line([(i, i), (i, BOARD_H - 1 - i)], fill=(*pal.frame_highlight, alpha_hi))
        # Bottom and right bevel shadow
        draw.line(
            [(i, BOARD_H - 1 - i), (BOARD_W - 1 - i, BOARD_H - 1 - i)],
            fill=(*pal.frame_shadow, alpha_sh),
        )
        draw.line(
            [(BOARD_W - 1 - i, i), (BOARD_W - 1 - i, BOARD_H - 1 - i)],
            fill=(*pal.frame_shadow, alpha_sh),
        )
    # Crisp hairline outer edge
    draw.rectangle(
        [0, 0, BOARD_W - 1, BOARD_H - 1],
        outline=(*pal.frame_outer, 230),
        width=2,
    )


def draw_star_mark(
    draw: ImageDraw.ImageDraw,
    cx: int,
    cy: int,
    col_idx: int,
    color: Tuple[int, int, int],
) -> None:
    """Draws traditional Xiangqi corner crosshairs around cannon/soldier points."""
    gap = 9
    arm = 18
    w = 3
    corners: list[Tuple[int, int]] = []
    if col_idx > 0:
        corners.extend([(-1, -1), (-1, 1)])
    if col_idx < 8:
        corners.extend([(1, -1), (1, 1)])
    for dx, dy in corners:
        x0 = cx + dx * gap
        y0 = cy + dy * gap
        draw.line([(x0, y0), (x0 + dx * arm, y0)], fill=color, width=w)
        draw.line([(x0, y0), (x0, y0 + dy * arm)], fill=color, width=w)


def generate_board(pal: BoardPalette) -> Path:
    img = make_board_texture(pal)
    draw_board_bevel(img, pal)
    draw = ImageDraw.Draw(img, "RGBA")

    x_left = PAD_X
    x_right = PAD_X + 8 * STEP_X
    y_top = PAD_Y
    y_bottom = PAD_Y + 9 * STEP_Y

    # Outer double frame (matches ref/1.jpg & ref/2.jpg)
    inset = 16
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

    # 10 horizontal lines
    for r in range(10):
        y = PAD_Y + r * STEP_Y
        width = 4 if r in (0, 9) else 3
        draw.line([(x_left, y), (x_right, y)], fill=(*pal.grid_line, 225), width=width)

    # 9 vertical lines (inner 7 broken across Chu River / Han Border)
    y_river_top = PAD_Y + 4 * STEP_Y
    y_river_bot = PAD_Y + 5 * STEP_Y
    for c in range(9):
        x = PAD_X + c * STEP_X
        if c in (0, 8):
            draw.line([(x, y_top), (x, y_bottom)], fill=(*pal.grid_line, 225), width=4)
        else:
            draw.line([(x, y_top), (x, y_river_top)], fill=(*pal.grid_line, 225), width=3)
            draw.line([(x, y_river_bot), (x, y_bottom)], fill=(*pal.grid_line, 225), width=3)

    # Palace diagonals
    for top_r in (0, 7):
        px1 = PAD_X + 3 * STEP_X
        px2 = PAD_X + 5 * STEP_X
        py1 = PAD_Y + top_r * STEP_Y
        py2 = PAD_Y + (top_r + 2) * STEP_Y
        draw.line([(px1, py1), (px2, py2)], fill=(*pal.grid_line, 200), width=3)
        draw.line([(px2, py1), (px1, py2)], fill=(*pal.grid_line, 200), width=3)

    # Star marks on cannon & soldier positions
    star_coords = [
        (2, 1), (2, 7), (7, 1), (7, 7),
        (3, 0), (3, 2), (3, 4), (3, 6), (3, 8),
        (6, 0), (6, 2), (6, 4), (6, 6), (6, 8),
    ]
    for r, c in star_coords:
        draw_star_mark(draw, PAD_X + c * STEP_X, PAD_Y + r * STEP_Y, c, pal.star_line)

    # River calligraphy ("楚 河" / "漢 界") using full-CJK Kaiti font (supports 漢)
    river_font = load_font(["STKAITI.TTF", "simkai.ttf", "SIMLI.TTF"], size=68)
    river_y = (y_river_top + y_river_bot) // 2
    left_x = PAD_X + int(2.05 * STEP_X)
    right_x = PAD_X + int(5.95 * STEP_X)
    draw.text(
        (left_x, river_y),
        "楚 河",
        font=river_font,
        fill=(*pal.river_text, 220),
        anchor="mm",
        stroke_width=1,
        stroke_fill=(*pal.river_text, 90),
    )
    draw.text(
        (right_x, river_y),
        "漢 界",
        font=river_font,
        fill=(*pal.river_text, 220),
        anchor="mm",
        stroke_width=1,
        stroke_fill=(*pal.river_text, 90),
    )

    out_dir = SKINS_ROOT / "boards" / pal.asset_key
    out_dir.mkdir(parents=True, exist_ok=True)
    out_path = out_dir / "board.png"
    img.save(out_path, format="PNG", optimize=True)
    return out_path


def make_piece_base(pal: PiecePalette) -> Image.Image:
    """Renders a 2x supersampled 3D lathe-turned circular chess piece base."""
    sz = PIECE_SIZE * PIECE_SUPER  # 320x320
    cx = sz * 0.5
    cy = sz * 0.485
    outer_r = sz * 0.445
    face_r = sz * 0.375

    # Soft directional drop shadow beneath the piece
    shadow = Image.new("RGBA", (sz, sz), (0, 0, 0, 0))
    sdraw = ImageDraw.Draw(shadow)
    sx, sy = cx + 8, cy + 12
    sdraw.ellipse(
        [sx - outer_r * 0.99, sy - outer_r * 0.99, sx + outer_r * 0.99, sy + outer_r * 0.99],
        fill=(24, 15, 8, 128),
    )
    shadow = shadow.filter(ImageFilter.GaussianBlur(radius=9))

    disc = Image.new("RGBA", (sz, sz), (0, 0, 0, 0))
    px = disc.load()

    for y in range(sz):
        dy = y - cy
        for x in range(sz):
            dx = x - cx
            dist = math.hypot(dx, dy)
            if dist > outer_r + 1.5:
                continue

            # Anti-aliased outer edge alpha
            if dist > outer_r - 1.0:
                alpha = clamp_byte((outer_r + 1.0 - dist) * 127.5)
            else:
                alpha = 255
            if alpha <= 0:
                continue

            # Normalized light direction from top-left (-0.65, -0.76)
            nx = dx / max(dist, 1e-5)
            ny = dy / max(dist, 1e-5)
            light = max(-1.0, min(1.0, -(nx * 0.62 + ny * 0.78)))

            if dist > face_r:
                # Turned wooden/stone beveled rim
                bevel_t = (dist - face_r) / max(1.0, outer_r - face_r)
                # Ridge near top edge of bevel, darkens toward bottom outer lip
                shade = 0.52 + light * 0.38 - (bevel_t ** 1.35) * 0.42
                if shade >= 0.5:
                    rgb = lerp_rgb(pal.rim_mid, pal.rim_light, (shade - 0.5) * 2.0)
                else:
                    rgb = lerp_rgb(pal.rim_dark, pal.rim_mid, shade * 2.0)
                # Concentric lathe turning rings on bevel
                if pal.wood_grain:
                    turn_ring = math.sin(dist * 0.85) * 4.5
                    rgb = (
                        clamp_byte(rgb[0] + turn_ring),
                        clamp_byte(rgb[1] + turn_ring * 0.85),
                        clamp_byte(rgb[2] + turn_ring * 0.65),
                    )
            else:
                # Slightly domed top face with radial highlight & wood grain
                r_ratio = dist / face_r
                dome = 0.58 + light * r_ratio * 0.18 - (r_ratio ** 2.4) * 0.22
                if dome >= 0.5:
                    rgb = lerp_rgb(pal.face_mid, pal.face_light, (dome - 0.5) * 2.0)
                else:
                    rgb = lerp_rgb(pal.face_edge, pal.face_mid, dome * 2.0)
                if pal.wood_grain:
                    # Subtle diagonal wood grain + concentric lathe micro-sheen
                    grain = math.sin((x * 0.11 + y * 0.03) + math.sin(y * 0.04) * 1.2) * 5.0
                    lathe = math.sin(dist * 0.55) * 2.0
                    delta = grain + lathe
                    rgb = (
                        clamp_byte(rgb[0] + delta),
                        clamp_byte(rgb[1] + delta * 0.85),
                        clamp_byte(rgb[2] + delta * 0.62),
                    )
                else:
                    sheen = math.sin(dist * 0.32) * 2.2
                    rgb = (
                        clamp_byte(rgb[0] + sheen),
                        clamp_byte(rgb[1] + sheen),
                        clamp_byte(rgb[2] + sheen),
                    )

            px[x, y] = (rgb[0], rgb[1], rgb[2], alpha)

    composed = Image.alpha_composite(shadow, disc)
    draw = ImageDraw.Draw(composed, "RGBA")

    # Carved chamfer transition ring between bevel & top face (warm & subtle)
    r_chamfer = face_r
    draw.ellipse(
        [cx - r_chamfer, cy - r_chamfer, cx + r_chamfer, cy + r_chamfer],
        outline=(*pal.groove_dark, 85),
        width=2,
    )
    draw.ellipse(
        [cx - r_chamfer + 2, cy - r_chamfer + 2, cx + r_chamfer - 2, cy + r_chamfer - 2],
        outline=(*pal.groove_light, 55),
        width=2,
    )
    return composed


def render_face_piece(
    base: Image.Image,
    pal: PiecePalette,
    glyph: str,
    is_red: bool,
    font: ImageFont.FreeTypeFont,
) -> Image.Image:
    """Renders a revealed piece with carved ring & traditional Lishu glyph."""
    img = base.copy()
    draw = ImageDraw.Draw(img, "RGBA")
    sz = img.width
    cx = sz * 0.5
    cy = sz * 0.485

    ring_color = pal.red_ring if is_red else pal.black_ring
    glyph_color = pal.red_glyph if is_red else pal.black_glyph

    # Recessed carved inner ring matching ref/1.jpg
    r_in = sz * 0.326
    draw.ellipse(
        [cx - r_in + 1.5, cy - r_in + 2.0, cx + r_in + 1.5, cy + r_in + 2.0],
        outline=(*pal.groove_light, 85),
        width=4,
    )
    draw.ellipse(
        [cx - r_in, cy - r_in, cx + r_in, cy + r_in],
        outline=(*ring_color, 215),
        width=4,
    )

    # Verify glyph renders non-empty before compositing
    glyph_layer = Image.new("RGBA", (sz, sz), (0, 0, 0, 0))
    gdraw = ImageDraw.Draw(glyph_layer, "RGBA")
    gdraw.text(
        (cx + 1.5, cy + 2.5),
        glyph,
        font=font,
        fill=(*pal.groove_light, 95),
        anchor="mm",
        stroke_width=2,
        stroke_fill=(*pal.groove_light, 60),
    )
    gdraw.text(
        (cx, cy + 1.0),
        glyph,
        font=font,
        fill=(*glyph_color, 248),
        anchor="mm",
        stroke_width=2,
        stroke_fill=(*glyph_color, 210),
    )
    if glyph_layer.getbbox() is None:
        raise RuntimeError(f"Glyph {glyph!r} rendered empty with font {font}")
    img = Image.alpha_composite(img, glyph_layer)

    return img.resize((PIECE_SIZE, PIECE_SIZE), Image.Resampling.LANCZOS)


def render_hidden_piece(
    base: Image.Image, pal: PiecePalette, is_red: bool
) -> Image.Image:
    """Renders a Jieqi hidden back faithfully replicating ref/2.jpg scroll ring."""
    img = base.copy()
    draw = ImageDraw.Draw(img, "RGBA")
    sz = img.width
    cx = sz * 0.5
    cy = sz * 0.485

    ink = pal.hidden_red_ink if is_red else pal.hidden_black_ink
    r_outer = sz * 0.342
    r_inner = sz * 0.252
    r_mid = (r_outer + r_inner) * 0.5

    # Concentric double grooves enclosing the decorative scroll band
    for rad, w in ((r_outer, 4), (r_inner, 4)):
        draw.ellipse(
            [cx - rad + 1.2, cy - rad + 1.8, cx + rad + 1.2, cy + rad + 1.8],
            outline=(*pal.groove_light, 115),
            width=w,
        )
        draw.ellipse(
            [cx - rad, cy - rad, cx + rad, cy + rad],
            outline=(*ink, 215),
            width=w,
        )

    # Subtle tinted recess inside the ornamental band
    band = Image.new("RGBA", (sz, sz), (0, 0, 0, 0))
    bdraw = ImageDraw.Draw(band)
    bdraw.ellipse(
        [cx - r_outer + 2, cy - r_outer + 2, cx + r_outer - 2, cy + r_outer - 2],
        fill=(*ink, 22),
    )
    bdraw.ellipse(
        [cx - r_inner - 2, cy - r_inner - 2, cx + r_inner + 2, cy + r_inner + 2],
        fill=(0, 0, 0, 0),
    )
    img = Image.alpha_composite(img, band)
    draw = ImageDraw.Draw(img, "RGBA")

    # Continuous cloud-scroll / Huiwen motif around the ring (12 symmetric units)
    units = 12
    band_half = (r_outer - r_inner) * 0.35
    for k in range(units):
        a0 = (k / units) * math.tau
        a1 = ((k + 1) / units) * math.tau
        amid = (a0 + a1) * 0.5

        # S-scroll wave along the circular band
        pts: list[Tuple[float, float]] = []
        steps = 18
        for s in range(steps + 1):
            t = s / steps
            ang = a0 + (a1 - a0) * t
            rad = r_mid + math.sin(t * math.tau) * band_half
            pts.append((cx + math.cos(ang) * rad, cy + math.sin(ang) * rad))
        draw.line(pts, fill=(*ink, 195), width=3, joint="curve")

        # Small spiral curls & bead dots at crests matching ref/2.jpg carvings
        for frac, sign in ((0.25, 1.0), (0.75, -1.0)):
            ang = a0 + (a1 - a0) * frac
            rc = r_mid + sign * band_half * 0.55
            px_c = cx + math.cos(ang) * rc
            py_c = cy + math.sin(ang) * rc
            curl_r = 4.2
            draw.ellipse(
                [px_c - curl_r, py_c - curl_r, px_c + curl_r, py_c + curl_r],
                outline=(*ink, 185),
                width=2,
            )

        # Connector dot between adjacent scroll units
        dot_x = cx + math.cos(amid) * r_mid
        dot_y = cy + math.sin(amid) * r_mid
        draw.ellipse(
            [dot_x - 2.2, dot_y - 2.2, dot_x + 2.2, dot_y + 2.2],
            fill=(*ink, 200),
        )

    # Fine inner hairline inside the clean wooden medallion center
    r_medallion = r_inner - 6
    draw.ellipse(
        [cx - r_medallion, cy - r_medallion, cx + r_medallion, cy + r_medallion],
        outline=(*pal.groove_light, 90),
        width=2,
    )

    return img.resize((PIECE_SIZE, PIECE_SIZE), Image.Resampling.LANCZOS)


def generate_piece_pack(pal: PiecePalette) -> list[Path]:
    out_dir = SKINS_ROOT / "pieces" / pal.asset_key
    out_dir.mkdir(parents=True, exist_ok=True)

    # SIMLI.TTF (Lishu) supports full Traditional Chinese glyphs matching ref/1.jpg
    glyph_font = load_font(["SIMLI.TTF", "STKAITI.TTF", "simkai.ttf"], size=146)
    base = make_piece_base(pal)
    written: list[Path] = []

    for name, glyph in RED_GLYPHS.items():
        p = out_dir / f"r_{name}.png"
        render_face_piece(base, pal, glyph, is_red=True, font=glyph_font).save(
            p, format="PNG", optimize=True
        )
        written.append(p)

    for name, glyph in BLACK_GLYPHS.items():
        p = out_dir / f"b_{name}.png"
        render_face_piece(base, pal, glyph, is_red=False, font=glyph_font).save(
            p, format="PNG", optimize=True
        )
        written.append(p)

    for prefix, is_red in (("r_hidden", True), ("b_hidden", False)):
        p = out_dir / f"{prefix}.png"
        render_hidden_piece(base, pal, is_red=is_red).save(
            p, format="PNG", optimize=True
        )
        written.append(p)

    return written


def main() -> None:
    print(f"[skins] Generating static skin assets -> {SKINS_ROOT}")
    for bpal in BOARD_PALETTES:
        path = generate_board(bpal)
        print(f"  board: {path.relative_to(ROOT_DIR)} ({os.path.getsize(path) // 1024} KB)")
    for ppal in PIECE_PALETTES:
        paths = generate_piece_pack(ppal)
        total_kb = sum(os.path.getsize(p) for p in paths) // 1024
        print(f"  pieces: {ppal.asset_key} ({len(paths)} PNGs, {total_kb} KB total)")
    print("[skins] Done.")


if __name__ == "__main__":
    main()
