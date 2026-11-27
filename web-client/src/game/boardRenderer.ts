import {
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

/** Rendering options for a single Xiangqi/Jieqi board frame. */
export interface RenderOptions {
  pieces: VisiblePiece[];
  selected?: Position | null;
  lastMove?: Move | null;
  perspective?: SideValue;
  isCheck?: boolean;
  checkedSide?: SideValue;
}

/**
 * HTML5 Canvas 9x10 Jieqi/Xiangqi board renderer.
 * Supports palace diagonals, river text, star marks, face-up/hidden pieces,
 * selection highlights, and last-move trajectory indicators.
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
    const dpr = Math.max(1, Math.min(2, window.devicePixelRatio || 1));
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

  /** Renders an empty board with no pieces. */
  drawEmptyBoard(perspective: SideValue = Side.RED): void {
    this.render({ pieces: [], perspective });
  }

  /** Draws the complete board, markers, pieces, and selection overlay. */
  render(opts: RenderOptions): void {
    const perspective = opts.perspective ?? Side.RED;
    const ctx = this.ctx;
    const w = this.logicalWidth;
    const h = this.logicalHeight;

    // 1. 木纹质感棋盘底色与双边框
    const bgGrad = ctx.createLinearGradient(0, 0, w, h);
    bgGrad.addColorStop(0, '#f5d9a6');
    bgGrad.addColorStop(1, '#e6be7a');
    ctx.fillStyle = bgGrad;
    ctx.fillRect(0, 0, w, h);

    ctx.strokeStyle = '#5a3518';
    ctx.lineWidth = 3;
    ctx.strokeRect(this.padX - 10, this.padY - 10, w - (this.padX - 10) * 2, h - (this.padY - 10) * 2);

    ctx.strokeStyle = '#4a2e16';
    ctx.lineWidth = 1.4;

    // 2. 10 条横线
    for (let r = 0; r < 10; r++) {
      const y = this.padY + r * this.stepY;
      ctx.beginPath();
      ctx.moveTo(this.padX, y);
      ctx.lineTo(w - this.padX, y);
      ctx.stroke();
    }

    // 3. 9 条竖线（楚河汉界断开中间 7 条）
    for (let c = 0; c < 9; c++) {
      const x = this.padX + c * this.stepX;
      ctx.beginPath();
      if (c === 0 || c === 8) {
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

    // 4. 上下九宫斜线
    this.drawPalaceDiagonals(0);
    this.drawPalaceDiagonals(7);

    // 5. 炮位与兵位星标折角
    const starCoords: Array<[number, number]> = [
      [2, 1], [2, 7], [7, 1], [7, 7],
      [3, 0], [3, 2], [3, 4], [3, 6], [3, 8],
      [6, 0], [6, 2], [6, 4], [6, 6], [6, 8],
    ];
    for (const [r, c] of starCoords) {
      this.drawStarMark(r, c);
    }

    // 6. 楚河汉界文字
    ctx.save();
    ctx.fillStyle = '#5c381a';
    ctx.font = 'bold 26px "KaiTi", "STKaiti", "SimSun", serif';
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    const riverY = this.padY + 4.5 * this.stepY;
    const leftText = perspective === Side.BLACK ? '汉 界' : '楚 河';
    const rightText = perspective === Side.BLACK ? '楚 河' : '汉 界';
    ctx.fillText(leftText, this.padX + 2 * this.stepX, riverY);
    ctx.fillText(rightText, this.padX + 6 * this.stepX, riverY);
    ctx.restore();

    // 7. 上一步落子轨迹高亮
    if (opts.lastMove) {
      this.drawLastMove(opts.lastMove, perspective);
    }

    // 8. 绘制棋子（明子 / 暗子）
    for (const piece of opts.pieces) {
      const isCheckedGeneral =
        Boolean(opts.isCheck) &&
        !piece.is_hidden &&
        piece.type === PieceType.GENERAL &&
        piece.side === opts.checkedSide;
      this.drawPiece(piece, perspective, isCheckedGeneral);
    }

    // 9. 当前选中框高亮
    if (opts.selected) {
      this.drawSelectionBrackets(opts.selected, perspective);
    }
  }

  private drawPalaceDiagonals(topRow: number): void {
    const ctx = this.ctx;
    const x1 = this.padX + 3 * this.stepX;
    const x2 = this.padX + 5 * this.stepX;
    const y1 = this.padY + topRow * this.stepY;
    const y2 = this.padY + (topRow + 2) * this.stepY;

    ctx.beginPath();
    ctx.moveTo(x1, y1);
    ctx.lineTo(x2, y2);
    ctx.moveTo(x2, y1);
    ctx.lineTo(x1, y2);
    ctx.stroke();
  }

  private drawStarMark(row: number, col: number): void {
    const ctx = this.ctx;
    const x = this.padX + col * this.stepX;
    const y = this.padY + row * this.stepY;
    const g = 4;
    const l = 8;

    const corners: Array<[number, number]> = [];
    if (col > 0) corners.push([-1, -1], [-1, 1]);
    if (col < 8) corners.push([1, -1], [1, 1]);

    ctx.save();
    ctx.strokeStyle = '#5c3a21';
    ctx.lineWidth = 1.2;
    for (const [dx, dy] of corners) {
      ctx.beginPath();
      ctx.moveTo(x + dx * g, y + dy * (g + l));
      ctx.lineTo(x + dx * g, y + dy * g);
      ctx.lineTo(x + dx * (g + l), y + dy * g);
      ctx.stroke();
    }
    ctx.restore();
  }

  private drawLastMove(move: Move, perspective: SideValue): void {
    const ctx = this.ctx;
    const fromPt = this.toDisplayCoords(move.from, perspective);
    const toPt = this.toDisplayCoords(move.to, perspective);
    const r = Math.min(this.stepX, this.stepY) * 0.44;

    ctx.save();
    // 起点虚线轨迹圈
    ctx.strokeStyle = 'rgba(37, 99, 235, 0.78)';
    ctx.lineWidth = 2.5;
    ctx.setLineDash([5, 4]);
    ctx.beginPath();
    ctx.arc(fromPt.x, fromPt.y, r * 0.72, 0, Math.PI * 2);
    ctx.stroke();

    // 起点到终点连线
    ctx.strokeStyle = 'rgba(37, 99, 235, 0.35)';
    ctx.lineWidth = 2;
    ctx.beginPath();
    ctx.moveTo(fromPt.x, fromPt.y);
    ctx.lineTo(toPt.x, toPt.y);
    ctx.stroke();

    // 落点实线光环
    ctx.setLineDash([]);
    ctx.fillStyle = 'rgba(37, 99, 235, 0.18)';
    ctx.beginPath();
    ctx.arc(toPt.x, toPt.y, r, 0, Math.PI * 2);
    ctx.fill();
    ctx.restore();
  }

  private drawPiece(piece: VisiblePiece, perspective: SideValue, isCheckedGeneral: boolean): void {
    const ctx = this.ctx;
    const { x, y } = this.toDisplayCoords({ row: piece.row, col: piece.col }, perspective);
    const radius = Math.min(this.stepX, this.stepY) * 0.43;

    ctx.save();
    // 棋子阴影
    ctx.shadowColor = 'rgba(0, 0, 0, 0.32)';
    ctx.shadowBlur = 5;
    ctx.shadowOffsetX = 1.5;
    ctx.shadowOffsetY = 2.5;

    if (piece.is_hidden) {
      // 揭棋暗子：红黑两色背面区分，中央印金色「暗」字，绝无身份泄露
      const isRed = piece.side === Side.RED;
      const grad = ctx.createRadialGradient(x - 5, y - 5, 3, x, y, radius);
      if (isRed) {
        grad.addColorStop(0, '#b83227');
        grad.addColorStop(1, '#7a1c14');
      } else {
        grad.addColorStop(0, '#3a424e');
        grad.addColorStop(1, '#1a2028');
      }
      ctx.fillStyle = grad;
      ctx.beginPath();
      ctx.arc(x, y, radius, 0, Math.PI * 2);
      ctx.fill();

      ctx.shadowColor = 'transparent';
      ctx.strokeStyle = isRed ? '#f2c17d' : '#c2cbd6';
      ctx.lineWidth = 2;
      ctx.beginPath();
      ctx.arc(x, y, radius - 3.5, 0, Math.PI * 2);
      ctx.stroke();

      ctx.fillStyle = isRed ? '#fde6ba' : '#e5ebf2';
      ctx.font = 'bold 21px "KaiTi", "STKaiti", serif';
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.fillText('暗', x, y + 1);
    } else {
      const isRed = piece.side === Side.RED;
      const grad = ctx.createRadialGradient(x - 6, y - 6, 3, x, y, radius);
      grad.addColorStop(0, '#fffaf0');
      grad.addColorStop(1, '#edd8b0');
      ctx.fillStyle = grad;
      ctx.beginPath();
      ctx.arc(x, y, radius, 0, Math.PI * 2);
      ctx.fill();

      ctx.shadowColor = 'transparent';
      ctx.strokeStyle = isCheckedGeneral ? '#ef4444' : isRed ? '#b91c1c' : '#1f2937';
      ctx.lineWidth = isCheckedGeneral ? 3.2 : 2.2;
      ctx.beginPath();
      ctx.arc(x, y, radius - 1, 0, Math.PI * 2);
      ctx.stroke();

      ctx.strokeStyle = isRed ? 'rgba(185, 28, 28, 0.45)' : 'rgba(31, 41, 55, 0.45)';
      ctx.lineWidth = 1;
      ctx.beginPath();
      ctx.arc(x, y, radius - 4.5, 0, Math.PI * 2);
      ctx.stroke();

      ctx.fillStyle = isRed ? '#b91c1c' : '#111827';
      ctx.font = 'bold 23px "KaiTi", "STKaiti", "SimSun", serif';
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.fillText(pieceLabel(piece.side, piece.type, false), x, y + 1);
    }
    ctx.restore();
  }

  private drawSelectionBrackets(pos: Position, perspective: SideValue): void {
    const ctx = this.ctx;
    const { x, y } = this.toDisplayCoords(pos, perspective);
    const half = Math.min(this.stepX, this.stepY) * 0.46;
    const arm = 9;

    ctx.save();
    ctx.strokeStyle = '#d97706';
    ctx.lineWidth = 3;
    const corners: Array<[number, number]> = [
      [-1, -1],
      [1, -1],
      [-1, 1],
      [1, 1],
    ];
    for (const [dx, dy] of corners) {
      ctx.beginPath();
      ctx.moveTo(x + dx * half, y + dy * (half - arm));
      ctx.lineTo(x + dx * half, y + dy * half);
      ctx.lineTo(x + dx * (half - arm), y + dy * half);
      ctx.stroke();
    }
    ctx.restore();
  }
}
