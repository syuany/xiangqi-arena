import readyStampUrl from '../assets/stamps/ready-stamp.webp';
import {
  BOARD_SKINS,
  PIECE_SKINS,
  getBoardAssetUrl,
  getPieceAssetUrl,
  getSkinPreviewImageUrl,
  withAssetVersion,
} from './boardRenderer';
import { soundEngine } from './sound';
import {
  DEFAULT_BOARD_SKIN_ID,
  DEFAULT_PIECE_SKIN_ID,
  PieceType,
  type PieceTypeValue,
  Side,
  type SideValue,
} from './types';

/** Progress snapshot emitted while preloading static game assets. */
export interface PreloadProgress {
  loaded: number;
  total: number;
  percent: number;
  currentLabel: string;
}

/** Optional skin IDs prioritized ahead of secondary catalog skins. */
export interface PreloadPriority {
  boardSkinId?: number;
  pieceSkinIds?: number[];
}

/** Outcome of a full game-asset preload pass. */
export interface PreloadResult {
  ok: boolean;
  failedCount: number;
  failedUrls: string[];
}

interface AssetEntry {
  url: string;
  label: string;
}

interface FontEntry {
  descriptor: string;
  sampleText: string;
  label: string;
}

type PreloadTask =
  | { kind: 'font'; descriptor: string; sampleText: string; label: string }
  | { kind: 'image'; url: string; label: string };

/** Versioned static URL for the AI opponent avatar image. */
export const AI_AVATAR_URL = withAssetVersion('/assets/ai-avatar.png');

const PRELOAD_CONCURRENCY = 4;
const SINGLE_IMAGE_TIMEOUT_MS = 15_000;
const SINGLE_IMAGE_MAX_RETRIES = 1;
const IMAGE_RETRY_DELAY_MS = 500;
const SINGLE_FONT_TIMEOUT_MS = 10_000;
const PERCENT_MAX = 100;

const PRELOAD_FONTS: readonly FontEntry[] = [
  { descriptor: '16px XiangqiNotoSerif', sampleText: '揭棋', label: '字体 · 思源宋体' },
  { descriptor: '16px XiangqiZhuokai', sampleText: '开始登录', label: '字体 · 江西拙楷' },
];

const PRELOAD_SIDES: readonly SideValue[] = [Side.RED, Side.BLACK];
const PRELOAD_PIECE_TYPES: readonly PieceTypeValue[] = [
  PieceType.HIDDEN,
  PieceType.GENERAL,
  PieceType.ADVISOR,
  PieceType.ELEPHANT,
  PieceType.HORSE,
  PieceType.CHARIOT,
  PieceType.CANNON,
  PieceType.SOLDIER,
];

let assetsPreloaded = false;
let inflightPreload: Promise<PreloadResult> | null = null;
let inflightFontPreload: Promise<void> | null = null;
const loadedImageUrls = new Set<string>();
const loadedFontDescriptors = new Set<string>();
let latestProgress: PreloadProgress = {
  loaded: 0,
  total: 0,
  percent: 0,
  currentLabel: '正在准备棋盘与棋子资源…',
};
const progressListeners = new Set<(progress: PreloadProgress) => void>();

/** Returns true if all game static assets have already been preloaded in this session. */
export function isAssetsPreloaded(): boolean {
  return assetsPreloaded;
}

/**
 * Collects a deduplicated list of all active board, piece, preview, and AI avatar URLs,
 * ordering AI avatar first, then currently equipped/default skins, then remaining catalog skins.
 */
export function collectGameAssetEntries(priority?: PreloadPriority): AssetEntry[] {
  const seen = new Set<string>();
  const entries: AssetEntry[] = [];

  const add = (url: string, label: string): void => {
    if (!seen.has(url)) {
      seen.add(url);
      entries.push({ url, label });
    }
  };

  const addBoardSkin = (skinId: number): void => {
    const board = BOARD_SKINS[skinId];
    if (!board) return;
    add(getBoardAssetUrl(board.id), `棋盘 · ${board.name}`);
    add(getSkinPreviewImageUrl(board.id), `棋盘预览 · ${board.name}`);
  };

  const addPieceSkin = (skinId: number): void => {
    const piece = PIECE_SKINS[skinId];
    if (!piece) return;
    add(getSkinPreviewImageUrl(piece.id), `棋子预览 · ${piece.name}`);
    for (const side of PRELOAD_SIDES) {
      for (const pieceType of PRELOAD_PIECE_TYPES) {
        add(
          getPieceAssetUrl(
            piece.id,
            side,
            pieceType,
            pieceType === PieceType.HIDDEN,
          ),
          `棋子 · ${piece.name}`,
        );
      }
    }
  };

  // 1. Prioritize AI avatar and ready stamp first, followed by active/default skins.
  add(AI_AVATAR_URL, 'AI 对手头像');
  add(readyStampUrl, '对局印章');

  if (priority?.boardSkinId) {
    addBoardSkin(priority.boardSkinId);
  }
  addBoardSkin(DEFAULT_BOARD_SKIN_ID);

  if (priority?.pieceSkinIds) {
    for (const pid of priority.pieceSkinIds) {
      addPieceSkin(pid);
    }
  }
  addPieceSkin(DEFAULT_PIECE_SKIN_ID);

  // 2. Queue remaining catalog skins for seamless in-session switching.
  for (const board of Object.values(BOARD_SKINS)) {
    addBoardSkin(board.id);
  }

  for (const piece of Object.values(PIECE_SKINS)) {
    addPieceSkin(piece.id);
  }

  return entries;
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => {
    window.setTimeout(resolve, ms);
  });
}

function loadSingleImageAttempt(url: string): Promise<boolean> {
  return new Promise((resolve) => {
    const img = new Image();
    img.decoding = 'async';
    let settled = false;
    let timer: number | null = null;
    const finish = (ok: boolean): void => {
      if (settled) return;
      settled = true;
      if (timer !== null) {
        window.clearTimeout(timer);
        timer = null;
      }
      img.onload = null;
      img.onerror = null;
      resolve(ok);
    };
    timer = window.setTimeout(() => finish(false), SINGLE_IMAGE_TIMEOUT_MS);
    img.onload = () => {
      const valid = img.complete && img.naturalWidth > 0;
      if (!valid) {
        finish(false);
        return;
      }
      if (typeof img.decode === 'function') {
        void img.decode().then(
          () => finish(true),
          () => finish(img.complete && img.naturalWidth > 0),
        );
      } else {
        finish(true);
      }
    };
    img.onerror = () => finish(false);
    img.src = url;
  });
}

async function loadSingleImageWithRetry(url: string): Promise<boolean> {
  if (loadedImageUrls.has(url)) {
    return true;
  }
  for (let attempt = 0; attempt <= SINGLE_IMAGE_MAX_RETRIES; attempt++) {
    if (attempt > 0) {
      await sleep(IMAGE_RETRY_DELAY_MS);
    }
    const ok = await loadSingleImageAttempt(url);
    if (ok) {
      loadedImageUrls.add(url);
      return true;
    }
  }
  return false;
}

async function loadSingleFont(descriptor: string, sampleText: string): Promise<void> {
  if (loadedFontDescriptors.has(descriptor)) {
    return;
  }
  if (
    typeof document === 'undefined' ||
    !('fonts' in document) ||
    typeof document.fonts?.load !== 'function'
  ) {
    loadedFontDescriptors.add(descriptor);
    return;
  }
  let timer: number | null = null;
  try {
    await Promise.race([
      document.fonts.load(descriptor, sampleText),
      new Promise<void>((resolve) => {
        timer = window.setTimeout(resolve, SINGLE_FONT_TIMEOUT_MS);
      }),
    ]);
    loadedFontDescriptors.add(descriptor);
  } catch {
    // Gracefully degrade to CSS fallback fonts if WebFont loading fails.
  } finally {
    if (timer !== null) {
      window.clearTimeout(timer);
      timer = null;
    }
  }
}

/**
 * Eagerly loads all bundled subsetted WebFonts in parallel on initial website
 * entry. Idempotent and safe to call repeatedly; resolves once all font faces
 * settle (or time out gracefully to CSS fallbacks).
 */
export function preloadWebFonts(): Promise<void> {
  if (PRELOAD_FONTS.every((font) => loadedFontDescriptors.has(font.descriptor))) {
    return Promise.resolve();
  }
  if (inflightFontPreload) {
    return inflightFontPreload;
  }
  inflightFontPreload = Promise.all(
    PRELOAD_FONTS.map((font) => loadSingleFont(font.descriptor, font.sampleText)),
  )
    .then(() => undefined)
    .finally(() => {
      inflightFontPreload = null;
    });
  return inflightFontPreload;
}

function emitProgress(next: PreloadProgress): void {
  latestProgress = next;
  for (const listener of progressListeners) {
    listener(next);
  }
}

/**
 * Concurrently preloads all custom WebFonts and active game image assets (with
 * bounded concurrency and automatic retry) and kicks off Web Audio sample
 * preloading.
 *
 * Returns a {@link PreloadResult} indicating whether every required asset
 * loaded cleanly. Never marks {@link isAssetsPreloaded} true if any image
 * asset fails.
 */
export function preloadAllGameAssets(
  onProgress?: (progress: PreloadProgress) => void,
  priority?: PreloadPriority,
): Promise<PreloadResult> {
  soundEngine.preload();

  if (assetsPreloaded) {
    const entries = collectGameAssetEntries(priority);
    const total = PRELOAD_FONTS.length + entries.length;
    const done: PreloadProgress = {
      loaded: total,
      total,
      percent: PERCENT_MAX,
      currentLabel: '资源已就绪',
    };
    onProgress?.(done);
    return Promise.resolve({ ok: true, failedCount: 0, failedUrls: [] });
  }

  if (onProgress) {
    progressListeners.add(onProgress);
  }

  if (inflightPreload) {
    onProgress?.(latestProgress);
    return inflightPreload.finally(() => {
      if (onProgress) {
        progressListeners.delete(onProgress);
      }
    });
  }

  const imageEntries = collectGameAssetEntries(priority);
  const tasks: PreloadTask[] = [
    ...PRELOAD_FONTS.map(
      (font): PreloadTask => ({
        kind: 'font',
        descriptor: font.descriptor,
        sampleText: font.sampleText,
        label: font.label,
      }),
    ),
    ...imageEntries.map(
      (entry): PreloadTask => ({
        kind: 'image',
        url: entry.url,
        label: entry.label,
      }),
    ),
  ];
  const total = tasks.length;
  if (total === 0) {
    assetsPreloaded = true;
    emitProgress({
      loaded: 0,
      total: 0,
      percent: PERCENT_MAX,
      currentLabel: '资源已就绪',
    });
    if (onProgress) {
      progressListeners.delete(onProgress);
    }
    return Promise.resolve({ ok: true, failedCount: 0, failedUrls: [] });
  }

  let completed = 0;
  let cursor = 0;
  const failedUrls: string[] = [];

  emitProgress({
    loaded: 0,
    total,
    percent: 0,
    currentLabel: `正在加载 ${tasks[0].label}`,
  });

  const worker = async (): Promise<void> => {
    while (cursor < total) {
      const idx = cursor;
      cursor += 1;
      const task = tasks[idx];
      if (task.kind === 'font') {
        await loadSingleFont(task.descriptor, task.sampleText);
      } else {
        const ok = await loadSingleImageWithRetry(task.url);
        if (!ok) {
          failedUrls.push(task.url);
        }
      }
      completed += 1;
      const percent = Math.min(
        PERCENT_MAX,
        Math.round((completed / total) * PERCENT_MAX),
      );
      emitProgress({
        loaded: completed,
        total,
        percent,
        currentLabel:
          completed >= total
            ? failedUrls.length === 0
              ? '资源加载完成，即将入局…'
              : '部分资源加载失败'
            : `正在加载 ${task.label}`,
      });
    }
  };

  const workerCount = Math.min(PRELOAD_CONCURRENCY, total);
  const workers = Array.from({ length: workerCount }, () => worker());

  inflightPreload = Promise.all(workers)
    .then((): PreloadResult => {
      const ok = failedUrls.length === 0;
      if (ok) {
        assetsPreloaded = true;
      }
      return {
        ok,
        failedCount: failedUrls.length,
        failedUrls: [...failedUrls],
      };
    })
    .finally(() => {
      inflightPreload = null;
      if (onProgress) {
        progressListeners.delete(onProgress);
      }
    });

  return inflightPreload;
}
