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
const LAST_MOVE_ORIGIN_RATIO = 0.24;
const LAST_MOVE_DEST_RATIO = 0.46;
const CHECK_RING_RATIO = 0.48;
const MAX_DPR = 2.5;
const SKINS_BASE_PATH = '/assets/skins';

const SELECT_LIFT_DURATION_MS = 110;
const SELECT_LIFT_MAX_PX = 6;
const SELECT_SCALE_BOOST = 0.07;

const MOVE_FLIGHT_DURATION_MS = 110;
const ROLLBACK_FLIGHT_DURATION_MS = 95;
const MOVE_FLIGHT_ARC_PX = 12;
const MOVE_FLIGHT_SCALE_BOOST = 0.07;
const REVEAL_FLIP_DURATION_MS = 150;
const REVEAL_FLIP_LIFT_PX = 4;
const MIN_FLIP_SCALE_X = 0.04;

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

/** Metadata & fallback colors for a static board skin pack. */
export interface BoardSkinMeta {
  id: number;
  name: string;
  assetKey: string;
  fallbackBg: string;
  fallbackLine: string;
}

/** Metadata & fallback colors for a static piece skin pack. */
export interface PieceSkinMeta {
  id: number;
  name: string;
  assetKey: string;
  fallbackFace: string;
  fallbackRed: string;
  fallbackBlack: string;
}

/** Built-in static board skin packs aligned with `deploy/sql/001_init.sql`. */
export const BOARD_SKINS: Readonly<Record<number, BoardSkinMeta>> = {
  1: {
    id: 1,
    name: '经典红木棋盘',
    assetKey: 'board_classic_wood',
    fallbackBg: '#d6b586',
    fallbackLine: '#705032',
  },
  2: {
    id: 2,
    name: '青花瓷韵棋盘',
    assetKey: 'board_blue_porcelain',
    fallbackBg: '#e3ecf5',
    fallbackLine: '#2a4e86',
  },
  3: {
    id: 3,
    name: '墨玉鎏金棋盘',
    assetKey: 'board_jade_gold',
    fallbackBg: '#1a2322',
    fallbackLine: '#b09458',
  },
  4: {
    id: 4,
    name: '游园惊梦棋盘',
    assetKey: 'board_peony_garden',
    fallbackBg: '#d5d6d3',
    fallbackLine: '#7c8185',
  },
  5: {
    id: 5,
    name: '鎏金岁月棋盘',
    assetKey: 'board_gilded_years',
    fallbackBg: '#27241e',
    fallbackLine: '#b89c56',
  },
  6: {
    id: 6,
    name: '龙腾天坛棋盘',
    assetKey: 'board_dragon_tiantan',
    fallbackBg: '#e0d3b8',
    fallbackLine: '#8a6430',
  },
  7: {
    id: 7,
    name: '皮影戏棋盘',
    assetKey: 'board_shadow_puppet',
    fallbackBg: '#e4b976',
    fallbackLine: '#5c3016',
  },
  8: {
    id: 8,
    name: '朱漆雕龙棋盘',
    assetKey: 'board_cinnabar_dragon',
    fallbackBg: '#924230',
    fallbackLine: '#d4a46c',
  },
  9: {
    id: 9,
    name: '问道武当棋盘',
    assetKey: 'board_wudang_ink',
    fallbackBg: '#e7e6e0',
    fallbackLine: '#4a4f4d',
  },
  10: {
    id: 10,
    name: '盘古开天棋盘',
    assetKey: 'board_pangu_stone',
    fallbackBg: '#828683',
    fallbackLine: '#303533',
  },
};

/** Built-in static piece skin packs aligned with `deploy/sql/001_init.sql`. */
export const PIECE_SKINS: Readonly<Record<number, PieceSkinMeta>> = {
  101: {
    id: 101,
    name: '传统檀木棋子',
    assetKey: 'piece_classic_wood',
    fallbackFace: '#e8c690',
    fallbackRed: '#921e14',
    fallbackBlack: '#1c1916',
  },
  102: {
    id: 102,
    name: '翡翠玉石棋子',
    assetKey: 'piece_emerald_jade',
    fallbackFace: '#c6e8d6',
    fallbackRed: '#9e1a2c',
    fallbackBlack: '#124230',
  },
  103: {
    id: 103,
    name: '玄铁战甲棋子',
    assetKey: 'piece_obsidian_iron',
    fallbackFace: '#343942',
    fallbackRed: '#e46658',
    fallbackBlack: '#e0e4ea',
  },
  104: {
    id: 104,
    name: '宋韵通宝棋子',
    assetKey: 'piece_song_coin',
    fallbackFace: '#4c2b1b',
    fallbackRed: '#d6a27a',
    fallbackBlack: '#c4be8c',
  },
  105: {
    id: 105,
    name: '林间石径棋子',
    assetKey: 'piece_forest_stone',
    fallbackFace: '#984e3e',
    fallbackRed: '#faf4e8',
    fallbackBlack: '#f4f7f2',
  },
  106: {
    id: 106,
    name: '烽火棋驹棋子',
    assetKey: 'piece_beacon_gold',
    fallbackFace: '#881c12',
    fallbackRed: '#eece82',
    fallbackBlack: '#eed086',
  },
  107: {
    id: 107,
    name: '墨染武当棋子',
    assetKey: 'piece_wudang_ink',
    fallbackFace: '#7e1e1a',
    fallbackRed: '#faf8f4',
    fallbackBlack: '#fafbfa',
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

/** Returns the static PNG URL for the specified board skin ID. */
export function getBoardAssetUrl(skinId?: number): string {
  const meta = resolveBoardSkin(skinId);
  return `${SKINS_BASE_PATH}/boards/${meta.assetKey}/board.png`;
}

/** Returns the static PNG URL for a single piece (face-up or hidden back). */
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
  return `${SKINS_BASE_PATH}/pieces/${meta.assetKey}/${sidePrefix}_${stem}.png`;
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
  lastMove?: Move | null;
  perspective?: SideValue;
  isCheck?: boolean;
  checkedSide?: SideValue;
  boardSkinId?: number;
  redPieceSkinId?: number;
  blackPieceSkinId?: number;
}

/** Parameters describing a move flight (and optional hidden reveal flip). */
export interface MoveAnimationParams {
  from: Position;
  to: Position;
  side: SideValue;
  finalType: PieceTypeValue;
  revealed: boolean;
  finalIsHidden: boolean;
}

/** Parameters describing an immediate local optimistic move or rollback. */
export interface OptimisticMoveParams {
  from: Position;
  to: Position;
  side: SideValue;
  type: PieceTypeValue;
  isHidden: boolean;
}

interface CachedImage {
  img: HTMLImageElement;
  loaded: boolean;
  failed: boolean;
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
  startTime: number;
  flightDurationMs: number;
  startLiftPx: number;
  startOverrideFrac?: number;
  originToPos?: Position;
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

function easeOutQuart(t: number): number {
  const inv = 1 - clamp01(t);
  const inv2 = inv * inv;
  return 1 - inv2 * inv2;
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

  /** Starts a smooth flight (and optional 3D flip) animation for a move. */
  animateMove(params: MoveAnimationParams): void {
    const now = performance.now();
    const startLiftPx = this.consumeLiftPx(params.from, now);

    this.activeMoveAnim = {
      from: { ...params.from },
      to: { ...params.to },
      side: params.side,
      finalType: params.finalType,
      revealed: params.revealed,
      finalIsHidden: params.finalIsHidden,
      startTime: now,
      flightDurationMs: MOVE_FLIGHT_DURATION_MS,
      startLiftPx,
    };
    this.ensureAnimLoop();
  }

  /**
   * Immediately launches a snappy local optimistic flight from the currently
   * lifted piece to the clicked destination with zero network RTT wait.
   */
  startOptimisticMove(params: OptimisticMoveParams): void {
    const now = performance.now();
    const startLiftPx = this.consumeLiftPx(params.from, now);

    this.activeMoveAnim = {
      from: { ...params.from },
      to: { ...params.to },
      side: params.side,
      finalType: params.type,
      revealed: false,
      finalIsHidden: params.isHidden,
      startTime: now,
      flightDurationMs: MOVE_FLIGHT_DURATION_MS,
      startLiftPx,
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
        startTime: now,
        flightDurationMs: 0,
        startLiftPx: 0,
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
      const p = easeOutQuart(elapsed / anim.flightDurationMs);
      startOverrideFrac = clamp01(p);
      startLiftPx =
        anim.startLiftPx * (1 - p) + Math.sin(p * Math.PI) * MOVE_FLIGHT_ARC_PX;
    }

    this.activeMoveAnim = {
      from: { ...params.to },
      to: { ...params.from },
      side: params.side,
      finalType: params.type,
      revealed: false,
      finalIsHidden: params.isHidden,
      startTime: now,
      flightDurationMs: ROLLBACK_FLIGHT_DURATION_MS,
      startLiftPx,
      startOverrideFrac,
      originToPos: { ...params.to },
    };
    this.ensureAnimLoop();
  }

  private consumeLiftPx(from: Position, now: number): number {
    const fromKey = posKey(from);
    if (this.selectedLift && this.selectedLift.key === fromKey) {
      const px = evalLiftProgress(this.selectedLift, now) * SELECT_LIFT_MAX_PX;
      this.selectedLift = null;
      this.lastSelectedKey = null;
      return px;
    }
    if (this.fallingLifts.has(fromKey)) {
      const falling = this.fallingLifts.get(fromKey);
      this.fallingLifts.delete(fromKey);
      if (falling) {
        return evalLiftProgress(falling, now) * SELECT_LIFT_MAX_PX;
      }
    }
    return 0;
  }

  /** Cancels any in-flight move or lift animations (e.g., on undo or new room). */
  cancelAnimations(): void {
    this.activeMoveAnim = null;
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
      return existing.loaded && !existing.failed ? existing.img : null;
    }

    const img = new Image();
    img.decoding = 'async';
    const entry: CachedImage = { img, loaded: false, failed: false };
    this.imageCache.set(url, entry);

    img.onload = () => {
      entry.loaded = true;
      if (typeof img.decode === 'function') {
        void img.decode().catch(() => {
          // Ignore decode rejection on already-loaded image.
        });
      }
      this.scheduleRedraw();
    };
    img.onerror = () => {
      entry.failed = true;
    };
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
    if (this.activeMoveAnim !== null) {
      const totalMs =
        this.activeMoveAnim.flightDurationMs +
        (this.activeMoveAnim.revealed ? REVEAL_FLIP_DURATION_MS : 0);
      if (now - this.activeMoveAnim.startTime < totalMs) {
        return true;
      }
      this.activeMoveAnim = null;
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
    this.preloadSkin(opts.boardSkinId, opts.redPieceSkinId, opts.blackPieceSkinId);

    const now = performance.now();
    this.syncSelectionAnimation(opts.selected ?? null, now);
    this.renderFrame(opts, now);

    if (this.hasActiveAnimations(now)) {
      this.ensureAnimLoop();
    } else {
      this.stopAnimLoop();
    }
  }

  private syncSelectionAnimation(selected: Position | null, now: number): void {
    const nextKey = selected ? posKey(selected) : null;
    if (nextKey === this.lastSelectedKey) {
      return;
    }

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

    // 1. Static board image (upright & crisp regardless of perspective flip)
    const boardImg = this.requestImage(getBoardAssetUrl(boardSkin.id));
    if (boardImg) {
      ctx.drawImage(boardImg, 0, 0, w, h);
    } else {
      this.drawFallbackBoard(boardSkin);
    }

    // 2. Subtle last-move origin dot & destination halo
    if (opts.lastMove) {
      this.drawLastMoveMarker(opts.lastMove, perspective);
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

    // 3. Static PNG pieces (deferring the currently selected or flying piece to draw on top)
    const cellSize = Math.min(this.stepX, this.stepY);
    const drawSize = cellSize * PIECE_DRAW_RATIO;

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

      const pieceSkinId =
        piece.side === Side.RED ? opts.redPieceSkinId : opts.blackPieceSkinId;
      const { x, y } = this.toDisplayCoords(
        { row: piece.row, col: piece.col },
        perspective,
      );

      if (this.selectedLift && this.selectedLift.key === key) {
        liftedSelectedPiece = {
          piece,
          x,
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

      this.drawPieceSprite({
        x,
        y,
        drawSize,
        side: piece.side,
        type: piece.type,
        isHidden: piece.is_hidden,
        skinId: pieceSkinId,
        liftPx,
        scale,
        scaleX: 1,
        shadowStrength: liftProg,
      });

      this.drawCheckRingIfNeeded(piece, x, y - liftPx, cellSize, opts);
    }

    // 4. Draw lifted selected piece on top with clean lift, subtle scale, and soft shadow
    if (liftedSelectedPiece) {
      const { piece, x, y, liftProgress, skinId } = liftedSelectedPiece;
      const liftPx = liftProgress * SELECT_LIFT_MAX_PX;
      const scale = 1 + liftProgress * SELECT_SCALE_BOOST;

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
        shadowStrength: liftProgress,
      });

      this.drawCheckRingIfNeeded(piece, x, y - liftPx, cellSize, opts);
    }

    // 5. Draw active flying / flipping piece above everything else
    if (anim) {
      this.drawActiveMoveAnim(anim, opts, perspective, cellSize, drawSize, now);
    }
  }

  private drawActiveMoveAnim(
    anim: ActiveMoveAnim,
    opts: RenderOptions,
    perspective: SideValue,
    cellSize: number,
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
    const skinId =
      anim.side === Side.RED ? opts.redPieceSkinId : opts.blackPieceSkinId;

    if (anim.flightDurationMs > 0 && elapsed < anim.flightDurationMs) {
      const p = easeOutQuart(elapsed / anim.flightDurationMs);
      const x = fromPt.x + (toPt.x - fromPt.x) * p;
      const y = fromPt.y + (toPt.y - fromPt.y) * p;
      const arcLift =
        anim.startLiftPx * (1 - p) + Math.sin(p * Math.PI) * MOVE_FLIGHT_ARC_PX;
      const normalizedLift = clamp01(arcLift / MOVE_FLIGHT_ARC_PX);
      const scale = 1 + normalizedLift * MOVE_FLIGHT_SCALE_BOOST;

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
        shadowStrength: normalizedLift,
      });
      return;
    }

    // Phase 2: 3D horizontal reveal flip (scaleX: 1 -> 0 -> 1)
    const flipElapsed = elapsed - anim.flightDurationMs;
    const fp = easeInOutQuad(flipElapsed / REVEAL_FLIP_DURATION_MS);
    const scaleX = Math.max(MIN_FLIP_SCALE_X, Math.abs(Math.cos(fp * Math.PI)));
    const showingFace = fp >= 0.5;
    const flipLift = Math.sin(fp * Math.PI) * REVEAL_FLIP_LIFT_PX;

    this.drawPieceSprite({
      x: toPt.x,
      y: toPt.y,
      drawSize,
      side: anim.side,
      type: showingFace ? anim.finalType : PieceType.HIDDEN,
      isHidden: !showingFace,
      skinId,
      liftPx: flipLift,
      scale: 1 + Math.sin(fp * Math.PI) * 0.04,
      scaleX,
      shadowStrength: Math.sin(fp * Math.PI) * 0.6,
    });

    if (showingFace && opts.isCheck && anim.finalType === PieceType.GENERAL) {
      this.drawSubtleRing(
        toPt.x,
        toPt.y - flipLift,
        cellSize * CHECK_RING_RATIO,
        'rgba(185, 56, 48, 0.88)',
        2.2,
        'rgba(185, 56, 48, 0.35)',
      );
    }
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
    shadowStrength: number;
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
      shadowStrength,
    } = params;

    if (shadowStrength > 0.01) {
      ctx.save();
      const shadowRadius = drawSize * 0.43 * (1 - shadowStrength * 0.06);
      ctx.fillStyle = `rgba(0, 0, 0, ${(0.28 * shadowStrength).toFixed(3)})`;
      ctx.beginPath();
      ctx.ellipse(
        x + shadowStrength * 1.5,
        y + 3 + liftPx * 0.38,
        shadowRadius * Math.max(0.35, scaleX),
        shadowRadius * 0.82,
        0,
        0,
        Math.PI * 2,
      );
      ctx.fill();
      ctx.restore();
    }

    const pieceUrl = getPieceAssetUrl(skinId, side, type, isHidden);
    const pieceImg = this.requestImage(pieceUrl);

    ctx.save();
    ctx.translate(x, y - liftPx);
    ctx.scale(scale * scaleX, scale);
    const halfDraw = drawSize * 0.5;
    if (pieceImg) {
      ctx.drawImage(pieceImg, -halfDraw, -halfDraw, drawSize, drawSize);
    } else {
      // Soft neutral wood placeholder while PNG streams in (never flashes bright solid text)
      this.drawSoftLoadingDisc(drawSize * 0.44);
    }
    ctx.restore();
  }

  private drawCheckRingIfNeeded(
    piece: VisiblePiece,
    x: number,
    y: number,
    cellSize: number,
    opts: RenderOptions,
  ): void {
    const isCheckedGeneral =
      Boolean(opts.isCheck) &&
      !piece.is_hidden &&
      piece.type === PieceType.GENERAL &&
      piece.side === opts.checkedSide;
    if (isCheckedGeneral) {
      this.drawSubtleRing(
        x,
        y,
        cellSize * CHECK_RING_RATIO,
        'rgba(185, 56, 48, 0.88)',
        2.2,
        'rgba(185, 56, 48, 0.35)',
      );
    }
  }

  private drawSoftLoadingDisc(radius: number): void {
    const ctx = this.ctx;
    ctx.fillStyle = 'rgba(186, 152, 110, 0.34)';
    ctx.beginPath();
    ctx.arc(0, 0, radius, 0, Math.PI * 2);
    ctx.fill();
    ctx.strokeStyle = 'rgba(116, 86, 54, 0.28)';
    ctx.lineWidth = 1;
    ctx.stroke();
  }

  private drawFallbackBoard(skin: BoardSkinMeta): void {
    const ctx = this.ctx;
    const w = this.logicalWidth;
    const h = this.logicalHeight;
    ctx.fillStyle = skin.fallbackBg;
    ctx.fillRect(0, 0, w, h);

    ctx.strokeStyle = skin.fallbackLine;
    ctx.lineWidth = 1.2;
    for (let r = 0; r < BOARD_ROWS; r++) {
      const y = this.padY + r * this.stepY;
      ctx.beginPath();
      ctx.moveTo(this.padX, y);
      ctx.lineTo(w - this.padX, y);
      ctx.stroke();
    }
    for (let c = 0; c < BOARD_COLS; c++) {
      const x = this.padX + c * this.stepX;
      ctx.beginPath();
      if (c === 0 || c === MAX_COL_INDEX) {
        ctx.moveTo(x, this.padY);
        ctx.lineTo(x, h - this.padY);
      } else {
        ctx.moveTo(x, this.padY);
        ctx.lineTo(x, this.padY + 4 * this.stepY);
        ctx.moveTo(x, this.padY + 5 * this.stepY);
        ctx.lineTo(x, h - this.padY);
      }
      ctx.stroke();
    }
  }

  private drawLastMoveMarker(move: Move, perspective: SideValue): void {
    const ctx = this.ctx;
    const fromPt = this.toDisplayCoords(move.from, perspective);
    const toPt = this.toDisplayCoords(move.to, perspective);
    const cellSize = Math.min(this.stepX, this.stepY);

    ctx.save();
    // Soft origin circle matching ref/3.jpg subtle point indicator
    ctx.fillStyle = 'rgba(255, 255, 255, 0.28)';
    ctx.beginPath();
    ctx.arc(
      fromPt.x,
      fromPt.y,
      cellSize * LAST_MOVE_ORIGIN_RATIO,
      0,
      Math.PI * 2,
    );
    ctx.fill();

    ctx.fillStyle = 'rgba(255, 255, 255, 0.85)';
    ctx.beginPath();
    ctx.arc(fromPt.x, fromPt.y, 3.2, 0, Math.PI * 2);
    ctx.fill();

    // Restrained ring under destination piece
    ctx.strokeStyle = 'rgba(255, 248, 224, 0.72)';
    ctx.lineWidth = 1.8;
    ctx.beginPath();
    ctx.arc(toPt.x, toPt.y, cellSize * LAST_MOVE_DEST_RATIO, 0, Math.PI * 2);
    ctx.stroke();
    ctx.restore();
  }

  private drawSubtleRing(
    x: number,
    y: number,
    radius: number,
    strokeStyle: string,
    lineWidth: number,
    glowColor: string,
  ): void {
    const ctx = this.ctx;
    ctx.save();
    ctx.strokeStyle = strokeStyle;
    ctx.lineWidth = lineWidth;
    ctx.shadowColor = glowColor;
    ctx.shadowBlur = 8;
    ctx.beginPath();
    ctx.arc(x, y, radius, 0, Math.PI * 2);
    ctx.stroke();
    ctx.restore();
  }
}
