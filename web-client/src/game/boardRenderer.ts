// HTML5 Canvas 棋盘与皮肤渲染器骨架（后续支持按 SkinLoadout 切换棋盘纹理与棋子样式）
export class BoardRenderer {
  private ctx: CanvasRenderingContext2D;

  constructor(private readonly canvas: HTMLCanvasElement) {
    const context = canvas.getContext('2d');
    if (!context) {
      throw new Error('Failed to acquire 2D canvas context');
    }
    this.ctx = context;
  }

  drawEmptyBoard(): void {
    const { width, height } = this.canvas;
    const padX = 45;
    const padY = 45;
    const stepX = (width - padX * 2) / 8;
    const stepY = (height - padY * 2) / 9;

    this.ctx.clearRect(0, 0, width, height);
    this.ctx.strokeStyle = '#4a2e16';
    this.ctx.lineWidth = 1.5;

    // 10 条横线
    for (let r = 0; r < 10; r++) {
      const y = padY + r * stepY;
      this.ctx.beginPath();
      this.ctx.moveTo(padX, y);
      this.ctx.lineTo(width - padX, y);
      this.ctx.stroke();
    }

    // 9 条竖线（楚河汉界断开中间 7 条）
    for (let c = 0; c < 9; c++) {
      const x = padX + c * stepX;
      this.ctx.beginPath();
      if (c === 0 || c === 8) {
        this.ctx.moveTo(x, padY);
        this.ctx.lineTo(x, height - padY);
      } else {
        this.ctx.moveTo(x, padY);
        this.ctx.lineTo(x, padY + 4 * stepY);
        this.ctx.moveTo(x, padY + 5 * stepY);
        this.ctx.lineTo(x, height - padY);
      }
      this.ctx.stroke();
    }

    // TODO: 绘制九宫斜线、楚河汉界文字、暗子/明子渲染与落子高亮
  }
}
