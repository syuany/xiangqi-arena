// WebSocket 二进制帧客户端骨架：后续接入 Protobuf Envelope 编解码、心跳保活与断线自动重连。
export class WsClient {
  private ws: WebSocket | null = null;
  private heartbeatTimer: number | null = null;

  constructor(private readonly url: string) {}

  connect(onBinaryFrame: (data: ArrayBuffer) => void): void {
    this.ws = new WebSocket(this.url);
    this.ws.binaryType = 'arraybuffer';

    this.ws.onopen = () => {
      // TODO: 发送 LoginReq 并开启 15s HeartbeatReq 定时任务
    };

    this.ws.onmessage = (ev: MessageEvent) => {
      if (ev.data instanceof ArrayBuffer) {
        onBinaryFrame(ev.data);
      }
    };

    this.ws.onclose = () => {
      if (this.heartbeatTimer !== null) {
        window.clearInterval(this.heartbeatTimer);
        this.heartbeatTimer = null;
      }
      // TODO: 指数退避自动重连并触发 RoomSnapshot 恢复
    };
  }

  sendBinary(bytes: Uint8Array): void {
    if (this.ws && this.ws.readyState === WebSocket.OPEN) {
      this.ws.send(bytes);
    }
  }
}
