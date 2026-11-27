<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { BoardRenderer } from './game/boardRenderer';
import {
  CmdId,
  type GameOverNotify,
  type LoginResp,
  type Move,
  type MoveBroadcast,
  type Position,
  type RoomSnapshot,
  RoomState,
  Side,
  type SideValue,
  type WsEnvelope,
  gameOverReasonLabel,
  pieceLabel,
} from './game/types';
import { type ConnectionStatus, WsClient } from './net/wsClient';

const defaultWsUrl =
  typeof window !== 'undefined'
    ? `ws://${window.location.hostname || 'localhost'}:8080/ws`
    : 'ws://localhost:8080/ws';

const canvasRef = ref<HTMLCanvasElement | null>(null);
let renderer: BoardRenderer | null = null;

const wsUrl = ref(defaultWsUrl);
const connStatus = ref<ConnectionStatus>('disconnected');
const statusDetail = ref('未连接 Gateway');

const nicknameInput = ref('');
const loggedIn = ref(false);
const myUid = ref<number>(0);
const myNickname = ref<string>('');

const createRoomIdInput = ref('');
const joinRoomIdInput = ref('');

const snapshot = ref<RoomSnapshot | null>(null);
const selectedPos = ref<Position | null>(null);
const lastMove = ref<Move | null>(null);
const isCheck = ref(false);
const manualFlip = ref(false);
const logs = ref<string[]>([]);

// 本地展示倒计时（每秒递减，收到服务端快照/广播立即校准）
const redStepLeftMs = ref(30000);
const redTotalLeftMs = ref(600000);
const blackStepLeftMs = ref(30000);
const blackTotalLeftMs = ref(600000);
let clockTimer: number | null = null;

function appendLog(msg: string): void {
  const ts = new Date().toLocaleTimeString();
  logs.value = [`[${ts}] ${msg}`, ...logs.value].slice(0, 30);
}

const mySide = computed<SideValue>(() => {
  if (!snapshot.value || !myUid.value) return Side.NONE;
  if (snapshot.value.red_player.uid === myUid.value) return Side.RED;
  if (snapshot.value.black_player.uid === myUid.value) return Side.BLACK;
  return Side.NONE;
});

const perspective = computed<SideValue>(() => {
  const base = mySide.value === Side.BLACK ? Side.BLACK : Side.RED;
  if (!manualFlip.value) return base;
  return base === Side.RED ? Side.BLACK : Side.RED;
});

const isMyTurn = computed(() => {
  if (!snapshot.value) return false;
  return (
    snapshot.value.state === RoomState.PLAYING &&
    mySide.value !== Side.NONE &&
    snapshot.value.current_turn === mySide.value
  );
});

const roomStatusText = computed(() => {
  if (!snapshot.value) return '尚未加入房间';
  if (snapshot.value.state === RoomState.WAITING) return '等待对手加入...';
  if (snapshot.value.state === RoomState.FINISHED) {
    const winText =
      snapshot.value.winner === Side.RED
        ? '红方胜'
        : snapshot.value.winner === Side.BLACK
          ? '黑方胜'
          : '和棋';
    return `对局结束：${winText}（${gameOverReasonLabel(snapshot.value.game_over_reason)}）`;
  }
  const turnText = snapshot.value.current_turn === Side.RED ? '红方走子' : '黑方走子';
  return isCheck.value ? `${turnText} · 将军！` : turnText;
});

function formatMs(ms: number): string {
  const clamped = Math.max(0, Math.ceil(ms / 1000));
  const m = Math.floor(clamped / 60);
  const s = clamped % 60;
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
}

function syncClocksFromSnapshot(snap: RoomSnapshot): void {
  redStepLeftMs.value = snap.red_player.step_left_ms;
  redTotalLeftMs.value = snap.red_player.total_left_ms;
  blackStepLeftMs.value = snap.black_player.step_left_ms;
  blackTotalLeftMs.value = snap.black_player.total_left_ms;
}

function redrawBoard(): void {
  if (!renderer) return;
  if (!snapshot.value) {
    renderer.drawEmptyBoard(perspective.value);
    return;
  }
  renderer.render({
    pieces: snapshot.value.pieces,
    selected: selectedPos.value,
    lastMove: lastMove.value,
    perspective: perspective.value,
    isCheck: isCheck.value,
    checkedSide: snapshot.value.current_turn,
  });
}

function handleEnvelope(env: WsEnvelope): void {
  if (env.code !== 0 && env.cmd !== CmdId.KICK_OUT_NOTIFY) {
    appendLog(`提示(${env.code}): ${env.message || '操作失败'}`);
    return;
  }

  switch (env.cmd) {
    case CmdId.LOGIN_RESP: {
      const data = env.payload as LoginResp;
      myUid.value = data.uid;
      myNickname.value = data.nickname;
      loggedIn.value = true;
      sessionStorage.setItem('xiangqi_uid', String(data.uid));
      sessionStorage.setItem('xiangqi_nickname', data.nickname);
      appendLog(`登录成功：${data.nickname} (UID=${data.uid})`);
      if (data.room_id) {
        joinRoomIdInput.value = data.room_id;
        wsClient.send(CmdId.ROOM_SNAPSHOT_REQ, { room_id: data.room_id });
      }
      break;
    }

    case CmdId.ROOM_SNAPSHOT_NOTIFY: {
      const snap = env.payload as RoomSnapshot;
      snapshot.value = snap;
      selectedPos.value = null;
      syncClocksFromSnapshot(snap);
      if (snap.state !== RoomState.PLAYING) {
        isCheck.value = false;
      }
      appendLog(
        `已同步房间 ${snap.room_id} 快照 (v${snap.seq_version}, 状态=${
          snap.state === RoomState.WAITING
            ? '等待中'
            : snap.state === RoomState.PLAYING
              ? '对局中'
              : '已结束'
        })`,
      );
      redrawBoard();
      break;
    }

    case CmdId.MOVE_BROADCAST: {
      const bc = env.payload as MoveBroadcast;
      snapshot.value = bc.snapshot;
      lastMove.value = bc.move;
      selectedPos.value = null;
      isCheck.value = bc.is_check;
      syncClocksFromSnapshot(bc.snapshot);

      const actorSide =
        bc.actor_uid === bc.snapshot.red_player.uid ? Side.RED : Side.BLACK;
      const sideName = actorSide === Side.RED ? '红方' : '黑方';
      const parts = [
        `${sideName} (${bc.move.from.row},${bc.move.from.col})→(${bc.move.to.row},${bc.move.to.col})`,
      ];
      if (bc.revealed) {
        parts.push(`翻出【${pieceLabel(actorSide, bc.revealed_piece, false)}】`);
      }
      if (bc.captured) {
        const oppSide = actorSide === Side.RED ? Side.BLACK : Side.RED;
        parts.push(`吃【${pieceLabel(oppSide, bc.captured_piece, bc.captured_piece === 1)}】`);
      }
      if (bc.is_check) {
        parts.push('将军！');
      }
      appendLog(parts.join(' · '));
      redrawBoard();
      break;
    }

    case CmdId.GAME_OVER_NOTIFY: {
      const over = env.payload as GameOverNotify;
      isCheck.value = false;
      if (snapshot.value && snapshot.value.room_id === over.room_id) {
        snapshot.value = {
          ...snapshot.value,
          state: RoomState.FINISHED,
          winner: over.winner,
          game_over_reason: over.reason,
        };
      }
      const winText =
        over.winner === Side.RED ? '红方获胜' : over.winner === Side.BLACK ? '黑方获胜' : '和棋';
      appendLog(`终局：${winText}（${gameOverReasonLabel(over.reason)}）`);
      redrawBoard();
      break;
    }

    case CmdId.KICK_OUT_NOTIFY: {
      loggedIn.value = false;
      appendLog(`强制下线：${env.message || '账号在其他地方登录'}`);
      break;
    }
  }
}

const wsClient = new WsClient({
  onStatusChange(status, detail) {
    connStatus.value = status;
    statusDetail.value = detail || status;
    // 断线自动重连成功后自动使用原 UID 重新登录并拉取最新快照
    if (status === 'connected' && myNickname.value) {
      wsClient.send(CmdId.LOGIN_REQ, {
        uid: myUid.value || undefined,
        nickname: myNickname.value,
      });
    }
  },
  onEnvelope: handleEnvelope,
});

function handleLogin(): void {
  const nick = nicknameInput.value.trim() || `棋友${Math.floor(1000 + Math.random() * 9000)}`;
  myNickname.value = nick;
  if (!wsClient.isOpen()) {
    wsClient.connect(wsUrl.value.trim());
    return;
  }
  wsClient.send(CmdId.LOGIN_REQ, {
    uid: myUid.value || undefined,
    nickname: nick,
  });
}

function handleCreateRoom(): void {
  if (!loggedIn.value) return;
  lastMove.value = null;
  isCheck.value = false;
  wsClient.send(CmdId.ROOM_CREATE_REQ, {
    room_id: createRoomIdInput.value.trim() || undefined,
    mode: 1,
  });
}

function handleJoinRoom(): void {
  if (!loggedIn.value) return;
  const rid = joinRoomIdInput.value.trim();
  if (!rid) {
    appendLog('请先输入房间号');
    return;
  }
  lastMove.value = null;
  isCheck.value = false;
  wsClient.send(CmdId.ROOM_JOIN_REQ, { room_id: rid });
}

function handlePullSnapshot(): void {
  if (!snapshot.value) return;
  wsClient.send(CmdId.ROOM_SNAPSHOT_REQ, { room_id: snapshot.value.room_id });
}

function handleResign(): void {
  if (!snapshot.value || snapshot.value.state !== RoomState.PLAYING) return;
  wsClient.send(CmdId.RESIGN_REQ, { room_id: snapshot.value.room_id });
}

function handleBoardClick(ev: MouseEvent): void {
  if (!renderer || !snapshot.value) return;
  if (snapshot.value.state !== RoomState.PLAYING) return;
  if (!isMyTurn.value) {
    appendLog('当前尚未轮到您走子');
    return;
  }

  const pos = renderer.hitTest(ev.clientX, ev.clientY, perspective.value);
  if (!pos) return;

  const clickedPiece = snapshot.value.pieces.find(
    (p) => p.row === pos.row && p.col === pos.col,
  );

  // 点击己方棋子 -> 选中或切换选中
  if (clickedPiece && clickedPiece.side === mySide.value) {
    selectedPos.value = pos;
    redrawBoard();
    return;
  }

  // 已选中己方棋子且点击空位或敌方棋子 -> 向 C++ 权威引擎提交落子
  if (selectedPos.value) {
    wsClient.send(CmdId.MOVE_REQ, {
      room_id: snapshot.value.room_id,
      from: selectedPos.value,
      to: pos,
    });
  }
}

watch([perspective], () => {
  redrawBoard();
});

onMounted(() => {
  const savedUid = Number(sessionStorage.getItem('xiangqi_uid') || '0');
  const savedNick = sessionStorage.getItem('xiangqi_nickname') || '';
  if (savedUid > 0) myUid.value = savedUid;
  if (savedNick) nicknameInput.value = savedNick;

  if (canvasRef.value) {
    renderer = new BoardRenderer(canvasRef.value);
    renderer.drawEmptyBoard(Side.RED);
  }

  clockTimer = window.setInterval(() => {
    if (!snapshot.value || snapshot.value.state !== RoomState.PLAYING) return;
    if (snapshot.value.current_turn === Side.RED) {
      redStepLeftMs.value = Math.max(0, redStepLeftMs.value - 1000);
      redTotalLeftMs.value = Math.max(0, redTotalLeftMs.value - 1000);
    } else if (snapshot.value.current_turn === Side.BLACK) {
      blackStepLeftMs.value = Math.max(0, blackStepLeftMs.value - 1000);
      blackTotalLeftMs.value = Math.max(0, blackTotalLeftMs.value - 1000);
    }
  }, 1000);
});

onBeforeUnmount(() => {
  if (clockTimer !== null) {
    window.clearInterval(clockTimer);
  }
  wsClient.disconnect();
});
</script>

<template>
  <main class="arena-shell">
    <header class="top-bar">
      <div>
        <h1>Xiangqi Arena · 揭棋实时对战</h1>
        <p class="subtitle">C++20 权威引擎防透视 · Go WebSocket Gateway · H5 Canvas</p>
      </div>
      <div class="status-pill" :data-status="connStatus">
        <span class="dot" />
        <span>{{ statusDetail }}</span>
      </div>
    </header>

    <section class="control-bar">
      <div class="control-group">
        <input v-model="wsUrl" class="input url-input" placeholder="ws://localhost:8080/ws" />
        <input
          v-model="nicknameInput"
          class="input"
          placeholder="输入昵称"
          @keyup.enter="handleLogin"
        />
        <button class="btn primary" @click="handleLogin">
          {{ loggedIn ? `已登录: ${myNickname} (#${myUid})` : '连接并登录' }}
        </button>
      </div>

      <div v-if="loggedIn" class="control-group">
        <input
          v-model="createRoomIdInput"
          class="input room-input"
          placeholder="房间号(可留空自动生成)"
        />
        <button class="btn accent" @click="handleCreateRoom">创建房间 (执红)</button>
        <input
          v-model="joinRoomIdInput"
          class="input room-input"
          placeholder="输入房间号加入"
          @keyup.enter="handleJoinRoom"
        />
        <button class="btn" @click="handleJoinRoom">加入房间 (执黑)</button>
      </div>
    </section>

    <section class="arena-grid">
      <div class="board-stage">
        <canvas ref="canvasRef" width="540" height="600" @click="handleBoardClick" />
      </div>

      <aside class="side-panel">
        <div class="card">
          <div class="card-title">对局状态</div>
          <div class="room-meta">
            <span>房间号：<strong>{{ snapshot?.room_id || '-' }}</strong></span>
            <span>步数：<strong>{{ snapshot?.move_count ?? 0 }}</strong></span>
            <span>
              我方：
              <strong>
                {{ mySide === Side.RED ? '红方' : mySide === Side.BLACK ? '黑方' : '观战/未入座' }}
              </strong>
            </span>
          </div>
          <div class="turn-banner" :class="{ check: isCheck, active: isMyTurn }">
            {{ roomStatusText }}
          </div>
        </div>

        <div class="card players-card">
          <div class="player-row red">
            <div>
              <strong>红方 · {{ snapshot?.red_player.nickname || '等待入座' }}</strong>
              <span class="online-tag" :class="{ off: snapshot && !snapshot.red_player.online }">
                {{ !snapshot ? '-' : snapshot.red_player.online ? '在线' : '掉线中' }}
              </span>
            </div>
            <div class="clock">
              步时 {{ formatMs(redStepLeftMs) }} / 局时 {{ formatMs(redTotalLeftMs) }}
            </div>
          </div>

          <div class="player-row black">
            <div>
              <strong>黑方 · {{ snapshot?.black_player.nickname || '等待对手' }}</strong>
              <span class="online-tag" :class="{ off: snapshot && snapshot.black_player.uid !== 0 && !snapshot.black_player.online }">
                {{ !snapshot || snapshot.black_player.uid === 0 ? '空位' : snapshot.black_player.online ? '在线' : '掉线中' }}
              </span>
            </div>
            <div class="clock">
              步时 {{ formatMs(blackStepLeftMs) }} / 局时 {{ formatMs(blackTotalLeftMs) }}
            </div>
          </div>
        </div>

        <div class="card">
          <div class="card-title">吃子池（未翻暗子以「暗」脱敏）</div>
          <div class="captured-row">
            <span class="cap-label red-text">红方吃子：</span>
            <span v-if="!snapshot?.red_captured.length" class="muted">暂无</span>
            <span
              v-for="(t, idx) in snapshot?.red_captured || []"
              :key="`rc-${idx}`"
              class="cap-chip black-chip"
            >
              {{ pieceLabel(Side.BLACK, t, t === 1) }}
            </span>
          </div>
          <div class="captured-row">
            <span class="cap-label black-text">黑方吃子：</span>
            <span v-if="!snapshot?.black_captured.length" class="muted">暂无</span>
            <span
              v-for="(t, idx) in snapshot?.black_captured || []"
              :key="`bc-${idx}`"
              class="cap-chip red-chip"
            >
              {{ pieceLabel(Side.RED, t, t === 1) }}
            </span>
          </div>
        </div>

        <div class="card actions-row">
          <button
            class="btn danger"
            :disabled="!snapshot || snapshot.state !== RoomState.PLAYING"
            @click="handleResign"
          >
            认输
          </button>
          <button class="btn" :disabled="!snapshot" @click="handlePullSnapshot">
            拉取快照
          </button>
          <button class="btn" @click="manualFlip = !manualFlip">翻转视角</button>
        </div>

        <div class="card log-card">
          <div class="card-title">对局动态</div>
          <ul class="log-list">
            <li v-if="!logs.length" class="muted">连接 Gateway 并创建/加入房间即可开局。</li>
            <li v-for="(line, i) in logs" :key="i">{{ line }}</li>
          </ul>
        </div>
      </aside>
    </section>
  </main>
</template>

<style scoped>
.arena-shell {
  font-family: system-ui, -apple-system, 'PingFang SC', 'Microsoft YaHei', sans-serif;
  max-width: 1080px;
  margin: 0 auto;
  padding: 20px;
  color: #1f2937;
}
.top-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 14px;
}
.top-bar h1 {
  margin: 0;
  font-size: 22px;
}
.subtitle {
  margin: 4px 0 0;
  font-size: 13px;
  color: #6b7280;
}
.status-pill {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 6px 12px;
  border-radius: 999px;
  font-size: 13px;
  background: #f3f4f6;
}
.status-pill .dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #9ca3af;
}
.status-pill[data-status='connected'] .dot {
  background: #16a34a;
}
.status-pill[data-status='connecting'] .dot {
  background: #d97706;
}
.status-pill[data-status='kicked'] .dot {
  background: #dc2626;
}
.control-bar {
  display: flex;
  flex-direction: column;
  gap: 10px;
  background: #f9fafb;
  border: 1px solid #e5e7eb;
  border-radius: 10px;
  padding: 12px;
  margin-bottom: 16px;
}
.control-group {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}
.input {
  padding: 7px 10px;
  border: 1px solid #d1d5db;
  border-radius: 6px;
  font-size: 14px;
}
.url-input {
  width: 240px;
}
.room-input {
  width: 175px;
}
.btn {
  padding: 7px 14px;
  border-radius: 6px;
  border: 1px solid #d1d5db;
  background: #ffffff;
  cursor: pointer;
  font-size: 14px;
}
.btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
.btn.primary {
  background: #2563eb;
  border-color: #2563eb;
  color: #fff;
}
.btn.accent {
  background: #b91c1c;
  border-color: #b91c1c;
  color: #fff;
}
.btn.danger {
  background: #dc2626;
  border-color: #dc2626;
  color: #fff;
}
.arena-grid {
  display: flex;
  flex-wrap: wrap;
  gap: 20px;
  align-items: flex-start;
}
.board-stage canvas {
  display: block;
  border: 2px solid #5c3a21;
  border-radius: 8px;
  cursor: pointer;
  box-shadow: 0 8px 24px rgba(92, 58, 33, 0.18);
}
.side-panel {
  flex: 1;
  min-width: 300px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.card {
  background: #ffffff;
  border: 1px solid #e5e7eb;
  border-radius: 10px;
  padding: 12px 14px;
}
.card-title {
  font-weight: 600;
  font-size: 14px;
  margin-bottom: 8px;
  color: #374151;
}
.room-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  font-size: 13px;
  margin-bottom: 8px;
}
.turn-banner {
  padding: 8px 10px;
  border-radius: 6px;
  background: #f3f4f6;
  font-weight: 600;
  text-align: center;
}
.turn-banner.active {
  background: #dbeafe;
  color: #1e40af;
}
.turn-banner.check {
  background: #fee2e2;
  color: #b91c1c;
}
.players-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.player-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 8px 10px;
  border-radius: 6px;
  font-size: 13px;
}
.player-row.red {
  background: #fef2f2;
  border-left: 4px solid #b91c1c;
}
.player-row.black {
  background: #f3f4f6;
  border-left: 4px solid #1f2937;
}
.online-tag {
  margin-left: 8px;
  font-size: 12px;
  color: #15803d;
}
.online-tag.off {
  color: #dc2626;
}
.clock {
  font-variant-numeric: tabular-nums;
  font-weight: 600;
}
.captured-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  margin-bottom: 6px;
  font-size: 13px;
}
.cap-chip {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  border-radius: 50%;
  font-size: 13px;
  font-weight: 700;
}
.red-chip {
  background: #fef2f2;
  border: 1px solid #b91c1c;
  color: #b91c1c;
}
.black-chip {
  background: #f3f4f6;
  border: 1px solid #1f2937;
  color: #1f2937;
}
.red-text {
  color: #b91c1c;
  font-weight: 600;
}
.black-text {
  color: #1f2937;
  font-weight: 600;
}
.actions-row {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.log-list {
  list-style: none;
  margin: 0;
  padding: 0;
  max-height: 180px;
  overflow-y: auto;
  font-size: 12px;
  line-height: 1.6;
}
.muted {
  color: #9ca3af;
}
</style>
