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
  pieceLabel,
} from './types';

const BOARD_ROWS = 10;
const BOARD_COLS = 9;
const MAX_ROW_INDEX = BOARD_ROWS - 1;
const MAX_COL_INDEX = BOARD_COLS - 1;
const HIT_RADIUS_RATIO = 0.48;
const PIECE_DRAW_RATIO = 0.94;
const LAST_MOVE_ORIGIN_RATIO = 0.24;
const LAST_MOVE_DEST_RATIO = 0.46;
const SELECTION_RING_RATIO = 0.47;
const CHECK_RING_RATIO = 0.48;
const MAX_DPR = 2;
const SKINS_BASE_PATH = '/assets/skins';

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
    name: '经典木纹棋盘',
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
};

/** Built-in static piece skin packs aligned with `deploy/sql/001_init.sql`. */
export const PIECE_SKINS: Readonly<Record<number, PieceSkinMeta>> = {
  101: {
    id: 101,
    name: '传统旋木棋子',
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

interface CachedImage {
  img: HTMLImageElement;
  loaded: boolean;
  failed: boolean;
}

/**
 * HTML5 Canvas 9x10 Jieqi/Xiangqi renderer backed by static PNG skin assets.
 * Loads and caches board & piece PNGs asynchronously, triggers redraw on load,
 * and keeps move/selection indicators intentionally minimal and restrained.
 */
export class BoardRenderer {
  private readonly ctx: CanvasRenderingContext2D;
  private readonly logicalWidth: number;
  private readonly logicalHeight: number;
  private readonly padX = 48;
  private readonly padY = 48;
  private readonly imageCache = new Map<string, CachedImage>();
  private lastRenderOpts: RenderOptions | null = null;
  private redrawScheduled = false;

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
    this.setupHiDPI();
  }

  private setupHiDPI(): void {
    const dpr = Math.max(1, Math.min(MAX_DPR, window.devicePixelRatio || 1));
    this.canvas.width = this.logicalWidth * dpr;
    this.canvas.height = this.logicalHeight * dpr;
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
    const entry: CachedImage = { img, loaded: false, failed: false };
    this.imageCache.set(url, entry);

    img.onload = () => {
      entry.loaded = true;
      this.scheduleRedraw();
    };
    img.onerror = () => {
      entry.failed = true;
    };
    img.src = url;
    return null;
  }

  private scheduleRedraw(): void {
    if (this.redrawScheduled) {
      return;
    }
    this.redrawScheduled = true;
    window.requestAnimationFrame(() => {
      this.redrawScheduled = false;
      if (this.onAssetLoad) {
        this.onAssetLoad();
      } else if (this.lastRenderOpts) {
        this.render(this.lastRenderOpts);
      }
    });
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
    this.render({ pieces: [], perspective, boardSkinId });
  }

  /** Draws the complete static-asset board, subtle markers, and pieces. */
  render(opts: RenderOptions): void {
    this.lastRenderOpts = opts;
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

    // 3. Static PNG pieces (face-up or scroll-pattern hidden backs)
    const cellSize = Math.min(this.stepX, this.stepY);
    const drawSize = cellSize * PIECE_DRAW_RATIO;
    const halfDraw = drawSize * 0.5;

    for (const piece of opts.pieces) {
      const pieceSkinId =
        piece.side === Side.RED ? opts.redPieceSkinId : opts.blackPieceSkinId;
      const { x, y } = this.toDisplayCoords(
        { row: piece.row, col: piece.col },
        perspective,
      );

      const pieceUrl = getPieceAssetUrl(
        pieceSkinId,
        piece.side,
        piece.type,
        piece.is_hidden,
      );
      const pieceImg = this.requestImage(pieceUrl);
      if (pieceImg) {
        ctx.drawImage(pieceImg, x - halfDraw, y - halfDraw, drawSize, drawSize);
      } else {
        this.drawFallbackPiece(piece, x, y, cellSize * 0.42, resolvePieceSkin(pieceSkinId));
      }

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

    // 4. Minimalist selection halo around the active piece
    if (opts.selected) {
      const { x, y } = this.toDisplayCoords(opts.selected, perspective);
      this.drawSubtleRing(
        x,
        y,
        cellSize * SELECTION_RING_RATIO,
        'rgba(255, 252, 240, 0.9)',
        2,
        'rgba(255, 250, 232, 0.4)',
      );
    }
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

  private drawFallbackPiece(
    piece: VisiblePiece,
    x: number,
    y: number,
    radius: number,
    skin: PieceSkinMeta,
  ): void {
    const ctx = this.ctx;
    const ink = piece.side === Side.RED ? skin.fallbackRed : skin.fallbackBlack;
    ctx.save();
    ctx.fillStyle = skin.fallbackFace;
    ctx.beginPath();
    ctx.arc(x, y, radius, 0, Math.PI * 2);
    ctx.fill();
    ctx.strokeStyle = ink;
    ctx.lineWidth = 1.6;
    ctx.stroke();
    if (!piece.is_hidden) {
      ctx.fillStyle = ink;
      ctx.font = 'bold 20px "STKaiti", "SimSun", serif';
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.fillText(pieceLabel(piece.side, piece.type, false), x, y + 1);
    }
    ctx.restore();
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
    ctx.arc(fromPt.x, fromPt.y, cellSize * LAST_MOVE_ORIGIN_RATIO, 0, Math.PI * 2);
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
