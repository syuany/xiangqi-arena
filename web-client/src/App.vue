<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import {
  BoardRenderer,
  getSkinPreviewStyle,
  resolveBoardTheme,
  resolvePieceTheme,
} from './game/boardRenderer';
import {
  AiDifficulty,
  type AiDifficultyValue,
  type ChatBroadcast,
  ChatChannel,
  type ChatChannelValue,
  CmdId,
  DEFAULT_BOARD_SKIN_ID,
  DEFAULT_INITIAL_POINTS,
  DEFAULT_PIECE_SKIN_ID,
  ErrorCode,
  GameMode,
  type GameOverNotify,
  type LeaderboardEntry,
  type LeaderboardResp,
  type LoginResp,
  type MatchCancelResp,
  type MatchFoundNotify,
  type MatchStartResp,
  MatchType,
  type Move,
  type MoveBroadcast,
  PieceType,
  type Position,
  type RoomSnapshot,
  RoomState,
  type ShopBuyResp,
  type ShopListResp,
  Side,
  type SideValue,
  SkinCategory,
  type SkinCategoryValue,
  type SkinEquipResp,
  type SkinItem,
  type SkinLoadout,
  type WsEnvelope,
  gameOverReasonLabel,
  pieceLabel,
} from './game/types';
import { type ConnectionStatus, WsClient } from './net/wsClient';

const STORAGE_JWT_KEY = 'xiangqi_jwt_token';
const STORAGE_NICKNAME_KEY = 'xiangqi_nickname';

const DEFAULT_STEP_TIME_MS = 30_000;
const DEFAULT_TOTAL_TIME_MS = 600_000;
const DEFAULT_ELO = 1200;
const DEFAULT_MATCH_ESTIMATED_SEC = 8;
const SECONDS_PER_MINUTE = 60;
const CLOCK_TICK_MS = 1_000;
const MAX_LOG_ENTRIES = 40;
const MAX_CHAT_HISTORY = 80;
const LEADERBOARD_TOP_N = 20;
const MATCH_TIER_ONE_SEC = 5;
const MATCH_TIER_TWO_SEC = 10;
const MATCH_TIER_ONE_RADIUS = 50;
const MATCH_TIER_TWO_RADIUS = 150;
const MATCH_TIER_MAX_RADIUS = 300;
const RANDOM_NICK_MIN = 1000;
const RANDOM_NICK_SPAN = 9000;

const defaultWsUrl = (() => {
  if (typeof window === 'undefined') {
    return 'ws://localhost:8080/ws';
  }
  const proto = window.location.protocol === 'https:' ? 'wss' : 'ws';
  if (window.location.port === '5173') {
    return `${proto}://${window.location.hostname || 'localhost'}:8080/ws`;
  }
  return `${proto}://${window.location.host}/ws`;
})();

const canvasRef = ref<HTMLCanvasElement | null>(null);
let renderer: BoardRenderer | null = null;

const wsUrl = ref(defaultWsUrl);
const connStatus = ref<ConnectionStatus>('disconnected');
const statusDetail = ref('未连接 Gateway');

const nicknameInput = ref('');
const loggedIn = ref(false);
const myUid = ref<number>(0);
const myNickname = ref<string>('');
const myToken = ref<string>('');
const myElo = ref<number>(DEFAULT_ELO);
const myRankTitle = ref<string>('业余 3-3');
const myWins = ref<number>(0);
const myLosses = ref<number>(0);
const myPoints = ref<number>(DEFAULT_INITIAL_POINTS);
const mySkins = ref<SkinLoadout>({
  board_skin_id: DEFAULT_BOARD_SKIN_ID,
  piece_skin_id: DEFAULT_PIECE_SKIN_ID,
});

const selectedAiDifficulty = ref<AiDifficultyValue>(AiDifficulty.MEDIUM);
const shopOpen = ref(false);
const shopCategory = ref<SkinCategoryValue>(SkinCategory.UNSPECIFIED);
const shopItems = ref<SkinItem[]>([]);
const pendingOrderNos = ref<Record<number, string>>({});

const isMatching = ref(false);
const matchElapsedSec = ref(0);
const matchEstimatedSec = ref(DEFAULT_MATCH_ESTIMATED_SEC);

const createRoomIdInput = ref('');
const joinRoomIdInput = ref('');

const snapshot = ref<RoomSnapshot | null>(null);
const selectedPos = ref<Position | null>(null);
const lastMove = ref<Move | null>(null);
const isCheck = ref(false);
const manualFlip = ref(false);
const lastSettlement = ref<GameOverNotify | null>(null);
const logs = ref<string[]>([]);

const activeChatChannel = ref<ChatChannelValue>(ChatChannel.WORLD);
const chatInput = ref('');
const worldMessages = ref<ChatBroadcast[]>([]);
const roomMessages = ref<ChatBroadcast[]>([]);

const leaderboardEntries = ref<LeaderboardEntry[]>([]);
const selfRank = ref<number>(0);

// 本地展示倒计时（每秒递减，收到服务端快照/广播立即校准）
const redStepLeftMs = ref(DEFAULT_STEP_TIME_MS);
const redTotalLeftMs = ref(DEFAULT_TOTAL_TIME_MS);
const blackStepLeftMs = ref(DEFAULT_STEP_TIME_MS);
const blackTotalLeftMs = ref(DEFAULT_TOTAL_TIME_MS);
let clockTimer: number | null = null;
let matchTimer: number | null = null;

function appendLog(msg: string): void {
  const ts = new Date().toLocaleTimeString();
  logs.value = [`[${ts}] ${msg}`, ...logs.value].slice(0, MAX_LOG_ENTRIES);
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

const hasActiveRoom = computed(
  () => snapshot.value !== null && snapshot.value.state !== RoomState.FINISHED,
);

const matchRadiusHint = computed(() => {
  if (matchElapsedSec.value < MATCH_TIER_ONE_SEC) {
    return `±${MATCH_TIER_ONE_RADIUS} ELO`;
  }
  if (matchElapsedSec.value < MATCH_TIER_TWO_SEC) {
    return `±${MATCH_TIER_TWO_RADIUS} ELO`;
  }
  return `±${MATCH_TIER_MAX_RADIUS} ELO`;
});

const visibleChatMessages = computed<ChatBroadcast[]>(() =>
  activeChatChannel.value === ChatChannel.ROOM
    ? roomMessages.value
    : worldMessages.value,
);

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

const visibleShopItems = computed<SkinItem[]>(() => {
  if (shopCategory.value === SkinCategory.UNSPECIFIED) {
    return shopItems.value;
  }
  return shopItems.value.filter((item) => item.category === shopCategory.value);
});

const activeBoardSkinId = computed<number>(() => {
  if (snapshot.value) {
    if (mySide.value === Side.RED && snapshot.value.red_player.skins?.board_skin_id) {
      return snapshot.value.red_player.skins.board_skin_id;
    }
    if (mySide.value === Side.BLACK && snapshot.value.black_player.skins?.board_skin_id) {
      return snapshot.value.black_player.skins.board_skin_id;
    }
  }
  return mySkins.value.board_skin_id || DEFAULT_BOARD_SKIN_ID;
});

const redPieceSkinId = computed<number>(() => {
  if (snapshot.value?.red_player.skins?.piece_skin_id) {
    return snapshot.value.red_player.skins.piece_skin_id;
  }
  return mySkins.value.piece_skin_id || DEFAULT_PIECE_SKIN_ID;
});

const blackPieceSkinId = computed<number>(() => {
  if (snapshot.value?.black_player.skins?.piece_skin_id) {
    return snapshot.value.black_player.skins.piece_skin_id;
  }
  return mySkins.value.piece_skin_id || DEFAULT_PIECE_SKIN_ID;
});

const settlementSummary = computed(() => {
  if (!lastSettlement.value) return '';
  const over = lastSettlement.value;
  const winText =
    over.winner === Side.RED
      ? '红方胜'
      : over.winner === Side.BLACK
        ? '黑方胜'
        : '和棋';
  const reasonText = gameOverReasonLabel(over.reason);
  const redDelta = formatSignedDelta(over.red_elo_delta ?? 0);
  const blackDelta = formatSignedDelta(over.black_elo_delta ?? 0);
  const myReward =
    myUid.value === over.red_uid
      ? over.red_points_reward ?? 0
      : myUid.value === over.black_uid
        ? over.black_points_reward ?? 0
        : 0;
  const rewardPart = myReward > 0 ? ` · 本局奖励 +${myReward} 积分` : '';
  return `${winText}（${reasonText}） · 红方 ELO ${redDelta} / 黑方 ELO ${blackDelta}${rewardPart}`;
});

function formatSignedDelta(delta: number): string {
  return delta >= 0 ? `+${delta}` : `${delta}`;
}

function formatMs(ms: number): string {
  const clamped = Math.max(0, Math.ceil(ms / CLOCK_TICK_MS));
  const minutes = Math.floor(clamped / SECONDS_PER_MINUTE);
  const seconds = clamped % SECONDS_PER_MINUTE;
  return `${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`;
}

function formatTimeMs(tsMs: number): string {
  return new Date(tsMs).toLocaleTimeString();
}

function startMatchTimer(): void {
  stopMatchTimer();
  matchElapsedSec.value = 0;
  matchTimer = window.setInterval(() => {
    matchElapsedSec.value += 1;
  }, CLOCK_TICK_MS);
}

function stopMatchTimer(): void {
  if (matchTimer !== null) {
    window.clearInterval(matchTimer);
    matchTimer = null;
  }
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
    renderer.drawEmptyBoard(perspective.value, activeBoardSkinId.value);
    return;
  }
  renderer.render({
    pieces: snapshot.value.pieces,
    selected: selectedPos.value,
    lastMove: lastMove.value,
    perspective: perspective.value,
    isCheck: isCheck.value,
    checkedSide: snapshot.value.current_turn,
    boardSkinId: activeBoardSkinId.value,
    redPieceSkinId: redPieceSkinId.value,
    blackPieceSkinId: blackPieceSkinId.value,
  });
}

function generateClientOrderNo(skinId: number): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return `ord-${skinId}-${crypto.randomUUID()}`;
  }
  const suffix = Math.floor(Math.random() * 1_000_000_000);
  return `ord-${skinId}-${Date.now()}-${suffix}`;
}

function requestShopList(): void {
  if (!wsClient.isOpen() || !loggedIn.value) return;
  wsClient.send(CmdId.SHOP_LIST_REQ, { category: SkinCategory.UNSPECIFIED });
}

function openShopDrawer(): void {
  if (!loggedIn.value) return;
  shopOpen.value = true;
  requestShopList();
}

function handleBuySkin(skinId: number): void {
  if (!loggedIn.value) return;
  const existingOrder = pendingOrderNos.value[skinId];
  const orderNo = existingOrder || generateClientOrderNo(skinId);
  pendingOrderNos.value = { ...pendingOrderNos.value, [skinId]: orderNo };
  wsClient.send(CmdId.SHOP_BUY_REQ, {
    skin_id: skinId,
    client_order_no: orderNo,
  });
}

function handleEquipSkin(skinId: number): void {
  if (!loggedIn.value) return;
  wsClient.send(CmdId.SKIN_EQUIP_REQ, { skin_id: skinId });
}

function difficultyLabel(diff: AiDifficultyValue): string {
  switch (diff) {
    case AiDifficulty.EASY:
      return '入门';
    case AiDifficulty.MASTER:
      return '大师';
    default:
      return '进阶';
  }
}

function skinLoadoutLabel(skins?: SkinLoadout): string {
  if (!skins) return '';
  const board = resolveBoardTheme(skins.board_skin_id).name;
  const piece = resolvePieceTheme(skins.piece_skin_id).name;
  return `${board} / ${piece}`;
}

function requestLeaderboard(): void {
  if (!wsClient.isOpen()) return;
  wsClient.send(CmdId.LEADERBOARD_REQ, {
    mode: GameMode.JIEQI,
    top_n: LEADERBOARD_TOP_N,
  });
}

function handleEnvelope(env: WsEnvelope): void {
  if (env.code !== ErrorCode.OK && env.cmd !== CmdId.KICK_OUT_NOTIFY) {
    if (env.cmd === CmdId.LOGIN_RESP && env.code === ErrorCode.UNAUTHORIZED) {
      myToken.value = '';
      sessionStorage.removeItem(STORAGE_JWT_KEY);
      loggedIn.value = false;
    }
    if (env.cmd === CmdId.MATCH_START_RESP) {
      isMatching.value = false;
      stopMatchTimer();
    }
    if (env.cmd === CmdId.SHOP_BUY_REQ || env.cmd === CmdId.SHOP_BUY_RESP) {
      pendingOrderNos.value = {};
    }
    appendLog(`提示(${env.code}): ${env.message || '操作失败'}`);
    return;
  }

  switch (env.cmd) {
    case CmdId.LOGIN_RESP: {
      const data = env.payload as LoginResp;
      myUid.value = data.uid;
      myNickname.value = data.nickname;
      myToken.value = data.token;
      myElo.value = data.elo;
      myRankTitle.value = data.rank_title;
      myWins.value = data.wins;
      myLosses.value = data.losses;
      myPoints.value = data.points ?? DEFAULT_INITIAL_POINTS;
      if (data.skins) {
        mySkins.value = { ...data.skins };
      }
      nicknameInput.value = data.nickname;
      loggedIn.value = true;
      sessionStorage.setItem(STORAGE_JWT_KEY, data.token);
      sessionStorage.setItem(STORAGE_NICKNAME_KEY, data.nickname);
      appendLog(
        `登录成功：${data.nickname} (${data.rank_title} · ELO ${data.elo} · 积分 ${myPoints.value})`,
      );
      requestLeaderboard();
      requestShopList();
      redrawBoard();
      if (data.room_id) {
        joinRoomIdInput.value = data.room_id;
        wsClient.send(CmdId.ROOM_SNAPSHOT_REQ, { room_id: data.room_id });
      }
      break;
    }

    case CmdId.MATCH_START_RESP: {
      const resp = env.payload as MatchStartResp;
      if (resp.estimated_wait_sec > 0) {
        isMatching.value = true;
        matchEstimatedSec.value = resp.estimated_wait_sec;
        startMatchTimer();
        appendLog(`已进入在线匹配队列（当前排队 ${resp.queue_size} 人）`);
      } else {
        isMatching.value = false;
        stopMatchTimer();
      }
      break;
    }

    case CmdId.MATCH_CANCEL_RESP: {
      const resp = env.payload as MatchCancelResp;
      isMatching.value = false;
      stopMatchTimer();
      if (resp.cancelled) {
        appendLog('已取消在线匹配');
      }
      break;
    }

    case CmdId.MATCH_FOUND_NOTIFY: {
      const found = env.payload as MatchFoundNotify;
      isMatching.value = false;
      stopMatchTimer();
      lastMove.value = null;
      isCheck.value = false;
      lastSettlement.value = null;
      roomMessages.value = [];
      const sideText = found.your_side === Side.RED ? '执红先手' : '执黑后手';
      appendLog(
        `匹配成功！房间 ${found.room_id}（${sideText}），对手：${found.opponent.nickname} (${found.opponent.rank_title} · ELO ${found.opponent.elo})`,
      );
      break;
    }

    case CmdId.CHAT_BROADCAST: {
      const msg = env.payload as ChatBroadcast;
      if (msg.channel === ChatChannel.ROOM) {
        roomMessages.value = [...roomMessages.value, msg].slice(-MAX_CHAT_HISTORY);
      } else {
        worldMessages.value = [...worldMessages.value, msg].slice(-MAX_CHAT_HISTORY);
      }
      break;
    }

    case CmdId.LEADERBOARD_RESP: {
      const resp = env.payload as LeaderboardResp;
      leaderboardEntries.value = resp.entries || [];
      selfRank.value = resp.self_rank || 0;
      const selfEntry = leaderboardEntries.value.find((e) => e.uid === myUid.value);
      if (selfEntry) {
        myElo.value = selfEntry.elo;
        myRankTitle.value = selfEntry.rank_title;
        myWins.value = selfEntry.wins;
        myLosses.value = selfEntry.losses;
      }
      break;
    }

    case CmdId.ROOM_SNAPSHOT_NOTIFY: {
      const snap = env.payload as RoomSnapshot;
      const isNewRoom = !snapshot.value || snapshot.value.room_id !== snap.room_id;
      snapshot.value = snap;
      selectedPos.value = null;
      syncClocksFromSnapshot(snap);
      if (isNewRoom) {
        roomMessages.value = [];
        lastSettlement.value = null;
      }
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
        parts.push(
          `吃【${pieceLabel(oppSide, bc.captured_piece, bc.captured_piece === PieceType.HIDDEN)}】`,
        );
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
      lastSettlement.value = over;
      if (snapshot.value && snapshot.value.room_id === over.room_id) {
        snapshot.value = {
          ...snapshot.value,
          state: RoomState.FINISHED,
          winner: over.winner,
          game_over_reason: over.reason,
        };
      }
      if (myUid.value === over.red_uid) {
        if (over.red_elo !== undefined) {
          myElo.value = over.red_elo;
        }
        if (over.red_points !== undefined && over.red_points > 0) {
          myPoints.value = over.red_points;
        }
        if (over.winner === Side.RED) myWins.value += 1;
        else if (over.winner === Side.BLACK) myLosses.value += 1;
      } else if (myUid.value === over.black_uid) {
        if (over.black_elo !== undefined) {
          myElo.value = over.black_elo;
        }
        if (over.black_points !== undefined && over.black_points > 0) {
          myPoints.value = over.black_points;
        }
        if (over.winner === Side.BLACK) myWins.value += 1;
        else if (over.winner === Side.RED) myLosses.value += 1;
      }
      const winText =
        over.winner === Side.RED ? '红方获胜' : over.winner === Side.BLACK ? '黑方获胜' : '和棋';
      const myDelta =
        myUid.value === over.red_uid
          ? over.red_elo_delta ?? 0
          : myUid.value === over.black_uid
            ? over.black_elo_delta ?? 0
            : 0;
      const myReward =
        myUid.value === over.red_uid
          ? over.red_points_reward ?? 0
          : myUid.value === over.black_uid
            ? over.black_points_reward ?? 0
            : 0;
      appendLog(
        `终局：${winText}（${gameOverReasonLabel(over.reason)}），ELO ${formatSignedDelta(myDelta)}，积分 +${myReward}`,
      );
      requestLeaderboard();
      requestShopList();
      redrawBoard();
      break;
    }

    case CmdId.SHOP_LIST_RESP: {
      const resp = env.payload as ShopListResp;
      myPoints.value = resp.current_points;
      shopItems.value = resp.items || [];
      const equippedBoard = shopItems.value.find(
        (i) => i.category === SkinCategory.BOARD && i.equipped,
      );
      const equippedPiece = shopItems.value.find(
        (i) => i.category === SkinCategory.PIECE && i.equipped,
      );
      mySkins.value = {
        board_skin_id: equippedBoard?.skin_id ?? mySkins.value.board_skin_id,
        piece_skin_id: equippedPiece?.skin_id ?? mySkins.value.piece_skin_id,
      };
      redrawBoard();
      break;
    }

    case CmdId.SHOP_BUY_RESP: {
      const resp = env.payload as ShopBuyResp;
      myPoints.value = resp.remaining_points;
      const nextPending = { ...pendingOrderNos.value };
      delete nextPending[resp.skin_id];
      pendingOrderNos.value = nextPending;
      appendLog(`兑换成功（订单 ${resp.order_no}），剩余积分 ${resp.remaining_points}`);
      requestShopList();
      break;
    }

    case CmdId.SKIN_EQUIP_RESP: {
      const resp = env.payload as SkinEquipResp;
      mySkins.value = { ...resp.skins };
      appendLog(`已装备新皮肤 (#${resp.skin_id})，棋盘视觉已实时刷新`);
      requestShopList();
      redrawBoard();
      break;
    }

    case CmdId.KICK_OUT_NOTIFY: {
      loggedIn.value = false;
      isMatching.value = false;
      stopMatchTimer();
      appendLog(`强制下线：${env.message || '账号在其他地方登录'}`);
      break;
    }
  }
}

const wsClient = new WsClient({
  onStatusChange(status, detail) {
    connStatus.value = status;
    statusDetail.value = detail || status;
    if (status === 'disconnected') {
      isMatching.value = false;
      stopMatchTimer();
      return;
    }
    if (status === 'connected') {
      if (myToken.value) {
        wsClient.send(CmdId.LOGIN_REQ, { token: myToken.value });
      } else if (myNickname.value) {
        wsClient.send(CmdId.LOGIN_REQ, { nickname: myNickname.value });
      }
    }
  },
  onEnvelope: handleEnvelope,
});

function handleLogin(): void {
  const nick =
    nicknameInput.value.trim() ||
    `棋友${Math.floor(RANDOM_NICK_MIN + Math.random() * RANDOM_NICK_SPAN)}`;
  myNickname.value = nick;
  myToken.value = '';
  sessionStorage.removeItem(STORAGE_JWT_KEY);
  if (!wsClient.isOpen()) {
    wsClient.connect(wsUrl.value.trim());
    return;
  }
  wsClient.send(CmdId.LOGIN_REQ, { nickname: nick });
}

function handleStartMatch(): void {
  if (!loggedIn.value || isMatching.value || hasActiveRoom.value) return;
  wsClient.send(CmdId.MATCH_START_REQ, {
    mode: GameMode.JIEQI,
    match_type: MatchType.RANKED_PVP,
  });
}

function handleStartPvE(): void {
  if (!loggedIn.value || isMatching.value || hasActiveRoom.value) return;
  lastMove.value = null;
  isCheck.value = false;
  lastSettlement.value = null;
  appendLog(
    `发起 C++ 揭棋 AI 人机对战（难度：${difficultyLabel(selectedAiDifficulty.value)}）`,
  );
  wsClient.send(CmdId.MATCH_START_REQ, {
    mode: GameMode.JIEQI,
    match_type: MatchType.PVE_AI,
    ai_difficulty: selectedAiDifficulty.value,
  });
}

function handleCancelMatch(): void {
  if (!loggedIn.value || !isMatching.value) return;
  wsClient.send(CmdId.MATCH_CANCEL_REQ, {});
}

function handleCreateRoom(): void {
  if (!loggedIn.value) return;
  lastMove.value = null;
  isCheck.value = false;
  lastSettlement.value = null;
  wsClient.send(CmdId.ROOM_CREATE_REQ, {
    room_id: createRoomIdInput.value.trim() || undefined,
    mode: GameMode.JIEQI,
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
  lastSettlement.value = null;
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

function handleSendChat(): void {
  if (!loggedIn.value) return;
  const content = chatInput.value.trim();
  if (!content) return;
  if (activeChatChannel.value === ChatChannel.ROOM && !hasActiveRoom.value) {
    appendLog('尚未进入活跃对局，无法发送房间聊天');
    return;
  }
  wsClient.send(CmdId.CHAT_SEND_REQ, {
    channel: activeChatChannel.value,
    room_id:
      activeChatChannel.value === ChatChannel.ROOM
        ? snapshot.value?.room_id
        : undefined,
    content,
  });
  chatInput.value = '';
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

watch([perspective, activeBoardSkinId, redPieceSkinId, blackPieceSkinId], () => {
  redrawBoard();
});

watch(hasActiveRoom, (active) => {
  if (!active && activeChatChannel.value === ChatChannel.ROOM) {
    activeChatChannel.value = ChatChannel.WORLD;
  }
});

onMounted(() => {
  const savedToken = sessionStorage.getItem(STORAGE_JWT_KEY) || '';
  const savedNick = sessionStorage.getItem(STORAGE_NICKNAME_KEY) || '';
  if (savedNick) {
    nicknameInput.value = savedNick;
    myNickname.value = savedNick;
  }
  if (savedToken) {
    myToken.value = savedToken;
    wsClient.connect(wsUrl.value.trim());
  }

  if (canvasRef.value) {
    renderer = new BoardRenderer(canvasRef.value);
    renderer.drawEmptyBoard(Side.RED);
  }

  clockTimer = window.setInterval(() => {
    if (!snapshot.value || snapshot.value.state !== RoomState.PLAYING) return;
    if (snapshot.value.current_turn === Side.RED) {
      redStepLeftMs.value = Math.max(0, redStepLeftMs.value - CLOCK_TICK_MS);
      redTotalLeftMs.value = Math.max(0, redTotalLeftMs.value - CLOCK_TICK_MS);
    } else if (snapshot.value.current_turn === Side.BLACK) {
      blackStepLeftMs.value = Math.max(0, blackStepLeftMs.value - CLOCK_TICK_MS);
      blackTotalLeftMs.value = Math.max(0, blackTotalLeftMs.value - CLOCK_TICK_MS);
    }
  }, CLOCK_TICK_MS);
});

onBeforeUnmount(() => {
  if (clockTimer !== null) {
    window.clearInterval(clockTimer);
  }
  stopMatchTimer();
  wsClient.disconnect();
});
</script>

<template>
  <main class="arena-shell">
    <header class="top-bar">
      <div>
        <h1>Xiangqi Arena · 揭棋实时对战</h1>
        <p class="subtitle">C++20 权威引擎防透视 · Go Gateway/Match/Lobby · H5 Canvas</p>
      </div>
      <div class="header-right">
        <div v-if="loggedIn" class="profile-pill">
          <strong>{{ myNickname }}</strong>
          <span>{{ myRankTitle }}</span>
          <span>ELO {{ myElo }}</span>
          <span>{{ myWins }}胜 {{ myLosses }}负</span>
          <span class="points-tag">积分 {{ myPoints }}</span>
        </div>
        <button v-if="loggedIn" class="btn shop-btn" @click="openShopDrawer">
          积分商城
        </button>
        <div class="status-pill" :data-status="connStatus">
          <span class="dot" />
          <span>{{ statusDetail }}</span>
        </div>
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
          {{ loggedIn ? `切换账号 (#${myUid})` : '连接并登录' }}
        </button>
      </div>

      <div v-if="loggedIn" class="control-group">
        <button
          v-if="!isMatching"
          class="btn match-btn"
          :disabled="hasActiveRoom"
          @click="handleStartMatch"
        >
          在线匹配
        </button>
        <button v-else class="btn danger" @click="handleCancelMatch">
          取消匹配 ({{ matchElapsedSec }}s · 扩圈 {{ matchRadiusHint }})
        </button>
        <span v-if="isMatching" class="match-hint">
          约 {{ matchEstimatedSec }}s 无人匹配将自动安排拟人化棋友对局
        </span>

        <span class="divider">|</span>

        <label class="pve-label">人机对战</label>
        <select
          v-model.number="selectedAiDifficulty"
          class="input select-input"
          :disabled="isMatching || hasActiveRoom"
        >
          <option :value="AiDifficulty.EASY">入门 AI</option>
          <option :value="AiDifficulty.MEDIUM">进阶 AI</option>
          <option :value="AiDifficulty.MASTER">大师 AI (多线程)</option>
        </select>
        <button
          class="btn pve-btn"
          :disabled="isMatching || hasActiveRoom"
          @click="handleStartPvE"
        >
          人机开局
        </button>

        <span class="divider">|</span>

        <input
          v-model="createRoomIdInput"
          class="input room-input"
          placeholder="房间号(可留空自动生成)"
        />
        <button class="btn accent" :disabled="isMatching" @click="handleCreateRoom">
          创建房间 (执红)
        </button>
        <input
          v-model="joinRoomIdInput"
          class="input room-input"
          placeholder="输入房间号加入"
          @keyup.enter="handleJoinRoom"
        />
        <button class="btn" :disabled="isMatching" @click="handleJoinRoom">加入房间 (执黑)</button>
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
          <div v-if="settlementSummary" class="settlement-banner">
            {{ settlementSummary }}
          </div>
        </div>

        <div class="card players-card">
          <div class="player-row red">
            <div>
              <strong>红方 · {{ snapshot?.red_player.nickname || '等待入座' }}</strong>
              <span class="online-tag" :class="{ off: snapshot && !snapshot.red_player.online }">
                {{ !snapshot ? '-' : snapshot.red_player.online ? '在线' : '掉线中' }}
              </span>
              <div v-if="snapshot?.red_player.skins" class="skin-sub">
                {{ skinLoadoutLabel(snapshot.red_player.skins) }}
              </div>
            </div>
            <div class="clock">
              步时 {{ formatMs(redStepLeftMs) }} / 局时 {{ formatMs(redTotalLeftMs) }}
            </div>
          </div>

          <div class="player-row black">
            <div>
              <strong>黑方 · {{ snapshot?.black_player.nickname || '等待对手' }}</strong>
              <span
                class="online-tag"
                :class="{
                  off: snapshot && snapshot.black_player.uid !== 0 && !snapshot.black_player.online,
                }"
              >
                {{
                  !snapshot || snapshot.black_player.uid === 0
                    ? '空位'
                    : snapshot.black_player.online
                      ? '在线'
                      : '掉线中'
                }}
              </span>
              <div v-if="snapshot?.black_player.skins" class="skin-sub">
                {{ skinLoadoutLabel(snapshot.black_player.skins) }}
              </div>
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
              {{ pieceLabel(Side.BLACK, t, t === PieceType.HIDDEN) }}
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
              {{ pieceLabel(Side.RED, t, t === PieceType.HIDDEN) }}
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
            <li v-if="!logs.length" class="muted">连接 Gateway 并点击「在线匹配」或创建房间即可开局。</li>
            <li v-for="(line, i) in logs" :key="i">{{ line }}</li>
          </ul>
        </div>
      </aside>
    </section>

    <section class="community-grid">
      <div class="card chat-card">
        <div class="card-header-row">
          <div class="card-title">即时聊天室</div>
          <div class="tab-group">
            <button
              class="tab-btn"
              :class="{ active: activeChatChannel === ChatChannel.WORLD }"
              @click="activeChatChannel = ChatChannel.WORLD"
            >
              世界频道
            </button>
            <button
              class="tab-btn"
              :class="{ active: activeChatChannel === ChatChannel.ROOM }"
              :disabled="!hasActiveRoom"
              @click="activeChatChannel = ChatChannel.ROOM"
            >
              房间频道
            </button>
          </div>
        </div>

        <ul class="chat-list">
          <li v-if="!visibleChatMessages.length" class="muted">
            {{ activeChatChannel === ChatChannel.WORLD ? '世界频道暂无消息，打个招呼吧。' : '房间内暂无聊天消息。' }}
          </li>
          <li v-for="(msg, idx) in visibleChatMessages" :key="`${msg.sent_at_ms}-${idx}`">
            <span class="chat-time">[{{ formatTimeMs(msg.sent_at_ms) }}]</span>
            <strong class="chat-sender">{{ msg.sender_nickname }}：</strong>
            <span>{{ msg.content }}</span>
          </li>
        </ul>

        <div class="chat-input-row">
          <input
            v-model="chatInput"
            class="input chat-input"
            :disabled="!loggedIn"
            :placeholder="activeChatChannel === ChatChannel.WORLD ? '发送世界消息...' : '发送房间消息...'"
            @keyup.enter="handleSendChat"
          />
          <button class="btn primary" :disabled="!loggedIn" @click="handleSendChat">发送</button>
        </div>
      </div>

      <div class="card leaderboard-card">
        <div class="card-header-row">
          <div class="card-title">
            ELO 排行榜
            <span v-if="selfRank > 0" class="self-rank-badge">我的排名：第 {{ selfRank }} 名</span>
          </div>
          <button class="btn small-btn" :disabled="!loggedIn" @click="requestLeaderboard">
            刷新榜单
          </button>
        </div>

        <table class="lb-table">
          <thead>
            <tr>
              <th>排名</th>
              <th>昵称</th>
              <th>段位</th>
              <th>ELO</th>
              <th>胜/负</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!leaderboardEntries.length">
              <td colspan="5" class="muted center-cell">暂无排行数据</td>
            </tr>
            <tr
              v-for="entry in leaderboardEntries"
              :key="entry.uid"
              :class="{ 'self-row': entry.uid === myUid }"
            >
              <td>#{{ entry.rank }}</td>
              <td>{{ entry.nickname }}</td>
              <td>{{ entry.rank_title }}</td>
              <td><strong>{{ entry.elo }}</strong></td>
              <td>{{ entry.wins }} / {{ entry.losses }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <div v-if="shopOpen" class="shop-overlay" @click.self="shopOpen = false">
      <section class="shop-drawer">
        <div class="shop-header">
          <div>
            <h2>积分商城与皮肤工坊</h2>
            <p class="shop-sub">当前积分余额：<strong>{{ myPoints }}</strong>（胜 +100 / 和 +40 / 负 +20）</p>
          </div>
          <button class="btn small-btn" @click="shopOpen = false">关闭</button>
        </div>

        <div class="tab-group shop-tabs">
          <button
            class="tab-btn"
            :class="{ active: shopCategory === SkinCategory.UNSPECIFIED }"
            @click="shopCategory = SkinCategory.UNSPECIFIED"
          >
            全部皮肤
          </button>
          <button
            class="tab-btn"
            :class="{ active: shopCategory === SkinCategory.BOARD }"
            @click="shopCategory = SkinCategory.BOARD"
          >
            棋盘主题
          </button>
          <button
            class="tab-btn"
            :class="{ active: shopCategory === SkinCategory.PIECE }"
            @click="shopCategory = SkinCategory.PIECE"
          >
            棋子材质
          </button>
          <button class="btn small-btn" @click="requestShopList">刷新</button>
        </div>

        <div class="skin-grid">
          <article
            v-for="item in visibleShopItems"
            :key="item.skin_id"
            class="skin-card"
            :class="{ equipped: item.equipped }"
          >
            <div
              class="skin-swatch"
              :class="{ round: item.category === SkinCategory.PIECE }"
              :style="getSkinPreviewStyle(item.skin_id)"
            >
              <span>{{ item.category === SkinCategory.BOARD ? '楚河' : '帅' }}</span>
            </div>
            <div class="skin-meta">
              <div class="skin-name">{{ item.name }}</div>
              <div class="skin-price">
                {{ item.price_points === 0 ? '默认免费' : `${item.price_points} 积分` }}
              </div>
            </div>
            <div class="skin-actions">
              <span v-if="item.equipped" class="equipped-badge">已装备</span>
              <button
                v-else-if="item.owned"
                class="btn primary small-btn"
                @click="handleEquipSkin(item.skin_id)"
              >
                装备
              </button>
              <button
                v-else
                class="btn match-btn small-btn"
                :disabled="myPoints < item.price_points"
                @click="handleBuySkin(item.skin_id)"
              >
                {{ myPoints < item.price_points ? '积分不足' : '立即兑换' }}
              </button>
            </div>
          </article>
        </div>
      </section>
    </div>
  </main>
</template>

<style scoped>
.arena-shell {
  font-family: system-ui, -apple-system, 'PingFang SC', 'Microsoft YaHei', sans-serif;
  max-width: 1120px;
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
.header-right {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.profile-pill {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  padding: 6px 12px;
  border-radius: 999px;
  background: #eff6ff;
  border: 1px solid #bfdbfe;
  font-size: 13px;
  color: #1e40af;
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
.divider {
  color: #d1d5db;
  margin: 0 2px;
}
.match-hint {
  font-size: 12px;
  color: #6b7280;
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
  width: 170px;
}
.btn {
  padding: 7px 14px;
  border-radius: 6px;
  border: 1px solid #d1d5db;
  background: #ffffff;
  cursor: pointer;
  font-size: 14px;
}
.small-btn {
  padding: 4px 10px;
  font-size: 12px;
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
.btn.match-btn {
  background: #059669;
  border-color: #059669;
  color: #fff;
  font-weight: 600;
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
  margin-bottom: 16px;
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
.community-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(340px, 1fr));
  gap: 16px;
}
.card {
  background: #ffffff;
  border: 1px solid #e5e7eb;
  border-radius: 10px;
  padding: 12px 14px;
}
.card-header-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 8px;
  margin-bottom: 8px;
}
.card-title {
  font-weight: 600;
  font-size: 14px;
  margin-bottom: 8px;
  color: #374151;
}
.card-header-row .card-title {
  margin-bottom: 0;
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
.settlement-banner {
  margin-top: 8px;
  padding: 8px 10px;
  border-radius: 6px;
  background: #ecfdf5;
  border: 1px solid #a7f3d0;
  color: #065f46;
  font-size: 13px;
  font-weight: 600;
  text-align: center;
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
  max-height: 150px;
  overflow-y: auto;
  font-size: 12px;
  line-height: 1.6;
}
.tab-group {
  display: inline-flex;
  gap: 6px;
}
.tab-btn {
  padding: 4px 10px;
  border-radius: 6px;
  border: 1px solid #d1d5db;
  background: #f9fafb;
  font-size: 12px;
  cursor: pointer;
}
.tab-btn.active {
  background: #2563eb;
  border-color: #2563eb;
  color: #ffffff;
}
.tab-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
.chat-list {
  list-style: none;
  margin: 0 0 10px;
  padding: 8px;
  height: 180px;
  overflow-y: auto;
  border: 1px solid #f3f4f6;
  border-radius: 6px;
  background: #fafafa;
  font-size: 13px;
  line-height: 1.6;
}
.chat-time {
  color: #9ca3af;
  font-size: 11px;
  margin-right: 4px;
}
.chat-sender {
  color: #1f2937;
}
.chat-input-row {
  display: flex;
  gap: 8px;
}
.chat-input {
  flex: 1;
}
.self-rank-badge {
  margin-left: 8px;
  font-size: 12px;
  font-weight: 500;
  color: #2563eb;
}
.lb-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
}
.lb-table th,
.lb-table td {
  padding: 6px 8px;
  border-bottom: 1px solid #f3f4f6;
  text-align: left;
}
.lb-table th {
  color: #6b7280;
  font-weight: 600;
}
.lb-table tr.self-row {
  background: #eff6ff;
}
.center-cell {
  text-align: center;
}
.muted {
  color: #9ca3af;
}
.points-tag {
  padding: 2px 8px;
  border-radius: 999px;
  background: #fef3c7;
  color: #92400e;
  font-weight: 700;
}
.btn.shop-btn {
  background: #d97706;
  border-color: #d97706;
  color: #ffffff;
  font-weight: 600;
}
.btn.pve-btn {
  background: #7c3aed;
  border-color: #7c3aed;
  color: #ffffff;
  font-weight: 600;
}
.pve-label {
  font-size: 13px;
  font-weight: 600;
  color: #4b5563;
}
.select-input {
  background: #ffffff;
}
.skin-sub {
  margin-top: 2px;
  font-size: 11px;
  color: #6b7280;
}
.shop-overlay {
  position: fixed;
  inset: 0;
  background: rgba(15, 23, 42, 0.45);
  display: flex;
  justify-content: flex-end;
  z-index: 40;
}
.shop-drawer {
  width: min(460px, 94vw);
  height: 100%;
  background: #ffffff;
  padding: 20px;
  box-shadow: -8px 0 32px rgba(15, 23, 42, 0.22);
  display: flex;
  flex-direction: column;
  gap: 14px;
  overflow-y: auto;
}
.shop-header {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px;
}
.shop-header h2 {
  margin: 0;
  font-size: 18px;
}
.shop-sub {
  margin: 4px 0 0;
  font-size: 13px;
  color: #4b5563;
}
.shop-tabs {
  align-items: center;
}
.skin-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(190px, 1fr));
  gap: 12px;
}
.skin-card {
  border: 1px solid #e5e7eb;
  border-radius: 10px;
  padding: 12px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  background: #fafafa;
}
.skin-card.equipped {
  border-color: #2563eb;
  background: #eff6ff;
}
.skin-swatch {
  width: 84px;
  height: 58px;
  border-radius: 8px;
  border: 2px solid;
  display: flex;
  align-items: center;
  justify-content: center;
  font-family: 'KaiTi', 'STKaiti', serif;
  font-weight: 700;
  font-size: 18px;
  color: #1f2937;
  box-shadow: 0 3px 8px rgba(0, 0, 0, 0.14);
}
.skin-swatch.round {
  width: 58px;
  height: 58px;
  border-radius: 50%;
}
.skin-meta {
  text-align: center;
}
.skin-name {
  font-weight: 600;
  font-size: 14px;
}
.skin-price {
  font-size: 12px;
  color: #b45309;
  margin-top: 2px;
}
.skin-actions {
  display: flex;
  justify-content: center;
}
.equipped-badge {
  display: inline-block;
  padding: 3px 10px;
  border-radius: 999px;
  background: #dbeafe;
  color: #1d4ed8;
  font-size: 12px;
  font-weight: 600;
}
</style>
