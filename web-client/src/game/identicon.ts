/**
 * Deterministic GitHub-style 5x5 horizontally symmetric pixel identicon generator.
 *
 * Produces a lightweight inline SVG data URL with a curated low-saturation
 * modern/oriental palette on a clean light background. Same seed always yields
 * the exact same identicon; results are memoized per session.
 */

const PALETTE: readonly string[] = [
  '#4d7c6f', // 青玉 Jade
  '#a64b42', // 朱砂 Cinnabar
  '#46648a', // 靛蓝 Indigo
  '#9e7840', // 鎏金 Ochre
  '#7c4f6b', // 寒梅 Plum
  '#4c6d7a', // 黛青 Slate
  '#607d4b', // 翠竹 Bamboo
  '#8f5a3c', // 檀木 Cedar
  '#5a5a82', // 暮紫 Dusk
  '#3f7676', // 苍松 Pine
  '#9c6848', // 琥珀 Amber
  '#636b78', // 烟灰 Ink
];

const BG_COLOR = '#f2f3f5';
const identiconCache = new Map<string, string>();

function fnv1a32(input: string, offsetSeed = 2166136261): number {
  let hash = offsetSeed >>> 0;
  for (let i = 0; i < input.length; i++) {
    hash ^= input.charCodeAt(i);
    hash = Math.imul(hash, 16777619) >>> 0;
  }
  return hash >>> 0;
}

/**
 * Generates a deterministic 5x5 symmetric pixel identicon SVG data URL for a
 * user seed (e.g. UID or nickname).
 */
export function getIdenticonDataUrl(seed: string | number): string {
  const key = String(seed ?? 'guest').trim() || 'guest';
  const cached = identiconCache.get(key);
  if (cached) {
    return cached;
  }

  const h1 = fnv1a32(key);
  const h2 = fnv1a32(`${key}#xq`, 0x9e3779b9);
  const fg = PALETTE[h1 % PALETTE.length];

  // 5 rows x 3 left/center columns (15 bits), mirrored across column 2.
  const rects: string[] = [];
  let filled = 0;
  const cells: boolean[][] = Array.from({ length: 5 }, () =>
    Array.from({ length: 5 }, () => false),
  );

  for (let r = 0; r < 5; r++) {
    for (let c = 0; c < 3; c++) {
      const bitIndex = r * 3 + c;
      const bit = ((h2 >>> bitIndex) & 1) === 1;
      if (bit) {
        cells[r][c] = true;
        cells[r][4 - c] = true;
        filled += c === 2 ? 1 : 2;
      }
    }
  }

  // Ensure visual balance (never sparse/empty).
  if (filled < 6) {
    cells[1][2] = true;
    cells[2][1] = true;
    cells[2][3] = true;
    cells[3][2] = true;
  }

  const pad = 6;
  const cell = 9.6; // 6 + 5*9.6 + 6 = 60
  for (let r = 0; r < 5; r++) {
    for (let c = 0; c < 5; c++) {
      if (!cells[r][c]) continue;
      const x = (pad + c * cell).toFixed(1);
      const y = (pad + r * cell).toFixed(1);
      rects.push(`<rect x="${x}" y="${y}" width="9.8" height="9.8" fill="${fg}"/>`);
    }
  }

  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 60 60" shape-rendering="crispEdges"><rect width="60" height="60" fill="${BG_COLOR}"/>${rects.join('')}</svg>`;
  const dataUrl = `data:image/svg+xml;utf8,${encodeURIComponent(svg)}`;
  identiconCache.set(key, dataUrl);
  return dataUrl;
}
