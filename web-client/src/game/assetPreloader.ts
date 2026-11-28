import {
  BOARD_SKINS,
  PIECE_SKINS,
  getBoardAssetUrl,
  getPieceAssetUrl,
  getSkinPreviewImageUrl,
  withAssetVersion,
} from './boardRenderer';
import {
  DEFAULT_BOARD_SKIN_ID,
  DEFAULT_PIECE_SKIN_ID,
  PieceType,
  type PieceTypeValue,
  Side,
  type SideValue,
} from './types';

export interface PreloadProgress {
  loaded: number;
  total: number;
  percent: number;
  currentLabel: string;
}

export interface PreloadPriority {
  boardSkinId?: number;
  pieceSkinIds?: number[];
}

interface AssetEntry {
  url: string;
  label: string;
}

export const AI_AVATAR_URL = withAssetVersion('/assets/ai-avatar.png');

const PRELOAD_CONCURRENCY = 8;
const SINGLE_IMAGE_TIMEOUT_MS = 6_000;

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
let inflightPreload: Promise<void> | null = null;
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
 * ordering currently equipped/default skins first for fastest first-paint readiness.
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

  // 1. Prioritize active/default board & piece skins and AI avatar first.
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

  add(AI_AVATAR_URL, 'AI 对手头像');

  // 2. Queue remaining catalog skins for seamless in-session switching.
  for (const board of Object.values(BOARD_SKINS)) {
    addBoardSkin(board.id);
  }

  for (const piece of Object.values(PIECE_SKINS)) {
    addPieceSkin(piece.id);
  }

  return entries;
}

function loadSingleImage(url: string): Promise<void> {
  return new Promise((resolve) => {
    const img = new Image();
    img.decoding = 'async';
    let settled = false;
    let timer: number | null = null;
    const finish = (): void => {
      if (settled) return;
      settled = true;
      if (timer !== null) {
        window.clearTimeout(timer);
        timer = null;
      }
      img.onload = null;
      img.onerror = null;
      resolve();
    };
    timer = window.setTimeout(finish, SINGLE_IMAGE_TIMEOUT_MS);
    img.onload = () => {
      if (typeof img.decode === 'function') {
        void img.decode().then(finish, finish);
      } else {
        finish();
      }
    };
    img.onerror = finish;
    img.src = url;
  });
}

function emitProgress(next: PreloadProgress): void {
  latestProgress = next;
  for (const listener of progressListeners) {
    listener(next);
  }
}

/**
 * Concurrently preloads all active game assets with bounded concurrency and
 * fault tolerance (individual image errors never block completion).
 */
export function preloadAllGameAssets(
  onProgress?: (progress: PreloadProgress) => void,
  priority?: PreloadPriority,
): Promise<void> {
  if (assetsPreloaded) {
    const entries = collectGameAssetEntries(priority);
    const done: PreloadProgress = {
      loaded: entries.length,
      total: entries.length,
      percent: 100,
      currentLabel: '资源已就绪',
    };
    onProgress?.(done);
    return Promise.resolve();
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

  const entries = collectGameAssetEntries(priority);
  const total = entries.length;
  if (total === 0) {
    assetsPreloaded = true;
    emitProgress({ loaded: 0, total: 0, percent: 100, currentLabel: '资源已就绪' });
    if (onProgress) {
      progressListeners.delete(onProgress);
    }
    return Promise.resolve();
  }

  let loaded = 0;
  let cursor = 0;

  emitProgress({
    loaded: 0,
    total,
    percent: 0,
    currentLabel: `正在加载 ${entries[0].label}`,
  });

  const worker = async (): Promise<void> => {
    while (cursor < total) {
      const idx = cursor;
      cursor += 1;
      const entry = entries[idx];
      await loadSingleImage(entry.url);
      loaded += 1;
      const percent = Math.min(100, Math.round((loaded / total) * 100));
      emitProgress({
        loaded,
        total,
        percent,
        currentLabel: loaded >= total ? '资源加载完成，即将入局…' : `正在加载 ${entry.label}`,
      });
    }
  };

  const workerCount = Math.min(PRELOAD_CONCURRENCY, total);
  const workers = Array.from({ length: workerCount }, () => worker());

  inflightPreload = Promise.all(workers)
    .then(() => {
      assetsPreloaded = true;
    })
    .finally(() => {
      inflightPreload = null;
      if (onProgress) {
        progressListeners.delete(onProgress);
      }
    });

  return inflightPreload;
}
