import { CmdId, type WsEnvelope } from '../game/types';

const HEARTBEAT_INTERVAL_MS = 15_000;
const BASE_RECONNECT_DELAY_MS = 1_000;
const MAX_RECONNECT_DELAY_MS = 10_000;

/** Lifecycle state of the gateway WebSocket connection. */
export type ConnectionStatus =
  | 'disconnected'
  | 'connecting'
  | 'connected'
  | 'kicked';

/** Event handlers supplied by callers of {@link WsClient}. */
export interface WsClientCallbacks {
  onStatusChange: (status: ConnectionStatus, detail?: string) => void;
  onEnvelope: (env: WsEnvelope) => void;
}

/**
 * WebSocket JSON envelope client with periodic heartbeats, exponential backoff
 * reconnect, and automatic reconnect suppression on duplicate-login kick-out.
 */
export class WsClient {
  private ws: WebSocket | null = null;
  private heartbeatTimer: number | null = null;
  private reconnectTimer: number | null = null;
  private seq = 0;
  private url = '';
  private shouldReconnect = false;
  private reconnectAttempt = 0;

  constructor(private readonly callbacks: WsClientCallbacks) {}

  connect(url: string): void {
    this.url = url;
    this.shouldReconnect = true;
    this.reconnectAttempt = 0;
    this.openSocket();
  }

  disconnect(reasonStatus: ConnectionStatus = 'disconnected', detail?: string): void {
    this.shouldReconnect = false;
    this.clearTimers();
    if (this.ws) {
      const sock = this.ws;
      this.ws = null;
      sock.onclose = null;
      sock.onerror = null;
      sock.onmessage = null;
      sock.close();
    }
    this.callbacks.onStatusChange(reasonStatus, detail);
  }

  isOpen(): boolean {
    return this.ws !== null && this.ws.readyState === WebSocket.OPEN;
  }

  send<T>(cmd: number, payload?: T): number {
    const nextSeq = ++this.seq;
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) {
      return 0;
    }
    const env: WsEnvelope<T> = {
      cmd,
      seq: nextSeq,
      timestamp_ms: Date.now(),
      code: 0,
      payload,
    };
    this.ws.send(JSON.stringify(env));
    return nextSeq;
  }

  private openSocket(): void {
    this.clearTimers();
    this.callbacks.onStatusChange('connecting', `正在连接 ${this.url}`);

    const sock = new WebSocket(this.url);
    this.ws = sock;

    sock.onopen = () => {
      if (this.ws !== sock) return;
      this.reconnectAttempt = 0;
      this.callbacks.onStatusChange('connected', `已连接 ${this.url}`);
      this.heartbeatTimer = window.setInterval(() => {
        this.send(CmdId.HEARTBEAT_REQ, {});
      }, HEARTBEAT_INTERVAL_MS);
    };

    sock.onmessage = (ev: MessageEvent) => {
      if (typeof ev.data !== 'string') return;
      try {
        const env = JSON.parse(ev.data) as WsEnvelope;
        if (env.cmd === CmdId.KICK_OUT_NOTIFY) {
          this.disconnect('kicked', env.message || '账号在其他设备登录，已被强制下线');
        }
        this.callbacks.onEnvelope(env);
      } catch {
        // 忽略非法帧
      }
    };

    sock.onerror = () => {
      // onclose 会随后触发重连逻辑
    };

    sock.onclose = () => {
      if (this.ws !== sock) return;
      this.ws = null;
      this.clearTimers();
      if (!this.shouldReconnect) {
        this.callbacks.onStatusChange('disconnected', '连接已断开');
        return;
      }
      const delayMs = Math.min(
        MAX_RECONNECT_DELAY_MS,
        BASE_RECONNECT_DELAY_MS * Math.pow(2, this.reconnectAttempt),
      );
      this.reconnectAttempt++;
      this.callbacks.onStatusChange('disconnected', `连接断开，${Math.round(delayMs / 1000)}s 后自动重连...`);
      this.reconnectTimer = window.setTimeout(() => {
        if (this.shouldReconnect) {
          this.openSocket();
        }
      }, delayMs);
    };
  }

  private clearTimers(): void {
    if (this.heartbeatTimer !== null) {
      window.clearInterval(this.heartbeatTimer);
      this.heartbeatTimer = null;
    }
    if (this.reconnectTimer !== null) {
      window.clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
  }
}
