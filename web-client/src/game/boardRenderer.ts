import {
  DEFAULT_BOARD_SKIN_ID,
  DEFAULT_PIECE_SKIN_ID,
  type Move,
  PieceType,
  type PieceTypeValue,
  type Position,
  Side,
  type SideValue,
  type VisiblePiece,
} from './types';

const BOARD_ROWS = 10;
const BOARD_COLS = 9;
const MAX_ROW_INDEX = BOARD_ROWS - 1;
const MAX_COL_INDEX = BOARD_COLS - 1;
const BASE_PAD_RATIO_X = 48 / 540;
const BASE_PAD_RATIO_Y = 48 / 600;
const HIT_RADIUS_RATIO = 0.48;
const PIECE_DRAW_RATIO = 0.94;
const LAST_MOVE_ORIGIN_RATIO = 0.22;
const LAST_MOVE_ORIGIN_DOT_RATIO = 0.082;
const LAST_MOVE_DEST_RATIO = 0.395;
const LEGAL_DOT_RADIUS_RATIO = 0.16;
const LEGAL_DOT_MIN_RADIUS_PX = 4.5;
const LEGAL_CAPTURE_RING_RATIO = 0.43;
const HINT_ORIGIN_DOT_RATIO = 0.105;
const HINT_ORIGIN_DOT_MIN_PX = 4.2;
const HINT_START_OFFSET_RATIO = 0.15;
const HINT_SHAFT_START_HALF_W_RATIO = 0.048;
const HINT_SHAFT_END_HALF_W_RATIO = 0.08;
const HINT_ARROW_HEAD_LEN_RATIO = 0.34;
const HINT_ARROW_HEAD_MIN_LEN_PX = 13;
const HINT_ARROW_HEAD_HALF_W_RATIO = 0.21;
const HINT_TARGET_HALO_RATIO = 0.42;
const MAX_DPR = 2.5;
const IMAGE_RETRY_COOLDOWN_MS = 3000;
const SKINS_BASE_PATH = '/assets/skins';
const ASSET_CONTENT_VERSION =
  typeof __ASSET_CONTENT_VERSION__ === 'string' && __ASSET_CONTENT_VERSION__
    ? __ASSET_CONTENT_VERSION__
    : 'dev';

/** Appends the content-hash version query parameter to a fixed-path static asset URL. */
export function withAssetVersion(url: string): string {
  const sep = url.includes('?') ? '&' : '?';
  return `${url}${sep}v=${encodeURIComponent(ASSET_CONTENT_VERSION)}`;
}

const SELECT_LIFT_DURATION_MS = 125;
const SELECT_LIFT_MAX_PX = 7;
const SELECT_SCALE_BOOST = 0.075;
const SELECT_TILT_RAD = -0.075;

const MOVE_FLIGHT_DURATION_MS = 205;
const CAPTURE_FLIGHT_DURATION_MS = 260;
const ROLLBACK_FLIGHT_DURATION_MS = 110;
const MOVE_FLIGHT_ARC_PX = 16;
const MOVE_FLIGHT_SCALE_BOOST = 0.08;
const CAPTURE_FLIGHT_ARC_PX = 28;
const CAPTURE_FLIGHT_SCALE_BOOST = 0.14;
const CAPTURE_TILT_RAD = 0.14;
const REVEAL_FLIP_DURATION_MS = 290;
const REVEAL_FLIP_LIFT_PX = 9;
const MIN_FLIP_SCALE_Y = 0.04;
const UNDO_FLIGHT_DURATION_MS = 220;
const UNDO_FLIGHT_ARC_PX = 14;
const UNDO_REVIVE_DURATION_MS = 220;
const INVALID_SHAKE_DURATION_MS = 220;
const INVALID_SHAKE_AMPLITUDE_RATIO = 0.08;
const INVALID_SHAKE_CYCLES = 4;

const ALL_PRELOAD_PIECE_TYPES: readonly PieceTypeValue[] = [
  PieceType.HIDDEN,
  PieceType.GENERAL,
  PieceType.ADVISOR,
  PieceType.ELEPHANT,
  PieceType.HORSE,
  PieceType.CHARIOT,
  PieceType.CANNON,
  PieceType.SOLDIER,
];

const ALL_PRELOAD_SIDES: readonly SideValue[] = [Side.RED, Side.BLACK];

/** Metadata for a static board skin pack. */
export interface BoardSkinMeta {
  id: number;
  name: string;
  assetKey: string;
}

/** Metadata for a static piece skin pack. */
export interface PieceSkinMeta {
  id: number;
  name: string;
  assetKey: string;
}

/** Built-in static board skin packs aligned with `deploy/sql/001_init.sql`. */
export const BOARD_SKINS: Readonly<Record<number, BoardSkinMeta>> = {
  1: {
    id: 1,
    name: '经典红木棋盘',
    assetKey: 'board_classic_wood',
  },
  3: {
    id: 3,
    name: '墨玉鎏金棋盘',
    assetKey: 'board_jade_gold',
  },
  4: {
    id: 4,
    name: '游园惊梦棋盘',
    assetKey: 'board_peony_garden',
  },
  5: {
    id: 5,
    name: '鎏金岁月棋盘',
    assetKey: 'board_gilded_years',
  },
  6: {
    id: 6,
    name: '龙腾天坛棋盘',
    assetKey: 'board_dragon_tiantan',
  },
  7: {
    id: 7,
    name: '皮影戏棋盘',
    assetKey: 'board_shadow_puppet',
  },
  8: {
    id: 8,
    name: '朱漆雕龙棋盘',
    assetKey: 'board_cinnabar_dragon',
  },
  9: {
    id: 9,
    name: '问道武当棋盘',
    assetKey: 'board_wudang_ink',
  },
  10: {
    id: 10,
    name: '盘古开天棋盘',
    assetKey: 'board_pangu_stone',
  },
};

/** Built-in static piece skin packs aligned with `deploy/sql/001_init.sql`. */
export const PIECE_SKINS: Readonly<Record<number, PieceSkinMeta>> = {
  101: {
    id: 101,
    name: '传统檀木棋子',
    assetKey: 'piece_classic_wood',
  },
  104: {
    id: 104,
    name: '宋韵通宝棋子',
    assetKey: 'piece_song_coin',
  },
  105: {
    id: 105,
    name: '林间石径棋子',
    assetKey: 'piece_forest_stone',
  },
  106: {
    id: 106,
    name: '烽火棋驹棋子',
    assetKey: 'piece_beacon_gold',
  },
  107: {
    id: 107,
    name: '墨染武当棋子',
    assetKey: 'piece_wudang_ink',
  },
};

const PIECE_FILE_STEMS: Readonly<Record<PieceTypeValue, string>> = {
  [PieceType.NONE]: 'hidden',
  [PieceType.HIDDEN]: 'hidden',
  [PieceType.GENERAL]: 'general',
  [PieceType.ADVISOR]: 'advisor',
  [PieceType.ELEPHANT]: 'elephant',
  [PieceType.HORSE]: 'horse',
  [PieceType.CHARIOT]: 'chariot',
  [PieceType.CANNON]: 'cannon',
  [PieceType.SOLDIER]: 'soldier',
};

/** Resolves board skin metadata by ID, falling back to Classic Wood (1). */
export function resolveBoardSkin(skinId?: number): BoardSkinMeta {
  if (skinId !== undefined && BOARD_SKINS[skinId]) {
    return BOARD_SKINS[skinId];
  }
  return BOARD_SKINS[DEFAULT_BOARD_SKIN_ID];
}

/** Resolves piece skin metadata by ID, falling back to Classic Wood (101). */
export function resolvePieceSkin(skinId?: number): PieceSkinMeta {
  if (skinId !== undefined && PIECE_SKINS[skinId]) {
    return PIECE_SKINS[skinId];
  }
  return PIECE_SKINS[DEFAULT_PIECE_SKIN_ID];
}

/** Returns the versioned static PNG URL for the specified board skin ID. */
export function getBoardAssetUrl(skinId?: number): string {
  const meta = resolveBoardSkin(skinId);
  return withAssetVersion(`${SKINS_BASE_PATH}/boards/${meta.assetKey}/board.png`);
}

/** Returns the versioned static PNG URL for a single piece (face-up or hidden back). */
export function getPieceAssetUrl(
  skinId: number | undefined,
  side: SideValue,
  type: PieceTypeValue,
  isHidden = false,
): string {
  const meta = resolvePieceSkin(skinId);
  const sidePrefix = side === Side.BLACK ? 'b' : 'r';
  const stem =
    isHidden || type === PieceType.HIDDEN
      ? 'hidden'
      : PIECE_FILE_STEMS[type] ?? 'hidden';
  return withAssetVersion(
    `${SKINS_BASE_PATH}/pieces/${meta.assetKey}/${sidePrefix}_${stem}.png`,
  );
}

/** Returns the static preview thumbnail URL for any shop skin ID. */
export function getSkinPreviewImageUrl(skinId: number): string {
  if (BOARD_SKINS[skinId]) {
    return getBoardAssetUrl(skinId);
  }
  if (PIECE_SKINS[skinId]) {
    return getPieceAssetUrl(skinId, Side.RED, PieceType.GENERAL, false);
  }
  return getBoardAssetUrl(DEFAULT_BOARD_SKIN_ID);
}

/** Rendering options for a single Xiangqi/Jieqi board frame. */
export interface RenderOptions {
  pieces: VisiblePiece[];
  selected?: Position | null;
  legalTargets?: readonly Position[];
  lastMove?: Move | null;
  hintMove?: Move | null;
  perspective?: SideValue;
  boardSkinId?: number;
  pieceSkinId?: number;
  redPieceSkinId?: number;
  blackPieceSkinId?: number;
}

/** Single piece returning to its previous square during an undo animation. */
export interface UndoMoveItem {
  from: Position;
  to: Position;
  side: SideValue;
  beforeType: PieceTypeValue;
  beforeIsHidden: boolean;
  afterType: PieceTypeValue;
  afterIsHidden: boolean;
  rehide: boolean;
  delayMs?: number;
}

/** Captured piece fading back onto the board during an undo animation. */
export interface UndoReviveItem {
  piece: VisiblePiece;
  delayMs?: number;
}

/** Parameters describing a reverse-flight undo animation (supports 1-step & 2-step). */
export interface UndoAnimationParams {
  moves: UndoMoveItem[];
  revived: UndoReviveItem[];
}

/** Parameters describing a move flight (and optional hidden reveal flip). */
export interface MoveAnimationParams {
  from: Position;
  to: Position;
  side: SideValue;
  finalType: PieceTypeValue;
  revealed: boolean;
  finalIsHidden: boolean;
  captured?: boolean;
  capturedPiece?: VisiblePiece | null;
}

/** Parameters describing an immediate local optimistic move or rollback. */
export interface OptimisticMoveParams {
  from: Position;
  to: Position;
  side: SideValue;
  type: PieceTypeValue;
  isHidden: boolean;
  captured?: boolean;
  capturedPiece?: VisiblePiece | null;
}

interface CachedImage {
  img: HTMLImageElement;
  loaded: boolean;
  retried: boolean;
  retryAfterMs: number;
}

interface LiftAnim {
  key: string;
  pos: Position;
  startTime: number;
  fromProgress: number;
  toProgress: number;
}

interface ActiveMoveAnim {
  from: Position;
  to: Position;
  side: SideValue;
  finalType: PieceTypeValue;
  revealed: boolean;
  finalIsHidden: boolean;
  captured: boolean;
  capturedPiece: VisiblePiece | null;
  startTime: number;
  flightDurationMs: number;
  startLiftPx: number;
  startTiltRad: number;
  startOverrideFrac?: number;
  originToPos?: Position;
}

interface ActiveUndoAnim {
  startTime: number;
  totalDurationMs: number;
  moves: UndoMoveItem[];
  revived: UndoReviveItem[];
}

interface ActiveInvalidShakeAnim {
  key: string;
  startTime: number;
}

function posKey(pos: Position): string {
  return `${pos.row},${pos.col}`;
}

function samePos(a: Position, b: Position): boolean {
  return a.row === b.row && a.col === b.col;
}

function clamp01(value: number): number {
  if (value <= 0) return 0;
  if (value >= 1) return 1;
  return value;
}

function easeOutCubic(t: number): number {
  const inv = 1 - clamp01(t);
  return 1 - inv * inv * inv;
}

function easeInOutQuad(t: number): number {
  const c = clamp01(t);
  return c < 0.5 ? 2 * c * c : 1 - Math.pow(-2 * c + 2, 2) / 2;
}

function evalLiftProgress(anim: LiftAnim, now: number): number {
  const t = clamp01((now - anim.startTime) / SELECT_LIFT_DURATION_MS);
  const eased = easeOutCubic(t);
  return anim.fromProgress + (anim.toProgress - anim.fromProgress) * eased;
}

/**
 * HTML5 Canvas 9x10 Jieqi/Xiangqi renderer backed by preloaded static PNG skin
 * assets with smooth selection lift, arc flight, and 3D horizontal reveal flip
 * animations. The requestAnimationFrame loop automatically stops at rest.
 */
export class BoardRenderer {
  private readonly ctx: CanvasRenderingContext2D;
  private readonly logicalWidth: number;
  private readonly logicalHeight: number;
  private readonly padX: number;
  private readonly padY: number;
  private readonly imageCache = new Map<string, CachedImage>();
  private readonly preloadedBoardSkins = new Set<number>();
  private readonly preloadedPieceSkins = new Set<number>();

  private lastRenderOpts: RenderOptions | null = null;
  private redrawScheduled = false;
  private animRafId: number | null = null;
  private destroyed = false;

  private lastSelectedKey: string | null = null;
  private selectedLift: LiftAnim | null = null;
  private readonly fallingLifts = new Map<string, LiftAnim>();
  private activeMoveAnim: ActiveMoveAnim | null = null;
  private activeUndoAnim: ActiveUndoAnim | null = null;
  private activeInvalidShake: ActiveInvalidShakeAnim | null = null;

  constructor(
    private readonly canvas: HTMLCanvasElement,
    private readonly onAssetLoad?: () => void,
  ) {
    const context = canvas.getContext('2d');
    if (!context) {
      throw new Error('Failed to acquire 2D canvas context');
    }
    this.ctx = context;
    this.logicalWidth = canvas.width;
    this.logicalHeight = canvas.height;
    this.padX = Math.round(this.logicalWidth * BASE_PAD_RATIO_X);
    this.padY = Math.round(this.logicalHeight * BASE_PAD_RATIO_Y);
    this.setupHiDPI();
    this.preloadSkin(DEFAULT_BOARD_SKIN_ID, DEFAULT_PIECE_SKIN_ID);
  }

  /**
   * Eagerly preloads the board PNG and all 16 piece PNGs (7 face-up + 1 hidden
   * back per side) for the specified skin IDs so first-time piece flips never
   * flash an unloaded placeholder.
   */
  preloadSkin(
    boardSkinId?: number,
    pieceSkinId?: number,
    secondaryPieceSkinId?: number,
  ): void {
    const boardMeta = resolveBoardSkin(boardSkinId);
    if (!this.preloadedBoardSkins.has(boardMeta.id)) {
      this.preloadedBoardSkins.add(boardMeta.id);
      this.requestImage(getBoardAssetUrl(boardMeta.id));
    }

    const pieceIds = [
      resolvePieceSkin(pieceSkinId).id,
      resolvePieceSkin(secondaryPieceSkinId ?? pieceSkinId).id,
    ];
    for (const pid of pieceIds) {
      if (this.preloadedPieceSkins.has(pid)) {
        continue;
      }
      this.preloadedPieceSkins.add(pid);
      for (const side of ALL_PRELOAD_SIDES) {
        for (const pieceType of ALL_PRELOAD_PIECE_TYPES) {
          this.requestImage(
            getPieceAssetUrl(
              pid,
              side,
              pieceType,
              pieceType === PieceType.HIDDEN,
            ),
          );
        }
      }
    }
  }

  /** Starts a smooth flight (and optional 3D vertical flip) animation for a move. */
  animateMove(params: MoveAnimationParams): void {
    this.activeInvalidShake = null;
    const now = performance.now();
    const { liftPx, tiltRad } = this.consumeLiftState(params.from, now);
    const isCapture = Boolean(params.captured);

    this.activeMoveAnim = {
      from: { ...params.from },
      to: { ...params.to },
      side: params.side,
      finalType: params.finalType,
      revealed: params.revealed,
      finalIsHidden: params.finalIsHidden,
      captured: isCapture,
      capturedPiece: params.capturedPiece ? { ...params.capturedPiece } : null,
      startTime: now,
      flightDurationMs: isCapture
        ? CAPTURE_FLIGHT_DURATION_MS
        : MOVE_FLIGHT_DURATION_MS,
      startLiftPx: liftPx,
      startTiltRad: tiltRad,
    };
    this.ensureAnimLoop();
  }

  /**
   * Immediately launches a snappy local optimistic flight from the currently
   * lifted piece to the clicked destination with zero network RTT wait.
   */
  startOptimisticMove(params: OptimisticMoveParams): void {
    this.activeInvalidShake = null;
    const now = performance.now();
    const { liftPx, tiltRad } = this.consumeLiftState(params.from, now);
    const isCapture = Boolean(params.captured);

    this.activeMoveAnim = {
      from: { ...params.from },
      to: { ...params.to },
      side: params.side,
      finalType: params.type,
      revealed: false,
      finalIsHidden: params.isHidden,
      captured: isCapture,
      capturedPiece: params.capturedPiece ? { ...params.capturedPiece } : null,
      startTime: now,
      flightDurationMs: isCapture
        ? CAPTURE_FLIGHT_DURATION_MS
        : MOVE_FLIGHT_DURATION_MS,
      startLiftPx: liftPx,
      startTiltRad: tiltRad,
    };
    this.ensureAnimLoop();
  }

  /**
   * Reconciles a server-confirmed MoveBroadcast with an in-flight or already
   * landed local optimistic animation without ever replaying the flight from
   * the origin square.
   */
  confirmOptimisticMove(params: MoveAnimationParams): void {
    const now = performance.now();
    const anim = this.activeMoveAnim;
    if (anim && samePos(anim.from, params.from) && samePos(anim.to, params.to)) {
      const elapsed = now - anim.startTime;
      if (elapsed < anim.flightDurationMs) {
        // Still flying: seamlessly upgrade in place without resetting startTime.
        anim.finalType = params.finalType;
        anim.revealed = params.revealed;
        anim.finalIsHidden = params.finalIsHidden;
        if (params.captured) {
          anim.captured = true;
          if (!anim.capturedPiece && params.capturedPiece) {
            anim.capturedPiece = { ...params.capturedPiece };
          }
        }
        this.ensureAnimLoop();
        return;
      }
    }

    // Optimistic flight already completed (piece sits cleanly at `to`).
    if (params.revealed) {
      this.activeMoveAnim = {
        from: { ...params.to },
        to: { ...params.to },
        side: params.side,
        finalType: params.finalType,
        revealed: true,
        finalIsHidden: params.finalIsHidden,
        captured: false,
        capturedPiece: null,
        startTime: now,
        flightDurationMs: 0,
        startLiftPx: 0,
        startTiltRad: 0,
      };
      this.ensureAnimLoop();
    } else {
      this.activeMoveAnim = null;
    }
  }

  /**
   * Smoothly returns a rejected optimistic piece back to its authoritative
   * origin square without teleporting.
   */
  rollbackOptimisticMove(params: OptimisticMoveParams): void {
    const now = performance.now();
    let startOverrideFrac = 1;
    let startLiftPx = 0;

    const anim = this.activeMoveAnim;
    if (
      anim &&
      anim.flightDurationMs > 0 &&
      samePos(anim.from, params.from) &&
      samePos(anim.to, params.to)
    ) {
      const elapsed = Math.max(0, now - anim.startTime);
      const p = easeOutCubic(clamp01(elapsed / (anim.flightDurationMs * 0.86)));
      const arcMax = anim.captured ? CAPTURE_FLIGHT_ARC_PX : MOVE_FLIGHT_ARC_PX;
      startOverrideFrac = clamp01(p);
      startLiftPx =
        anim.startLiftPx * (1 - p) + Math.sin(p * Math.PI) * arcMax;
    }

    this.activeMoveAnim = {
      from: { ...params.to },
      to: { ...params.from },
      side: params.side,
      finalType: params.type,
      revealed: false,
      finalIsHidden: params.isHidden,
      captured: false,
      capturedPiece: null,
      startTime: now,
      flightDurationMs: ROLLBACK_FLIGHT_DURATION_MS,
      startLiftPx,
      startTiltRad: 0,
      startOverrideFrac,
      originToPos: { ...params.to },
    };
    this.ensureAnimLoop();
  }

  private consumeLiftState(
    from: Position,
    now: number,
  ): { liftPx: number; tiltRad: number } {
    const fromKey = posKey(from);
    if (this.selectedLift && this.selectedLift.key === fromKey) {
      const prog = evalLiftProgress(this.selectedLift, now);
      this.selectedLift = null;
      this.lastSelectedKey = null;
      return {
        liftPx: prog * SELECT_LIFT_MAX_PX,
        tiltRad: prog * SELECT_TILT_RAD,
      };
    }
    if (this.fallingLifts.has(fromKey)) {
      const falling = this.fallingLifts.get(fromKey);
      this.fallingLifts.delete(fromKey);
      if (falling) {
        const prog = evalLiftProgress(falling, now);
        return {
          liftPx: prog * SELECT_LIFT_MAX_PX,
          tiltRad: prog * SELECT_TILT_RAD,
        };
      }
    }
    return { liftPx: 0, tiltRad: 0 };
  }

  /** Starts a smooth reverse-flight (and optional re-hide/revive) undo animation. */
  animateUndo(params: UndoAnimationParams): void {
    this.activeMoveAnim = null;
    this.activeInvalidShake = null;
    this.selectedLift = null;
    this.lastSelectedKey = null;
    this.fallingLifts.clear();

    if (params.moves.length === 0 && params.revived.length === 0) {
      this.activeUndoAnim = null;
      return;
    }

    const now = performance.now();
    let maxEndMs = 0;
    const moves = params.moves.map((m) => {
      const delay = m.delayMs ?? 0;
      maxEndMs = Math.max(maxEndMs, delay + UNDO_FLIGHT_DURATION_MS);
      return {
        ...m,
        from: { ...m.from },
        to: { ...m.to },
        delayMs: delay,
      };
    });
    const revived = params.revived.map((r) => {
      const delay = r.delayMs ?? 0;
      maxEndMs = Math.max(maxEndMs, delay + UNDO_REVIVE_DURATION_MS);
      return {
        piece: { ...r.piece },
        delayMs: delay,
      };
    });

    this.activeUndoAnim = {
      startTime: now,
      totalDurationMs: Math.max(UNDO_FLIGHT_DURATION_MS, maxEndMs),
      moves,
      revived,
    };
    this.ensureAnimLoop();
  }

  /** Retriggers the lift + tilt selection animation on an already-selected piece. */
  retriggerSelectAnimation(pos: Position): void {
    const now = performance.now();
    const key = posKey(pos);
    this.fallingLifts.delete(key);
    this.lastSelectedKey = key;
    this.selectedLift = {
      key,
      pos: { ...pos },
      startTime: now,
      fromProgress: 0,
      toProgress: 1,
    };
    this.ensureAnimLoop();
  }

  /** Plays a crisp damped horizontal micro-shake on a piece after an illegal move. */
  animateInvalidMove(pos: Position): void {
    this.activeInvalidShake = {
      key: posKey(pos),
      startTime: performance.now(),
    };
    this.ensureAnimLoop();
  }

  /** Cancels any in-flight move, undo, or lift animations (e.g., on new room). */
  cancelAnimations(): void {
    this.activeMoveAnim = null;
    this.activeUndoAnim = null;
    this.activeInvalidShake = null;
    this.selectedLift = null;
    this.lastSelectedKey = null;
    this.fallingLifts.clear();
    this.stopAnimLoop();
  }

  /** Stops all animation frames when the host component unmounts. */
  destroy(): void {
    this.destroyed = true;
    this.cancelAnimations();
  }

  private setupHiDPI(): void {
    const dpr = Math.max(1, Math.min(MAX_DPR, window.devicePixelRatio || 1));
    this.canvas.width = Math.round(this.logicalWidth * dpr);
    this.canvas.height = Math.round(this.logicalHeight * dpr);
    this.canvas.style.width = `${this.logicalWidth}px`;
    this.canvas.style.height = `${this.logicalHeight}px`;
    this.ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  }

  private get stepX(): number {
    return (this.logicalWidth - this.padX * 2) / MAX_COL_INDEX;
  }

  private get stepY(): number {
    return (this.logicalHeight - this.padY * 2) / MAX_ROW_INDEX;
  }

  private toDisplayCoords(
    pos: Position,
    perspective: SideValue,
  ): { x: number; y: number } {
    const dispRow =
      perspective === Side.BLACK ? MAX_ROW_INDEX - pos.row : pos.row;
    const dispCol =
      perspective === Side.BLACK ? MAX_COL_INDEX - pos.col : pos.col;
    return {
      x: this.padX + dispCol * this.stepX,
      y: this.padY + dispRow * this.stepY,
    };
  }

  private requestImage(url: string): HTMLImageElement | null {
    const existing = this.imageCache.get(url);
    if (existing) {
      if (
        existing.loaded &&
        existing.img.complete &&
        existing.img.naturalWidth > 0 &&
        existing.img.naturalHeight > 0
      ) {
        return existing.img;
      }
      if (existing.retryAfterMs > 0 && performance.now() >= existing.retryAfterMs) {
        this.imageCache.delete(url);
      } else {
        return null;
      }
    }

    const img = new Image();
    img.decoding = 'sync';
    const entry: CachedImage = {
      img,
      loaded: false,
      retried: false,
      retryAfterMs: 0,
    };
    this.imageCache.set(url, entry);

    const handleFailure = (): void => {
      if (this.destroyed || this.imageCache.get(url) !== entry) {
        return;
      }
      if (!entry.retried) {
        entry.retried = true;
        const sep = url.includes('?') ? '&' : '?';
        img.src = `${url}${sep}retry=${Date.now()}`;
        return;
      }
      entry.retryAfterMs = performance.now() + IMAGE_RETRY_COOLDOWN_MS;
    };

    const markReady = (): void => {
      if (this.destroyed || this.imageCache.get(url) !== entry) {
        return;
      }
      if (!img.complete || img.naturalWidth <= 0 || img.naturalHeight <= 0) {
        handleFailure();
        return;
      }
      entry.loaded = true;
      entry.retryAfterMs = 0;
      this.scheduleRedraw();
    };

    img.onload = () => {
      if (!img.complete || img.naturalWidth <= 0 || img.naturalHeight <= 0) {
        handleFailure();
        return;
      }
      if (typeof img.decode === 'function') {
        img.decode().then(markReady, markReady);
      } else {
        markReady();
      }
    };
    img.onerror = handleFailure;
    img.src = url;
    return null;
  }

  private scheduleRedraw(): void {
    if (this.destroyed || this.redrawScheduled) {
      return;
    }
    this.redrawScheduled = true;
    window.requestAnimationFrame(() => {
      this.redrawScheduled = false;
      if (this.destroyed) {
        return;
      }
      if (this.onAssetLoad) {
        this.onAssetLoad();
      } else if (this.lastRenderOpts) {
        this.renderFrame(this.lastRenderOpts, performance.now());
      }
    });
  }

  private ensureAnimLoop(): void {
    if (this.destroyed || this.animRafId !== null) {
      return;
    }
    const tick = (now: number): void => {
      this.animRafId = null;
      if (this.destroyed || !this.lastRenderOpts) {
        return;
      }
      this.renderFrame(this.lastRenderOpts, now);
      if (this.hasActiveAnimations(now)) {
        this.animRafId = window.requestAnimationFrame(tick);
      }
    };
    this.animRafId = window.requestAnimationFrame(tick);
  }

  private stopAnimLoop(): void {
    if (this.animRafId !== null) {
      window.cancelAnimationFrame(this.animRafId);
      this.animRafId = null;
    }
  }

  private hasActiveAnimations(now: number): boolean {
    if (this.activeUndoAnim !== null) {
      if (now - this.activeUndoAnim.startTime < this.activeUndoAnim.totalDurationMs) {
        return true;
      }
      this.activeUndoAnim = null;
    }
    if (this.activeMoveAnim !== null) {
      const totalMs =
        this.activeMoveAnim.flightDurationMs +
        (this.activeMoveAnim.revealed ? REVEAL_FLIP_DURATION_MS : 0);
      if (now - this.activeMoveAnim.startTime < totalMs) {
        return true;
      }
      this.activeMoveAnim = null;
    }
    if (this.activeInvalidShake !== null) {
      if (now - this.activeInvalidShake.startTime < INVALID_SHAKE_DURATION_MS) {
        return true;
      }
      this.activeInvalidShake = null;
    }
    if (
      this.selectedLift !== null &&
      now - this.selectedLift.startTime < SELECT_LIFT_DURATION_MS
    ) {
      return true;
    }
    for (const [key, anim] of this.fallingLifts) {
      if (now - anim.startTime >= SELECT_LIFT_DURATION_MS) {
        this.fallingLifts.delete(key);
      }
    }
    return this.fallingLifts.size > 0;
  }

  /** Converts canvas client coordinates into standard board coords (0..9, 0..8). */
  hitTest(
    clientX: number,
    clientY: number,
    perspective: SideValue = Side.RED,
  ): Position | null {
    const rect = this.canvas.getBoundingClientRect();
    if (rect.width <= 0 || rect.height <= 0) {
      return null;
    }
    const scaleX = this.logicalWidth / rect.width;
    const scaleY = this.logicalHeight / rect.height;
    const x = (clientX - rect.left) * scaleX;
    const y = (clientY - rect.top) * scaleY;

    const dispCol = Math.round((x - this.padX) / this.stepX);
    const dispRow = Math.round((y - this.padY) / this.stepY);
    if (
      dispRow < 0 ||
      dispRow > MAX_ROW_INDEX ||
      dispCol < 0 ||
      dispCol > MAX_COL_INDEX
    ) {
      return null;
    }

    const cx = this.padX + dispCol * this.stepX;
    const cy = this.padY + dispRow * this.stepY;
    const dist = Math.hypot(x - cx, y - cy);
    if (dist > Math.min(this.stepX, this.stepY) * HIT_RADIUS_RATIO) {
      return null;
    }

    return {
      row: perspective === Side.BLACK ? MAX_ROW_INDEX - dispRow : dispRow,
      col: perspective === Side.BLACK ? MAX_COL_INDEX - dispCol : dispCol,
    };
  }

  /** Renders an empty themed board with no pieces. */
  drawEmptyBoard(
    perspective: SideValue = Side.RED,
    boardSkinId: number = DEFAULT_BOARD_SKIN_ID,
  ): void {
    this.cancelAnimations();
    this.render({ pieces: [], perspective, boardSkinId });
  }

  /** Draws the complete static-asset board, subtle markers, and animated pieces. */
  render(opts: RenderOptions): void {
    this.lastRenderOpts = opts;
    this.preloadSkin(
      opts.boardSkinId,
      opts.redPieceSkinId ?? opts.pieceSkinId,
      opts.blackPieceSkinId ?? opts.pieceSkinId,
    );

    const now = performance.now();
    this.syncSelectionAnimation(opts.selected ?? null, now);
    this.renderFrame(opts, now);

    if (this.hasActiveAnimations(now)) {
      this.ensureAnimLoop();
    } else {
      this.stopAnimLoop();
    }
  }

  private resolveSidePieceSkinId(
    side: SideValue,
    opts: RenderOptions,
  ): number | undefined {
    return side === Side.RED
      ? (opts.redPieceSkinId ?? opts.pieceSkinId)
      : (opts.blackPieceSkinId ?? opts.pieceSkinId);
  }

  private syncSelectionAnimation(selected: Position | null, now: number): void {
    const nextKey = selected ? posKey(selected) : null;
    if (nextKey === this.lastSelectedKey) {
      return;
    }
    this.activeInvalidShake = null;

    if (this.lastSelectedKey && this.selectedLift) {
      const curProg = evalLiftProgress(this.selectedLift, now);
      const skipDrop =
        this.activeMoveAnim !== null &&
        posKey(this.activeMoveAnim.from) === this.lastSelectedKey;
      if (!skipDrop && curProg > 0.02) {
        this.fallingLifts.set(this.lastSelectedKey, {
          key: this.lastSelectedKey,
          pos: { ...this.selectedLift.pos },
          startTime: now,
          fromProgress: curProg,
          toProgress: 0,
        });
      }
    }

    if (selected && nextKey) {
      let startProg = 0;
      const existingFall = this.fallingLifts.get(nextKey);
      if (existingFall) {
        startProg = evalLiftProgress(existingFall, now);
        this.fallingLifts.delete(nextKey);
      }
      this.selectedLift = {
        key: nextKey,
        pos: { ...selected },
        startTime: now,
        fromProgress: startProg,
        toProgress: 1,
      };
    } else {
      this.selectedLift = null;
    }

    this.lastSelectedKey = nextKey;
  }

  private renderFrame(opts: RenderOptions, now: number): void {
    const perspective = opts.perspective ?? Side.RED;
    const boardSkin = resolveBoardSkin(opts.boardSkinId);
    const ctx = this.ctx;
    const w = this.logicalWidth;
    const h = this.logicalHeight;

    // 1. Static board image (skip drawing until PNG loads and triggers redraw)
    ctx.clearRect(0, 0, w, h);
    const boardImg = this.requestImage(getBoardAssetUrl(boardSkin.id));
    if (boardImg) {
      ctx.drawImage(boardImg, 0, 0, w, h);
    }

    // 2. Subtle last-move origin dot & destination halo
    if (opts.lastMove) {
      this.drawLastMoveMarker(opts.lastMove, perspective);
    }

    // Check if an active undo animation is still running.
    let undoAnim = this.activeUndoAnim;
    if (undoAnim && now - undoAnim.startTime >= undoAnim.totalDurationMs) {
      this.activeUndoAnim = null;
      undoAnim = null;
    }

    // Check if an active move animation is still running.
    let anim = this.activeMoveAnim;
    if (anim) {
      const totalMs =
        anim.flightDurationMs + (anim.revealed ? REVEAL_FLIP_DURATION_MS : 0);
      if (now - anim.startTime >= totalMs) {
        this.activeMoveAnim = null;
        anim = null;
      }
    }
    const animatedDestKey = anim ? posKey(anim.to) : null;
    const undoHiddenKeys = new Set<string>();
    if (undoAnim) {
      for (const m of undoAnim.moves) {
        undoHiddenKeys.add(posKey(m.to));
      }
      for (const r of undoAnim.revived) {
        undoHiddenKeys.add(posKey(r.piece));
      }
    }

    // 3. Static PNG pieces (deferring the currently selected or flying piece to draw on top)
    const cellSize = Math.min(this.stepX, this.stepY);
    const drawSize = cellSize * PIECE_DRAW_RATIO;

    const evalShakeOffsetX = (key: string): number => {
      if (!this.activeInvalidShake || this.activeInvalidShake.key !== key) {
        return 0;
      }
      const elapsed = Math.max(0, now - this.activeInvalidShake.startTime);
      if (elapsed >= INVALID_SHAKE_DURATION_MS) {
        this.activeInvalidShake = null;
        return 0;
      }
      const t = elapsed / INVALID_SHAKE_DURATION_MS;
      return (
        Math.sin(t * Math.PI * INVALID_SHAKE_CYCLES) *
        (1 - t) *
        (cellSize * INVALID_SHAKE_AMPLITUDE_RATIO)
      );
    };

    let liftedSelectedPiece: {
      piece: VisiblePiece;
      x: number;
      y: number;
      liftProgress: number;
      skinId: number | undefined;
    } | null = null;

    for (const piece of opts.pieces) {
      const key = posKey(piece);
      if (animatedDestKey && key === animatedDestKey) {
        continue;
      }
      if (undoHiddenKeys.has(key)) {
        continue;
      }

      const pieceSkinId = this.resolveSidePieceSkinId(piece.side, opts);
      const { x, y } = this.toDisplayCoords(
        { row: piece.row, col: piece.col },
        perspective,
      );
      const drawX = x + evalShakeOffsetX(key);

      if (this.selectedLift && this.selectedLift.key === key) {
        liftedSelectedPiece = {
          piece,
          x: drawX,
          y,
          liftProgress: evalLiftProgress(this.selectedLift, now),
          skinId: pieceSkinId,
        };
        continue;
      }

      const falling = this.fallingLifts.get(key);
      const liftProg = falling ? evalLiftProgress(falling, now) : 0;
      const liftPx = liftProg * SELECT_LIFT_MAX_PX;
      const scale = 1 + liftProg * SELECT_SCALE_BOOST;
      const rotationRad = liftProg * SELECT_TILT_RAD;

      this.drawPieceSprite({
        x: drawX,
        y,
        drawSize,
        side: piece.side,
        type: piece.type,
        isHidden: piece.is_hidden,
        skinId: pieceSkinId,
        liftPx,
        scale,
        scaleX: 1,
        scaleY: 1,
        rotationRad,
        shadowStrength: liftProg,
      });
    }

    // 4. Draw lifted selected piece on top with clean lift, subtle tilt, scale, and soft shadow
    if (liftedSelectedPiece) {
      const { piece, x, y, liftProgress, skinId } = liftedSelectedPiece;
      const liftPx = liftProgress * SELECT_LIFT_MAX_PX;
      const scale = 1 + liftProgress * SELECT_SCALE_BOOST;
      const rotationRad = liftProgress * SELECT_TILT_RAD;

      this.drawPieceSprite({
        x,
        y,
        drawSize,
        side: piece.side,
        type: piece.type,
        isHidden: piece.is_hidden,
        skinId,
        liftPx,
        scale,
        scaleX: 1,
        scaleY: 1,
        rotationRad,
        shadowStrength: liftProgress,
      });
    }

    // 4.5. Draw crisp white legal-move dots & capture rings when a piece is selected
    if (
      opts.selected &&
      opts.legalTargets &&
      opts.legalTargets.length > 0 &&
      !anim &&
      !undoAnim
    ) {
      this.drawLegalTargets(opts.legalTargets, opts.pieces, perspective, cellSize);
    }

    // 5. Draw active undo reverse-flight & revive animations
    if (undoAnim) {
      this.drawActiveUndoAnim(undoAnim, opts, perspective, drawSize, now);
    }

    // 6. Draw active flying / capturing / flipping piece above everything else
    if (anim) {
      this.drawActiveMoveAnim(anim, opts, perspective, drawSize, now);
    }

    // 7. Draw AI hint indicator above board & pieces
    if (opts.hintMove) {
      this.drawHintOverlay(opts.hintMove, perspective, cellSize);
    }
  }

  private drawActiveUndoAnim(
    undo: ActiveUndoAnim,
    opts: RenderOptions,
    perspective: SideValue,
    drawSize: number,
    now: number,
  ): void {
    const elapsed = Math.max(0, now - undo.startTime);

    // Draw revived captured pieces fading & scaling back onto the board first
    for (const item of undo.revived) {
      const delay = item.delayMs ?? 0;
      const localT = clamp01((elapsed - delay) / UNDO_REVIVE_DURATION_MS);
      const eased = easeOutCubic(localT);
      const pt = this.toDisplayCoords(
        { row: item.piece.row, col: item.piece.col },
        perspective,
      );
      this.drawPieceSprite({
        x: pt.x,
        y: pt.y,
        drawSize,
        side: item.piece.side,
        type: item.piece.type,
        isHidden: item.piece.is_hidden,
        skinId: this.resolveSidePieceSkinId(item.piece.side, opts),
        liftPx: (1 - eased) * 4,
        scale: 0.78 + 0.22 * eased,
        scaleX: 1,
        scaleY: 1,
        rotationRad: 0,
        shadowStrength: (1 - eased) * 0.2,
        alpha: eased,
      });
    }

    // Draw returning pieces flying backwards along a smooth arc
    for (const mv of undo.moves) {
      const delay = mv.delayMs ?? 0;
      const rawT = clamp01((elapsed - delay) / UNDO_FLIGHT_DURATION_MS);
      const fromPt = this.toDisplayCoords(mv.from, perspective);
      const toPt = this.toDisplayCoords(mv.to, perspective);
      const p = easeOutCubic(rawT);
      const x = fromPt.x + (toPt.x - fromPt.x) * p;
      const y = fromPt.y + (toPt.y - fromPt.y) * p;
      const arcLift = Math.sin(rawT * Math.PI) * UNDO_FLIGHT_ARC_PX;
      const normLift = clamp01(arcLift / UNDO_FLIGHT_ARC_PX);

      let drawType = mv.afterType;
      let drawHidden = mv.afterIsHidden;
      let scaleY = 1;
      if (mv.rehide) {
        const flipT = clamp01((rawT - 0.18) / 0.64);
        scaleY = Math.max(MIN_FLIP_SCALE_Y, Math.abs(Math.cos(flipT * Math.PI)));
        if (flipT < 0.5) {
          drawType = mv.beforeType;
          drawHidden = mv.beforeIsHidden;
        } else {
          drawType = PieceType.HIDDEN;
          drawHidden = true;
        }
      }

      this.drawPieceSprite({
        x,
        y,
        drawSize,
        side: mv.side,
        type: drawType,
        isHidden: drawHidden,
        skinId: this.resolveSidePieceSkinId(mv.side, opts),
        liftPx: arcLift,
        scale: 1 + normLift * 0.06,
        scaleX: 1,
        scaleY,
        rotationRad: 0,
        shadowStrength: normLift * 0.8,
      });
    }
  }

  private drawHintOverlay(
    move: Move,
    perspective: SideValue,
    cellSize: number,
  ): void {
    const ctx = this.ctx;
    const fromPt = this.toDisplayCoords(move.from, perspective);
    const toPt = this.toDisplayCoords(move.to, perspective);

    ctx.save();

    // Subtle soft translucent target halo at destination
    const haloRadius = cellSize * HINT_TARGET_HALO_RATIO;
    const haloGrad = ctx.createRadialGradient(
      toPt.x,
      toPt.y,
      haloRadius * 0.25,
      toPt.x,
      toPt.y,
      haloRadius,
    );
    haloGrad.addColorStop(0, 'rgba(56, 189, 248, 0.04)');
    haloGrad.addColorStop(0.75, 'rgba(56, 189, 248, 0.14)');
    haloGrad.addColorStop(1, 'rgba(56, 189, 248, 0)');
    ctx.fillStyle = haloGrad;
    ctx.beginPath();
    ctx.arc(toPt.x, toPt.y, haloRadius, 0, Math.PI * 2);
    ctx.fill();

    ctx.strokeStyle = 'rgba(56, 189, 248, 0.42)';
    ctx.lineWidth = 1.6;
    ctx.beginPath();
    ctx.arc(toPt.x, toPt.y, haloRadius * 0.94, 0, Math.PI * 2);
    ctx.stroke();

    // Subtle small translucent origin dot
    const originDotRadius = Math.max(
      HINT_ORIGIN_DOT_MIN_PX,
      cellSize * HINT_ORIGIN_DOT_RATIO,
    );
    ctx.fillStyle = 'rgba(125, 211, 252, 0.5)';
    ctx.beginPath();
    ctx.arc(fromPt.x, fromPt.y, originDotRadius, 0, Math.PI * 2);
    ctx.fill();

    // Sleek tapered translucent ice-cyan gradient arrow from origin to destination
    const dx = toPt.x - fromPt.x;
    const dy = toPt.y - fromPt.y;
    const dist = Math.hypot(dx, dy);
    if (dist > cellSize * 0.35) {
      const ux = dx / dist;
      const uy = dy / dist;
      const px = -uy;
      const py = ux;

      const startOffset = Math.min(cellSize * HINT_START_OFFSET_RATIO, dist * 0.2);
      const startX = fromPt.x + ux * startOffset;
      const startY = fromPt.y + uy * startOffset;

      const headLen = Math.min(
        Math.max(HINT_ARROW_HEAD_MIN_LEN_PX, cellSize * HINT_ARROW_HEAD_LEN_RATIO),
        dist * 0.48,
      );
      const neckX = toPt.x - ux * headLen;
      const neckY = toPt.y - uy * headLen;

      const startHalfW = cellSize * HINT_SHAFT_START_HALF_W_RATIO;
      const neckHalfW = cellSize * HINT_SHAFT_END_HALF_W_RATIO;
      const headHalfW = cellSize * HINT_ARROW_HEAD_HALF_W_RATIO;

      const arrowGrad = ctx.createLinearGradient(
        startX,
        startY,
        toPt.x,
        toPt.y,
      );
      arrowGrad.addColorStop(0, 'rgba(125, 211, 252, 0.35)');
      arrowGrad.addColorStop(0.65, 'rgba(56, 189, 248, 0.72)');
      arrowGrad.addColorStop(1, 'rgba(56, 189, 248, 0.85)');

      ctx.shadowColor = 'rgba(15, 23, 42, 0.28)';
      ctx.shadowBlur = 6;
      ctx.shadowOffsetX = 0;
      ctx.shadowOffsetY = 1.5;

      ctx.fillStyle = arrowGrad;
      ctx.beginPath();
      ctx.moveTo(startX + px * startHalfW, startY + py * startHalfW);
      ctx.lineTo(neckX + px * neckHalfW, neckY + py * neckHalfW);
      ctx.lineTo(neckX + px * headHalfW, neckY + py * headHalfW);
      ctx.lineTo(toPt.x, toPt.y);
      ctx.lineTo(neckX - px * headHalfW, neckY - py * headHalfW);
      ctx.lineTo(neckX - px * neckHalfW, neckY - py * neckHalfW);
      ctx.lineTo(startX - px * startHalfW, startY - py * startHalfW);
      ctx.closePath();
      ctx.fill();
    }

    ctx.restore();
  }

  private drawActiveMoveAnim(
    anim: ActiveMoveAnim,
    opts: RenderOptions,
    perspective: SideValue,
    drawSize: number,
    now: number,
  ): void {
    const elapsed = Math.max(0, now - anim.startTime);
    const toPt = this.toDisplayCoords(anim.to, perspective);
    let fromPt = this.toDisplayCoords(anim.from, perspective);
    if (anim.originToPos && anim.startOverrideFrac !== undefined) {
      const origDestPt = this.toDisplayCoords(anim.originToPos, perspective);
      const frac = anim.startOverrideFrac;
      fromPt = {
        x: toPt.x + (origDestPt.x - toPt.x) * frac,
        y: toPt.y + (origDestPt.y - toPt.y) * frac,
      };
    }
    const skinId = this.resolveSidePieceSkinId(anim.side, opts);

    if (anim.flightDurationMs > 0 && elapsed < anim.flightDurationMs) {
      const rawT = clamp01(elapsed / anim.flightDurationMs);

      // For capture moves, keep the captured piece visible at `to` until the
      // attacking piece slams down onto it (fade out cleanly during 0.72..0.84).
      if (anim.captured && anim.capturedPiece && rawT < 0.84) {
        const cap = anim.capturedPiece;
        const capSkinId = this.resolveSidePieceSkinId(cap.side, opts);
        const fadeT = rawT < 0.72 ? 0 : clamp01((rawT - 0.72) / 0.12);
        this.drawPieceSprite({
          x: toPt.x,
          y: toPt.y,
          drawSize,
          side: cap.side,
          type: cap.type,
          isHidden: cap.is_hidden,
          skinId: capSkinId,
          liftPx: 0,
          scale: 1 - fadeT * 0.12,
          scaleX: 1,
          scaleY: 1,
          rotationRad: 0,
          shadowStrength: 0,
          alpha: 1 - fadeT,
        });
      }

      if (anim.captured) {
        // Distinct capture slam: higher arc, slight forward tilt, forceful drop & impact settle
        const landPhase = 0.86;
        let x: number;
        let y: number;
        let arcLift: number;
        let scale: number;
        let rotationRad: number;
        let shadowStrength: number;

        if (rawT < landPhase) {
          const ft = rawT / landPhase;
          const horizT = easeInOutQuad(ft);
          x = fromPt.x + (toPt.x - fromPt.x) * horizT;
          y = fromPt.y + (toPt.y - fromPt.y) * horizT;

          // Asymmetric gravity arc: rises smoothly to apex around ft=0.45, then slams down
          const arcShape =
            ft < 0.45
              ? Math.sin((ft / 0.45) * (Math.PI / 2))
              : Math.cos(((ft - 0.45) / 0.55) * (Math.PI / 2));
          const weightedArc = Math.pow(Math.max(0, arcShape), 0.9);
          arcLift =
            anim.startLiftPx * (1 - ft) + weightedArc * CAPTURE_FLIGHT_ARC_PX;
          const normLift = clamp01(arcLift / CAPTURE_FLIGHT_ARC_PX);
          scale = 1 + normLift * CAPTURE_FLIGHT_SCALE_BOOST;

          const dx = toPt.x - fromPt.x;
          const tiltDir = Math.abs(dx) > 4 ? (dx > 0 ? 1 : -1) : -1;
          rotationRad =
            anim.startTiltRad * (1 - ft) +
            Math.sin(ft * Math.PI) * CAPTURE_TILT_RAD * tiltDir;
          shadowStrength = normLift;
        } else {
          // Firm landing press-down impact settle
          const st = (rawT - landPhase) / (1 - landPhase);
          x = toPt.x;
          y = toPt.y;
          arcLift = 0;
          scale = 1 - Math.sin(st * Math.PI) * 0.055;
          rotationRad = 0;
          shadowStrength = (1 - st) * 0.25;
        }

        this.drawPieceSprite({
          x,
          y,
          drawSize,
          side: anim.side,
          type: anim.revealed ? PieceType.HIDDEN : anim.finalType,
          isHidden: anim.revealed || anim.finalIsHidden,
          skinId,
          liftPx: arcLift,
          scale,
          scaleX: 1,
          scaleY: 1,
          rotationRad,
          shadowStrength,
        });
        return;
      }

      // Normal move flight: smooth glide + clear drop-down landing feel
      const landPhase = 0.86;
      let x: number;
      let y: number;
      let arcLift: number;
      let scale: number;
      let rotationRad: number;
      let shadowStrength: number;

      if (rawT < landPhase) {
        const ft = rawT / landPhase;
        const p = easeOutCubic(ft);
        x = fromPt.x + (toPt.x - fromPt.x) * p;
        y = fromPt.y + (toPt.y - fromPt.y) * p;

        // Peak slightly earlier (ft ~ 0.38) then accelerate downward for tactile landing
        const arcShape =
          ft < 0.38
            ? Math.sin((ft / 0.38) * (Math.PI / 2))
            : Math.cos(((ft - 0.38) / 0.62) * (Math.PI / 2));
        arcLift =
          anim.startLiftPx * (1 - ft) +
          Math.max(0, arcShape) * MOVE_FLIGHT_ARC_PX;
        const normalizedLift = clamp01(arcLift / MOVE_FLIGHT_ARC_PX);
        scale = 1 + normalizedLift * MOVE_FLIGHT_SCALE_BOOST;
        rotationRad = anim.startTiltRad * (1 - ft);
        shadowStrength = normalizedLift;
      } else {
        // Brief tactile press-down compression on touchdown
        const st = (rawT - landPhase) / (1 - landPhase);
        x = toPt.x;
        y = toPt.y;
        arcLift = 0;
        scale = 1 - Math.sin(st * Math.PI) * 0.03;
        rotationRad = 0;
        shadowStrength = (1 - st) * 0.16;
      }

      this.drawPieceSprite({
        x,
        y,
        drawSize,
        side: anim.side,
        type: anim.revealed ? PieceType.HIDDEN : anim.finalType,
        isHidden: anim.revealed || anim.finalIsHidden,
        skinId,
        liftPx: arcLift,
        scale,
        scaleX: 1,
        scaleY: 1,
        rotationRad,
        shadowStrength,
      });
      return;
    }

    // Phase 2: 3D vertical bottom-to-top reveal flip (scaleY: 1 -> 0 -> 1)
    const flipElapsed = Math.max(0, elapsed - anim.flightDurationMs);
    const fp = easeInOutQuad(clamp01(flipElapsed / REVEAL_FLIP_DURATION_MS));
    const scaleY = Math.max(MIN_FLIP_SCALE_Y, Math.abs(Math.cos(fp * Math.PI)));
    const showingFace = fp >= 0.5;
    const liftSine = Math.sin(fp * Math.PI);
    // Continuous upward pivot bias gives a smooth bottom-to-top flip feel without midpoint jump
    const bottomToTopBias = liftSine * (0.04 + 0.04 * (1 - fp)) * drawSize;
    const flipLift = liftSine * REVEAL_FLIP_LIFT_PX + bottomToTopBias;

    this.drawPieceSprite({
      x: toPt.x,
      y: toPt.y,
      drawSize,
      side: anim.side,
      type: showingFace ? anim.finalType : PieceType.HIDDEN,
      isHidden: !showingFace,
      skinId,
      liftPx: flipLift,
      scale: 1 + liftSine * 0.05,
      scaleX: 1,
      scaleY,
      rotationRad: 0,
      shadowStrength: liftSine * 0.65,
    });
  }

  private drawPieceSprite(params: {
    x: number;
    y: number;
    drawSize: number;
    side: SideValue;
    type: PieceTypeValue;
    isHidden: boolean;
    skinId: number | undefined;
    liftPx: number;
    scale: number;
    scaleX: number;
    scaleY: number;
    rotationRad: number;
    shadowStrength: number;
    alpha?: number;
  }): void {
    const ctx = this.ctx;
    const {
      x,
      y,
      drawSize,
      side,
      type,
      isHidden,
      skinId,
      liftPx,
      scale,
      scaleX,
      scaleY,
      rotationRad,
      shadowStrength,
      alpha = 1,
    } = params;

    if (alpha <= 0.005) {
      return;
    }

    const pieceUrl = getPieceAssetUrl(skinId, side, type, isHidden);
    const pieceImg = this.requestImage(pieceUrl);
    if (!pieceImg) {
      return;
    }

    if (shadowStrength > 0.01) {
      ctx.save();
      const shadowRadius = drawSize * 0.43 * (1 - shadowStrength * 0.05);
      const tiltOffsetX = -rotationRad * 14;
      ctx.fillStyle = `rgba(0, 0, 0, ${(0.3 * shadowStrength * alpha).toFixed(3)})`;
      ctx.beginPath();
      ctx.ellipse(
        x + shadowStrength * 2.2 + tiltOffsetX,
        y + 3.5 + liftPx * 0.42,
        shadowRadius * Math.max(0.35, scaleX),
        shadowRadius * 0.82 * Math.max(0.35, scaleY),
        rotationRad * 0.35,
        0,
        Math.PI * 2,
      );
      ctx.fill();
      ctx.restore();
    }

    ctx.save();
    if (alpha < 0.995) {
      ctx.globalAlpha = alpha;
    }
    ctx.translate(x, y - liftPx);
    if (Math.abs(rotationRad) > 0.0005) {
      ctx.rotate(rotationRad);
    }
    ctx.scale(scale * scaleX, scale * scaleY);
    const halfDraw = drawSize * 0.5;
    ctx.drawImage(pieceImg, -halfDraw, -halfDraw, drawSize, drawSize);
    ctx.restore();
  }

  private drawLegalTargets(
    targets: readonly Position[],
    pieces: readonly VisiblePiece[],
    perspective: SideValue,
    cellSize: number,
  ): void {
    const occupiedKeys = new Set<string>();
    for (const p of pieces) {
      occupiedKeys.add(posKey(p));
    }

    const ctx = this.ctx;
    const dotRadius = Math.max(
      LEGAL_DOT_MIN_RADIUS_PX,
      cellSize * LEGAL_DOT_RADIUS_RATIO,
    );
    const captureRingRadius = cellSize * LEGAL_CAPTURE_RING_RATIO;

    ctx.save();
    for (const target of targets) {
      const pt = this.toDisplayCoords(target, perspective);
      if (occupiedKeys.has(posKey(target))) {
        // Capturable enemy piece: refined soft translucent white target ring
        ctx.shadowColor = 'rgba(0, 0, 0, 0.24)';
        ctx.shadowBlur = 3;
        ctx.strokeStyle = 'rgba(255, 255, 255, 0.72)';
        ctx.lineWidth = 2.0;
        ctx.beginPath();
        ctx.arc(pt.x, pt.y, captureRingRadius, 0, Math.PI * 2);
        ctx.stroke();
        ctx.shadowBlur = 0;
      } else {
        // Empty legal intersection: smaller translucent white radial-gradient glow
        const grad = ctx.createRadialGradient(
          pt.x,
          pt.y,
          0,
          pt.x,
          pt.y,
          dotRadius,
        );
        grad.addColorStop(0, 'rgba(255, 255, 255, 0.85)');
        grad.addColorStop(0.55, 'rgba(255, 255, 255, 0.35)');
        grad.addColorStop(1, 'rgba(255, 255, 255, 0)');
        ctx.fillStyle = grad;
        ctx.beginPath();
        ctx.arc(pt.x, pt.y, dotRadius, 0, Math.PI * 2);
        ctx.fill();
      }
    }
    ctx.restore();
  }

  private drawLastMoveMarker(move: Move, perspective: SideValue): void {
    const ctx = this.ctx;
    const fromPt = this.toDisplayCoords(move.from, perspective);
    const toPt = this.toDisplayCoords(move.to, perspective);
    const cellSize = Math.min(this.stepX, this.stepY);

    ctx.save();
    // Soft origin circle + enlarged crisp center dot
    ctx.fillStyle = 'rgba(255, 255, 255, 0.24)';
    ctx.beginPath();
    ctx.arc(
      fromPt.x,
      fromPt.y,
      cellSize * LAST_MOVE_ORIGIN_RATIO,
      0,
      Math.PI * 2,
    );
    ctx.fill();

    ctx.fillStyle = 'rgba(255, 255, 255, 0.92)';
    ctx.beginPath();
    ctx.arc(
      fromPt.x,
      fromPt.y,
      Math.max(4.6, cellSize * LAST_MOVE_ORIGIN_DOT_RATIO),
      0,
      Math.PI * 2,
    );
    ctx.fill();

    // Tight white halo hugging the destination piece rim
    ctx.strokeStyle = 'rgba(255, 255, 255, 0.88)';
    ctx.lineWidth = 1.6;
    ctx.shadowColor = 'rgba(255, 255, 255, 0.42)';
    ctx.shadowBlur = 2.5;
    ctx.beginPath();
    ctx.arc(toPt.x, toPt.y, cellSize * LAST_MOVE_DEST_RATIO, 0, Math.PI * 2);
    ctx.stroke();
    ctx.restore();
  }
}
