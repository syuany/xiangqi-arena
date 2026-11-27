import {
  DEFAULT_BOARD_SKIN_ID,
  DEFAULT_PIECE_SKIN_ID,
  type Move,
  PieceType,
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
const OUTER_FRAME_INSET = 10;
const PALACE_START_COL = 3;
const PALACE_END_COL = 5;
const RIVER_TOP_ROW = 4;
const RIVER_BOTTOM_ROW = 5;
const RIVER_CENTER_ROW = 4.5;
const RIVER_LEFT_COL = 2;
const RIVER_RIGHT_COL = 6;
const STAR_GAP = 4;
const STAR_ARM = 8;
const PIECE_RADIUS_RATIO = 0.43;
const LAST_MOVE_RADIUS_RATIO = 0.44;
const SELECTION_HALF_RATIO = 0.46;
const SELECTION_ARM = 9;
const MAX_DPR = 2;

/** Visual palette definition for a procedural Xiangqi/Jieqi board skin. */
export interface BoardTheme {
  id: number;
  name: string;
  bgStart: string;
  bgEnd: string;
  outerBorder: string;
  gridLine: string;
  starLine: string;
  riverText: string;
  lastMoveStroke: string;
  lastMoveFill: string;
  selectionColor: string;
  previewGradient: string;
  previewAccent: string;
}

/** Visual palette definition for a procedural Xiangqi/Jieqi piece skin. */
export interface PieceTheme {
  id: number;
  name: string;
  faceStart: string;
  faceEnd: string;
  redBorder: string;
  redInnerRing: string;
  redText: string;
  blackBorder: string;
  blackInnerRing: string;
  blackText: string;
  hiddenRedStart: string;
  hiddenRedEnd: string;
  hiddenRedRing: string;
  hiddenRedText: string;
  hiddenBlackStart: string;
  hiddenBlackEnd: string;
  hiddenBlackRing: string;
  hiddenBlackText: string;
  previewGradient: string;
  previewAccent: string;
}

/** Built-in procedural board skin themes aligned with `deploy/sql/001_init.sql`. */
export const BOARD_THEMES: Readonly<Record<number, BoardTheme>> = {
  1: {
    id: 1,
    name: '经典红木棋盘',
    bgStart: '#f5d9a6',
    bgEnd: '#e6be7a',
    outerBorder: '#5a3518',
    gridLine: '#4a2e16',
    starLine: '#5c3a21',
    riverText: '#5c381a',
    lastMoveStroke: 'rgba(37, 99, 235, 0.78)',
    lastMoveFill: 'rgba(37, 99, 235, 0.18)',
    selectionColor: '#d97706',
    previewGradient: 'linear-gradient(135deg, #f5d9a6 0%, #e6be7a 100%)',
    previewAccent: '#5a3518',
  },
  2: {
    id: 2,
    name: '青花瓷韵棋盘',
    bgStart: '#f8fbff',
    bgEnd: '#dbeafe',
    outerBorder: '#1e3a8a',
    gridLine: '#1d4ed8',
    starLine: '#2563eb',
    riverText: '#1e40af',
    lastMoveStroke: 'rgba(14, 116, 144, 0.85)',
    lastMoveFill: 'rgba(14, 116, 144, 0.20)',
    selectionColor: '#0284c7',
    previewGradient: 'linear-gradient(135deg, #f8fbff 0%, #bfdbfe 100%)',
    previewAccent: '#1d4ed8',
  },
  3: {
    id: 3,
    name: '墨玉鎏金棋盘',
    bgStart: '#1e293b',
    bgEnd: '#0f172a',
    outerBorder: '#d4af37',
    gridLine: '#caa246',
    starLine: '#e6c665',
    riverText: '#f5d061',
    lastMoveStroke: 'rgba(250, 204, 21, 0.90)',
    lastMoveFill: 'rgba(250, 204, 21, 0.22)',
    selectionColor: '#fbbf24',
    previewGradient: 'linear-gradient(135deg, #1e293b 0%, #0f172a 100%)',
    previewAccent: '#d4af37',
  },
};

/** Built-in procedural piece skin themes aligned with `deploy/sql/001_init.sql`. */
export const PIECE_THEMES: Readonly<Record<number, PieceTheme>> = {
  101: {
    id: 101,
    name: '传统檀木棋子',
    faceStart: '#fffaf0',
    faceEnd: '#edd8b0',
    redBorder: '#b91c1c',
    redInnerRing: 'rgba(185, 28, 28, 0.45)',
    redText: '#b91c1c',
    blackBorder: '#1f2937',
    blackInnerRing: 'rgba(31, 41, 55, 0.45)',
    blackText: '#111827',
    hiddenRedStart: '#b83227',
    hiddenRedEnd: '#7a1c14',
    hiddenRedRing: '#f2c17d',
    hiddenRedText: '#fde6ba',
    hiddenBlackStart: '#3a424e',
    hiddenBlackEnd: '#1a2028',
    hiddenBlackRing: '#c2cbd6',
    hiddenBlackText: '#e5ebf2',
    previewGradient: 'radial-gradient(circle at 30% 30%, #fffaf0, #edd8b0)',
    previewAccent: '#b91c1c',
  },
  102: {
    id: 102,
    name: '翡翠玉石棋子',
    faceStart: '#ecfdf5',
    faceEnd: '#a7f3d0',
    redBorder: '#be123c',
    redInnerRing: 'rgba(190, 18, 60, 0.48)',
    redText: '#9f1239',
    blackBorder: '#065f46',
    blackInnerRing: 'rgba(6, 95, 70, 0.48)',
    blackText: '#064e3b',
    hiddenRedStart: '#9f1239',
    hiddenRedEnd: '#4c0519',
    hiddenRedRing: '#6ee7b7',
    hiddenRedText: '#d1fae5',
    hiddenBlackStart: '#047857',
    hiddenBlackEnd: '#022c22',
    hiddenBlackRing: '#a7f3d0',
    hiddenBlackText: '#ecfdf5',
    previewGradient: 'radial-gradient(circle at 30% 30%, #ecfdf5, #6ee7b7)',
    previewAccent: '#047857',
  },
  103: {
    id: 103,
    name: '玄铁战甲棋子',
    faceStart: '#475569',
    faceEnd: '#0f172a',
    redBorder: '#fb7185',
    redInnerRing: 'rgba(251, 113, 133, 0.55)',
    redText: '#fda4af',
    blackBorder: '#94a3b8',
    blackInnerRing: 'rgba(148, 163, 184, 0.55)',
    blackText: '#e2e8f0',
    hiddenRedStart: '#7f1d1d',
    hiddenRedEnd: '#270a0a',
    hiddenRedRing: '#f59e0b',
    hiddenRedText: '#fde68a',
    hiddenBlackStart: '#1e293b',
    hiddenBlackEnd: '#020617',
    hiddenBlackRing: '#38bdf8',
    hiddenBlackText: '#bae6fd',
    previewGradient: 'radial-gradient(circle at 30% 30%, #475569, #0f172a)',
    previewAccent: '#fb7185',
  },
};

/** Resolves a board skin theme by ID, falling back to Classic Mahogany (1). */
export function resolveBoardTheme(skinId?: number): BoardTheme {
  if (skinId !== undefined && BOARD_THEMES[skinId]) {
    return BOARD_THEMES[skinId];
  }
  return BOARD_THEMES[DEFAULT_BOARD_SKIN_ID];
}

/** Resolves a piece skin theme by ID, falling back to Classic Sandalwood (101). */
export function resolvePieceTheme(skinId?: number): PieceTheme {
  if (skinId !== undefined && PIECE_THEMES[skinId]) {
    return PIECE_THEMES[skinId];
  }
  return PIECE_THEMES[DEFAULT_PIECE_SKIN_ID];
}

/** Returns shop preview styling for any board or piece skin ID. */
export function getSkinPreviewStyle(skinId: number): {
  background: string;
  borderColor: string;
} {
  if (BOARD_THEMES[skinId]) {
    return {
      background: BOARD_THEMES[skinId].previewGradient,
      borderColor: BOARD_THEMES[skinId].previewAccent,
    };
  }
  if (PIECE_THEMES[skinId]) {
    return {
      background: PIECE_THEMES[skinId].previewGradient,
      borderColor: PIECE_THEMES[skinId].previewAccent,
    };
  }
  return {
    background: BOARD_THEMES[DEFAULT_BOARD_SKIN_ID].previewGradient,
    borderColor: BOARD_THEMES[DEFAULT_BOARD_SKIN_ID].previewAccent,
  };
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

/**
 * HTML5 Canvas 9x10 Jieqi/Xiangqi board renderer.
 * Supports 6 procedural board & piece cosmetic themes, palace diagonals, river
 * calligraphy, star marks, face-up/hidden pieces, selection highlights, and
 * last-move trajectory indicators.
 */
export class BoardRenderer {
  private readonly ctx: CanvasRenderingContext2D;
  private readonly logicalWidth: number;
  private readonly logicalHeight: number;
  private readonly padX = 48;
  private readonly padY = 48;

  constructor(private readonly canvas: HTMLCanvasElement) {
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

  /** Converts canvas client coordinates into standard board coords (0..9, 0..8). */
  hitTest(
    clientX: number,
    clientY: number,
    perspective: SideValue = Side.RED,
  ): Position | null {
    const rect = this.canvas.getBoundingClientRect();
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

  /** Draws the complete themed board, markers, pieces, and selection overlay. */
  render(opts: RenderOptions): void {
    const perspective = opts.perspective ?? Side.RED;
    const boardTheme = resolveBoardTheme(opts.boardSkinId);
    const redPieceTheme = resolvePieceTheme(opts.redPieceSkinId);
    const blackPieceTheme = resolvePieceTheme(opts.blackPieceSkinId);
    const ctx = this.ctx;
    const w = this.logicalWidth;
    const h = this.logicalHeight;

    // 1. 棋盘主题渐变背景与双边框
    const bgGrad = ctx.createLinearGradient(0, 0, w, h);
    bgGrad.addColorStop(0, boardTheme.bgStart);
    bgGrad.addColorStop(1, boardTheme.bgEnd);
    ctx.fillStyle = bgGrad;
    ctx.fillRect(0, 0, w, h);

    ctx.strokeStyle = boardTheme.outerBorder;
    ctx.lineWidth = 3;
    ctx.strokeRect(
      this.padX - OUTER_FRAME_INSET,
      this.padY - OUTER_FRAME_INSET,
      w - (this.padX - OUTER_FRAME_INSET) * 2,
      h - (this.padY - OUTER_FRAME_INSET) * 2,
    );

    ctx.strokeStyle = boardTheme.gridLine;
    ctx.lineWidth = 1.4;

    // 2. 10 条横线
    for (let r = 0; r < BOARD_ROWS; r++) {
      const y = this.padY + r * this.stepY;
      ctx.beginPath();
      ctx.moveTo(this.padX, y);
      ctx.lineTo(w - this.padX, y);
      ctx.stroke();
    }

    // 3. 9 条竖线（楚河汉界断开中间 7 条）
    for (let c = 0; c < BOARD_COLS; c++) {
      const x = this.padX + c * this.stepX;
      ctx.beginPath();
      if (c === 0 || c === MAX_COL_INDEX) {
        ctx.moveTo(x, this.padY);
        ctx.lineTo(x, h - this.padY);
      } else {
        ctx.moveTo(x, this.padY);
        ctx.lineTo(x, this.padY + RIVER_TOP_ROW * this.stepY);
        ctx.moveTo(x, this.padY + RIVER_BOTTOM_ROW * this.stepY);
        ctx.lineTo(x, h - this.padY);
      }
      ctx.stroke();
    }

    // 4. 上下九宫斜线
    this.drawPalaceDiagonals(0);
    this.drawPalaceDiagonals(7);

    // 5. 炮位与兵位星标折角
    const starCoords: Array<[number, number]> = [
      [2, 1],
      [2, 7],
      [7, 1],
      [7, 7],
      [3, 0],
      [3, 2],
      [3, 4],
      [3, 6],
      [3, 8],
      [6, 0],
      [6, 2],
      [6, 4],
      [6, 6],
      [6, 8],
    ];
    for (const [r, c] of starCoords) {
      this.drawStarMark(r, c, boardTheme.starLine);
    }

    // 6. 楚河汉界文字
    ctx.save();
    ctx.fillStyle = boardTheme.riverText;
    ctx.font = 'bold 26px "KaiTi", "STKaiti", "SimSun", serif';
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    const riverY = this.padY + RIVER_CENTER_ROW * this.stepY;
    const leftText = perspective === Side.BLACK ? '汉 界' : '楚 河';
    const rightText = perspective === Side.BLACK ? '楚 河' : '汉 界';
    ctx.fillText(leftText, this.padX + RIVER_LEFT_COL * this.stepX, riverY);
    ctx.fillText(rightText, this.padX + RIVER_RIGHT_COL * this.stepX, riverY);
    ctx.restore();

    // 7. 上一步落子轨迹高亮
    if (opts.lastMove) {
      this.drawLastMove(opts.lastMove, perspective, boardTheme);
    }

    // 8. 绘制棋子（明子 / 暗子，红黑各自呈现对应玩家已装备棋子皮肤）
    for (const piece of opts.pieces) {
      const isCheckedGeneral =
        Boolean(opts.isCheck) &&
        !piece.is_hidden &&
        piece.type === PieceType.GENERAL &&
        piece.side === opts.checkedSide;
      const pieceTheme =
        piece.side === Side.RED ? redPieceTheme : blackPieceTheme;
      this.drawPiece(piece, perspective, isCheckedGeneral, pieceTheme);
    }

    // 9. 当前选中框高亮
    if (opts.selected) {
      this.drawSelectionBrackets(
        opts.selected,
        perspective,
        boardTheme.selectionColor,
      );
    }
  }

  private drawPalaceDiagonals(topRow: number): void {
    const ctx = this.ctx;
    const x1 = this.padX + PALACE_START_COL * this.stepX;
    const x2 = this.padX + PALACE_END_COL * this.stepX;
    const y1 = this.padY + topRow * this.stepY;
    const y2 = this.padY + (topRow + 2) * this.stepY;

    ctx.beginPath();
    ctx.moveTo(x1, y1);
    ctx.lineTo(x2, y2);
    ctx.moveTo(x2, y1);
    ctx.lineTo(x1, y2);
    ctx.stroke();
  }

  private drawStarMark(row: number, col: number, color: string): void {
    const ctx = this.ctx;
    const x = this.padX + col * this.stepX;
    const y = this.padY + row * this.stepY;

    const corners: Array<[number, number]> = [];
    if (col > 0) corners.push([-1, -1], [-1, 1]);
    if (col < MAX_COL_INDEX) corners.push([1, -1], [1, 1]);

    ctx.save();
    ctx.strokeStyle = color;
    ctx.lineWidth = 1.2;
    for (const [dx, dy] of corners) {
      ctx.beginPath();
      ctx.moveTo(x + dx * STAR_GAP, y + dy * (STAR_GAP + STAR_ARM));
      ctx.lineTo(x + dx * STAR_GAP, y + dy * STAR_GAP);
      ctx.lineTo(x + dx * (STAR_GAP + STAR_ARM), y + dy * STAR_GAP);
      ctx.stroke();
    }
    ctx.restore();
  }

  private drawLastMove(
    move: Move,
    perspective: SideValue,
    theme: BoardTheme,
  ): void {
    const ctx = this.ctx;
    const fromPt = this.toDisplayCoords(move.from, perspective);
    const toPt = this.toDisplayCoords(move.to, perspective);
    const r = Math.min(this.stepX, this.stepY) * LAST_MOVE_RADIUS_RATIO;

    ctx.save();
    ctx.strokeStyle = theme.lastMoveStroke;
    ctx.lineWidth = 2.5;
    ctx.setLineDash([5, 4]);
    ctx.beginPath();
    ctx.arc(fromPt.x, fromPt.y, r * 0.72, 0, Math.PI * 2);
    ctx.stroke();

    ctx.lineWidth = 2;
    ctx.beginPath();
    ctx.moveTo(fromPt.x, fromPt.y);
    ctx.lineTo(toPt.x, toPt.y);
    ctx.stroke();

    ctx.setLineDash([]);
    ctx.fillStyle = theme.lastMoveFill;
    ctx.beginPath();
    ctx.arc(toPt.x, toPt.y, r, 0, Math.PI * 2);
    ctx.fill();
    ctx.restore();
  }

  private drawPiece(
    piece: VisiblePiece,
    perspective: SideValue,
    isCheckedGeneral: boolean,
    theme: PieceTheme,
  ): void {
    const ctx = this.ctx;
    const { x, y } = this.toDisplayCoords(
      { row: piece.row, col: piece.col },
      perspective,
    );
    const radius = Math.min(this.stepX, this.stepY) * PIECE_RADIUS_RATIO;
    const isRed = piece.side === Side.RED;

    ctx.save();
    ctx.shadowColor = 'rgba(0, 0, 0, 0.35)';
    ctx.shadowBlur = 5;
    ctx.shadowOffsetX = 1.5;
    ctx.shadowOffsetY = 2.5;

    if (piece.is_hidden) {
      const grad = ctx.createRadialGradient(x - 5, y - 5, 3, x, y, radius);
      if (isRed) {
        grad.addColorStop(0, theme.hiddenRedStart);
        grad.addColorStop(1, theme.hiddenRedEnd);
      } else {
        grad.addColorStop(0, theme.hiddenBlackStart);
        grad.addColorStop(1, theme.hiddenBlackEnd);
      }
      ctx.fillStyle = grad;
      ctx.beginPath();
      ctx.arc(x, y, radius, 0, Math.PI * 2);
      ctx.fill();

      ctx.shadowColor = 'transparent';
      ctx.strokeStyle = isRed ? theme.hiddenRedRing : theme.hiddenBlackRing;
      ctx.lineWidth = 2;
      ctx.beginPath();
      ctx.arc(x, y, radius - 3.5, 0, Math.PI * 2);
      ctx.stroke();

      ctx.fillStyle = isRed ? theme.hiddenRedText : theme.hiddenBlackText;
      ctx.font = 'bold 21px "KaiTi", "STKaiti", serif';
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.fillText('暗', x, y + 1);
    } else {
      const grad = ctx.createRadialGradient(x - 6, y - 6, 3, x, y, radius);
      grad.addColorStop(0, theme.faceStart);
      grad.addColorStop(1, theme.faceEnd);
      ctx.fillStyle = grad;
      ctx.beginPath();
      ctx.arc(x, y, radius, 0, Math.PI * 2);
      ctx.fill();

      ctx.shadowColor = 'transparent';
      ctx.strokeStyle = isCheckedGeneral
        ? '#ef4444'
        : isRed
          ? theme.redBorder
          : theme.blackBorder;
      ctx.lineWidth = isCheckedGeneral ? 3.2 : 2.2;
      ctx.beginPath();
      ctx.arc(x, y, radius - 1, 0, Math.PI * 2);
      ctx.stroke();

      ctx.strokeStyle = isRed ? theme.redInnerRing : theme.blackInnerRing;
      ctx.lineWidth = 1;
      ctx.beginPath();
      ctx.arc(x, y, radius - 4.5, 0, Math.PI * 2);
      ctx.stroke();

      ctx.fillStyle = isRed ? theme.redText : theme.blackText;
      ctx.font = 'bold 23px "KaiTi", "STKaiti", "SimSun", serif';
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.fillText(pieceLabel(piece.side, piece.type, false), x, y + 1);
    }
    ctx.restore();
  }

  private drawSelectionBrackets(
    pos: Position,
    perspective: SideValue,
    color: string,
  ): void {
    const ctx = this.ctx;
    const { x, y } = this.toDisplayCoords(pos, perspective);
    const half = Math.min(this.stepX, this.stepY) * SELECTION_HALF_RATIO;

    ctx.save();
    ctx.strokeStyle = color;
    ctx.lineWidth = 3;
    const corners: Array<[number, number]> = [
      [-1, -1],
      [1, -1],
      [-1, 1],
      [1, 1],
    ];
    for (const [dx, dy] of corners) {
      ctx.beginPath();
      ctx.moveTo(x + dx * half, y + dy * (half - SELECTION_ARM));
      ctx.lineTo(x + dx * half, y + dy * half);
      ctx.lineTo(x + dx * (half - SELECTION_ARM), y + dy * half);
      ctx.stroke();
    }
    ctx.restore();
  }
}
