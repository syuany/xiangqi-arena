<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import {
  BoardRenderer,
  getPieceAssetUrl,
  getSkinPreviewImageUrl,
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
  type PieceTypeValue,
  type PlayerView,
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

type ThemeMode = 'dark' | 'light';
type DrawerTab = 'account' | 'create' | 'join' | 'rank' | 'chat' | 'shop';

const STORAGE_JWT_KEY = 'xiangqi_jwt_token';
const STORAGE_NICKNAME_KEY = 'xiangqi_nickname';
const STORAGE_THEME_KEY = 'xiangqi_theme';

const DEFAULT_ELO = 1200;
const DEFAULT_MATCH_ESTIMATED_SEC = 8;
const SECONDS_PER_MINUTE = 60;
const CLOCK_TICK_MS = 1_000;
const MAX_CHAT_HISTORY = 80;
const LEADERBOARD_TOP_N = 20;
const TOAST_DURATION_MS = 2_800;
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

const theme = ref<ThemeMode>('dark');
const sidebarVisible = ref(true);
const activeDrawer = ref<DrawerTab | null>(null);

const connStatus = ref<ConnectionStatus>('disconnected');
const connNotice = ref('');
const toastText = ref('');
let toastTimer: number | null = null;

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
const shopCategory = ref<SkinCategoryValue>(SkinCategory.UNSPECIFIED);
const shopItems = ref<SkinItem[]>([]);
const pendingOrderNos = ref<Record<number, string>>({});

const isMatching = ref(false);
const matchElapsedSec = ref(0);
const matchEstimatedSec = ref(DEFAULT_MATCH_ESTIMATED_SEC);

const createRoomIdInput = ref('');
const joinRoomIdInput = ref('');

const snapshot = ref<RoomSnapshot | null>(null);
const lastMatchId = ref<string>('');
const selectedPos = ref<Position | null>(null);
const lastMove = ref<Move | null>(null);
const isCheck = ref(false);
const manualFlip = ref(false);
const lastSettlement = ref<GameOverNotify | null>(null);

const activeChatChannel = ref<ChatChannelValue>(ChatChannel.WORLD);
const chatInput = ref('');
const worldMessages = ref<ChatBroadcast[]>([]);
const roomMessages = ref<ChatBroadcast[]>([]);

const leaderboardEntries = ref<LeaderboardEntry[]>([]);
const selfRank = ref<number>(0);

const redStepLeftMs = ref(0);
const redTotalLeftMs = ref(0);
const blackStepLeftMs = ref(0);
const blackTotalLeftMs = ref(0);
let clockTimer: number | null = null;
let matchTimer: number | null = null;

function showToast(msg: string): void {
  toastText.value = msg;
  if (toastTimer !== null) {
    window.clearTimeout(toastTimer);
  }
  toastTimer = window.setTimeout(() => {
    toastText.value = '';
    toastTimer = null;
  }, TOAST_DURATION_MS);
}

function applyTheme(mode: ThemeMode): void {
  theme.value = mode;
  document.documentElement.dataset.theme = mode;
  try {
    localStorage.setItem(STORAGE_THEME_KEY, mode);
  } catch {
    // Ignore storage quota errors.
  }
}

function toggleTheme(): void {
  applyTheme(theme.value === 'dark' ? 'light' : 'dark');
}

function toggleDrawer(tab: DrawerTab): void {
  if (activeDrawer.value === tab) {
    activeDrawer.value = null;
    return;
  }
  activeDrawer.value = tab;
  if (tab === 'rank' && loggedIn.value) {
    requestLeaderboard();
  } else if (tab === 'shop' && loggedIn.value) {
    requestShopList();
  }
}

function toggleSidebar(): void {
  sidebarVisible.value = !sidebarVisible.value;
  if (!sidebarVisible.value) {
    activeDrawer.value = null;
  }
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

const isUnlimitedGame = computed(() => {
  if (!snapshot.value) return false;
  return (
    snapshot.value.red_player.step_left_ms === 0 &&
    snapshot.value.red_player.total_left_ms === 0 &&
    snapshot.value.black_player.step_left_ms === 0 &&
    snapshot.value.black_player.total_left_ms === 0
  );
});

const exportableMatchId = computed(
  () => snapshot.value?.match_id || lastMatchId.value || '',
);

const topSide = computed<SideValue>(() =>
  perspective.value === Side.BLACK ? Side.RED : Side.BLACK,
);

const bottomSide = computed<SideValue>(() =>
  perspective.value === Side.BLACK ? Side.BLACK : Side.RED,
);

interface SeatBarData {
  side: SideValue;
  sideLabel: string;
  nickname: string;
  online: boolean;
  seated: boolean;
  isTurn: boolean;
  stepLeftMs: number;
  totalLeftMs: number;
  capturedPieces: PieceTypeValue[];
  capturedSide: SideValue;
  capturedSkinId: number;
}

function buildSeatBar(side: SideValue): SeatBarData {
  const snap = snapshot.value;
  const isRed = side === Side.RED;
  const player: PlayerView | undefined = snap
    ? isRed
      ? snap.red_player
      : snap.black_player
    : undefined;
  const seated = Boolean(player && player.uid !== 0);
  const capturedPieces = snap
    ? isRed
      ? snap.red_captured || []
      : snap.black_captured || []
    : [];
  const capturedSide: SideValue = isRed ? Side.BLACK : Side.RED;
  const capturedSkinId =
    capturedSide === Side.RED ? redPieceSkinId.value : blackPieceSkinId.value;

  return {
    side,
    sideLabel: isRed ? '红' : '黑',
    nickname: seated
      ? player?.nickname || (isRed ? '红方' : '黑方')
      : side === bottomSide.value && loggedIn.value
        ? myNickname.value
        : '等待入座',
    online: seated ? Boolean(player?.online) : false,
    seated,
    isTurn: Boolean(
      snap && snap.state === RoomState.PLAYING && snap.current_turn === side,
    ),
    stepLeftMs: isRed ? redStepLeftMs.value : blackStepLeftMs.value,
    totalLeftMs: isRed ? redTotalLeftMs.value : blackTotalLeftMs.value,
    capturedPieces,
    capturedSide,
    capturedSkinId,
  };
}

const topSeat = computed<SeatBarData>(() => buildSeatBar(topSide.value));
const bottomSeat = computed<SeatBarData>(() => buildSeatBar(bottomSide.value));

const visibleChatMessages = computed<ChatBroadcast[]>(() =>
  activeChatChannel.value === ChatChannel.ROOM
    ? roomMessages.value
    : worldMessages.value,
);

const boardStatusText = computed(() => {
  if (!snapshot.value) {
    return loggedIn.value ? '选择「匹配」或「人机」开始对局' : '请在右侧「账号」登录开始对局';
  }
  if (snapshot.value.state === RoomState.WAITING) {
    return `房间 ${snapshot.value.room_id} · 等待对手加入`;
  }
  if (snapshot.value.state === RoomState.FINISHED) {
    if (settlementSummary.value) {
      return settlementSummary.value;
    }
    const winText =
      snapshot.value.winner === Side.RED
        ? '红方胜'
        : snapshot.value.winner === Side.BLACK
          ? '黑方胜'
          : '和棋';
    return `${winText}（${gameOverReasonLabel(snapshot.value.game_over_reason)}）`;
  }
  const turnText =
    snapshot.value.current_turn === Side.RED ? '红方行棋' : '黑方行棋';
  const stepText = `第 ${snapshot.value.move_count} 步`;
  return isCheck.value
    ? `${turnText} · 将军 · ${stepText}`
    : `${turnText} · ${stepText}`;
});

const visibleShopItems = computed<SkinItem[]>(() => {
  if (shopCategory.value === SkinCategory.UNSPECIFIED) {
    return shopItems.value;
  }
  return shopItems.value.filter((item) => item.category === shopCategory.value);
});

const activeBoardSkinId = computed<number>(() => {
  if (snapshot.value) {
    if (
      mySide.value === Side.RED &&
      snapshot.value.red_player.skins?.board_skin_id
    ) {
      return snapshot.value.red_player.skins.board_skin_id;
    }
    if (
      mySide.value === Side.BLACK &&
      snapshot.value.black_player.skins?.board_skin_id
    ) {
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
  const rewardPart = myReward > 0 ? ` · 积分 +${myReward}` : '';
  return `${winText}（${reasonText}） · ELO ${formatSignedDelta(myDelta)}${rewardPart}`;
});

const showConnectionBanner = computed(
  () => connStatus.value === 'kicked' || (connStatus.value === 'disconnected' && connNotice.value !== ''),
);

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
  if (
    typeof crypto !== 'undefined' &&
    typeof crypto.randomUUID === 'function'
  ) {
    return `ord-${skinId}-${crypto.randomUUID()}`;
  }
  const suffix = Math.floor(Math.random() * 1_000_000_000);
  return `ord-${skinId}-${Date.now()}-${suffix}`;
}

function requestShopList(): void {
  if (!wsClient.isOpen() || !loggedIn.value) return;
  wsClient.send(CmdId.SHOP_LIST_REQ, { category: SkinCategory.UNSPECIFIED });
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

function requestLeaderboard(): void {
  if (!wsClient.isOpen()) return;
  wsClient.send(CmdId.LEADERBOARD_REQ, {
    mode: GameMode.JIEQI,
    top_n: LEADERBOARD_TOP_N,
  });
}

function handleSaveReplay(): void {
  const matchId = exportableMatchId.value;
  if (!matchId) {
    showToast('暂无可保存的对局棋谱');
    return;
  }
  const url = `/api/replays/${encodeURIComponent(matchId)}?download=1`;
  const link = document.createElement('a');
  link.href = url;
  link.download = `xiangqi-${matchId}.json`;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  showToast('正在保存棋谱 JSON');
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
    showToast(env.message || '操作失败');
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
        showToast('已取消匹配');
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
      if (found.match_id) {
        lastMatchId.value = found.match_id;
      }
      break;
    }

    case CmdId.CHAT_BROADCAST: {
      const msg = env.payload as ChatBroadcast;
      if (msg.channel === ChatChannel.ROOM) {
        roomMessages.value = [...roomMessages.value, msg].slice(
          -MAX_CHAT_HISTORY,
        );
      } else {
        worldMessages.value = [...worldMessages.value, msg].slice(
          -MAX_CHAT_HISTORY,
        );
      }
      break;
    }

    case CmdId.LEADERBOARD_RESP: {
      const resp = env.payload as LeaderboardResp;
      leaderboardEntries.value = resp.entries || [];
      selfRank.value = resp.self_rank || 0;
      const selfEntry = leaderboardEntries.value.find(
        (e) => e.uid === myUid.value,
      );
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
      const isNewRoom =
        !snapshot.value || snapshot.value.room_id !== snap.room_id;
      snapshot.value = snap;
      if (snap.match_id) {
        lastMatchId.value = snap.match_id;
      }
      selectedPos.value = null;
      syncClocksFromSnapshot(snap);
      if (isNewRoom) {
        roomMessages.value = [];
        lastSettlement.value = null;
        if (activeDrawer.value === 'create' || activeDrawer.value === 'join') {
          activeDrawer.value = null;
        }
      }
      if (snap.state !== RoomState.PLAYING) {
        isCheck.value = false;
      }
      redrawBoard();
      break;
    }

    case CmdId.MOVE_BROADCAST: {
      const bc = env.payload as MoveBroadcast;
      snapshot.value = bc.snapshot;
      if (bc.snapshot.match_id) {
        lastMatchId.value = bc.snapshot.match_id;
      }
      lastMove.value = bc.move;
      selectedPos.value = null;
      isCheck.value = bc.is_check;
      syncClocksFromSnapshot(bc.snapshot);
      redrawBoard();
      break;
    }

    case CmdId.GAME_OVER_NOTIFY: {
      const over = env.payload as GameOverNotify;
      isCheck.value = false;
      lastSettlement.value = over;
      if (over.match_id) {
        lastMatchId.value = over.match_id;
      }
      if (snapshot.value && snapshot.value.room_id === over.room_id) {
        snapshot.value = {
          ...snapshot.value,
          match_id: over.match_id || snapshot.value.match_id,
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
      showToast(`兑换成功，剩余 ${resp.remaining_points} 积分`);
      requestShopList();
      break;
    }

    case CmdId.SKIN_EQUIP_RESP: {
      const resp = env.payload as SkinEquipResp;
      mySkins.value = { ...resp.skins };
      showToast('皮肤已更新');
      requestShopList();
      redrawBoard();
      break;
    }

    case CmdId.KICK_OUT_NOTIFY: {
      loggedIn.value = false;
      isMatching.value = false;
      stopMatchTimer();
      connNotice.value = env.message || '账号已在其他设备登录';
      break;
    }
  }
}

const wsClient = new WsClient({
  onStatusChange(status, detail) {
    connStatus.value = status;
    connNotice.value = status === 'connected' ? '' : detail || '';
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
    wsClient.connect(defaultWsUrl);
    return;
  }
  wsClient.send(CmdId.LOGIN_REQ, { nickname: nick });
}

function ensureLoggedIn(): boolean {
  if (loggedIn.value) return true;
  activeDrawer.value = 'account';
  showToast('请先登录账号');
  return false;
}

function handleStartMatch(): void {
  if (!ensureLoggedIn()) return;
  if (isMatching.value || hasActiveRoom.value) return;
  wsClient.send(CmdId.MATCH_START_REQ, {
    mode: GameMode.JIEQI,
    match_type: MatchType.RANKED_PVP,
  });
}

function handleStartPvE(): void {
  if (!ensureLoggedIn()) return;
  if (isMatching.value || hasActiveRoom.value) return;
  lastMove.value = null;
  isCheck.value = false;
  lastSettlement.value = null;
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
  if (!ensureLoggedIn()) return;
  lastMove.value = null;
  isCheck.value = false;
  lastSettlement.value = null;
  wsClient.send(CmdId.ROOM_CREATE_REQ, {
    room_id: createRoomIdInput.value.trim() || undefined,
    mode: GameMode.JIEQI,
  });
}

function handleJoinRoom(): void {
  if (!ensureLoggedIn()) return;
  const rid = joinRoomIdInput.value.trim();
  if (!rid) {
    showToast('请输入房间号');
    return;
  }
  lastMove.value = null;
  isCheck.value = false;
  lastSettlement.value = null;
  wsClient.send(CmdId.ROOM_JOIN_REQ, { room_id: rid });
}

function handleResign(): void {
  if (!snapshot.value || snapshot.value.state !== RoomState.PLAYING) return;
  wsClient.send(CmdId.RESIGN_REQ, { room_id: snapshot.value.room_id });
}

function handleSendChat(): void {
  if (!ensureLoggedIn()) return;
  const content = chatInput.value.trim();
  if (!content) return;
  if (activeChatChannel.value === ChatChannel.ROOM && !hasActiveRoom.value) {
    showToast('当前不在活跃房间中');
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
    showToast('当前尚未轮到您行棋');
    return;
  }

  const pos = renderer.hitTest(ev.clientX, ev.clientY, perspective.value);
  if (!pos) return;

  const clickedPiece = snapshot.value.pieces.find(
    (p) => p.row === pos.row && p.col === pos.col,
  );

  if (clickedPiece && clickedPiece.side === mySide.value) {
    selectedPos.value = pos;
    redrawBoard();
    return;
  }

  if (selectedPos.value) {
    wsClient.send(CmdId.MOVE_REQ, {
      room_id: snapshot.value.room_id,
      from: selectedPos.value,
      to: pos,
    });
  }
}

function handleCapturedImageSrc(
  skinId: number,
  side: SideValue,
  pieceType: PieceTypeValue,
): string {
  return getPieceAssetUrl(skinId, side, pieceType, pieceType === PieceType.HIDDEN);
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
  let initialTheme: ThemeMode = 'dark';
  try {
    const saved = localStorage.getItem(STORAGE_THEME_KEY);
    if (saved === 'light' || saved === 'dark') {
      initialTheme = saved;
    }
  } catch {
    // Fallback to dark theme.
  }
  applyTheme(initialTheme);

  const savedToken = sessionStorage.getItem(STORAGE_JWT_KEY) || '';
  const savedNick = sessionStorage.getItem(STORAGE_NICKNAME_KEY) || '';
  if (savedNick) {
    nicknameInput.value = savedNick;
    myNickname.value = savedNick;
  }
  if (savedToken) {
    myToken.value = savedToken;
  }
  wsClient.connect(defaultWsUrl);

  if (canvasRef.value) {
    renderer = new BoardRenderer(canvasRef.value, () => redrawBoard());
    renderer.drawEmptyBoard(Side.RED, activeBoardSkinId.value);
  }

  clockTimer = window.setInterval(() => {
    if (
      !snapshot.value ||
      snapshot.value.state !== RoomState.PLAYING ||
      isUnlimitedGame.value
    ) {
      return;
    }
    if (snapshot.value.current_turn === Side.RED) {
      redStepLeftMs.value = Math.max(0, redStepLeftMs.value - CLOCK_TICK_MS);
      redTotalLeftMs.value = Math.max(0, redTotalLeftMs.value - CLOCK_TICK_MS);
    } else if (snapshot.value.current_turn === Side.BLACK) {
      blackStepLeftMs.value = Math.max(
        0,
        blackStepLeftMs.value - CLOCK_TICK_MS,
      );
      blackTotalLeftMs.value = Math.max(
        0,
        blackTotalLeftMs.value - CLOCK_TICK_MS,
      );
    }
  }, CLOCK_TICK_MS);
});

onBeforeUnmount(() => {
  if (clockTimer !== null) {
    window.clearInterval(clockTimer);
  }
  if (toastTimer !== null) {
    window.clearTimeout(toastTimer);
  }
  stopMatchTimer();
  wsClient.disconnect();
});
</script>

<template>
  <div class="app-root" :data-theme="theme">
    <!-- Minimalist top navigation bar -->
    <header class="nav-bar">
      <div class="nav-left">
        <span class="brand">Xiangqi Arena</span>

        <div class="nav-actions">
          <button
            v-if="!isMatching"
            class="nav-btn"
            :disabled="hasActiveRoom"
            @click="handleStartMatch"
          >
            匹配
          </button>
          <button v-else class="nav-btn active" @click="handleCancelMatch">
            取消匹配 {{ matchElapsedSec }}s
          </button>

          <div class="nav-pve-group">
            <select
              v-model.number="selectedAiDifficulty"
              class="nav-select"
              :disabled="isMatching || hasActiveRoom"
              aria-label="人机难度"
            >
              <option :value="AiDifficulty.EASY">入门</option>
              <option :value="AiDifficulty.MEDIUM">进阶</option>
              <option :value="AiDifficulty.MASTER">大师</option>
            </select>
            <button
              class="nav-btn"
              :disabled="isMatching || hasActiveRoom"
              @click="handleStartPvE"
            >
              人机
            </button>
          </div>

          <button
            class="nav-btn"
            :disabled="!snapshot || snapshot.state !== RoomState.PLAYING"
            @click="handleResign"
          >
            认输
          </button>

          <button class="nav-btn" @click="manualFlip = !manualFlip">翻转</button>

          <button
            class="nav-btn"
            :disabled="!exportableMatchId"
            @click="handleSaveReplay"
          >
            保存棋谱
          </button>
        </div>
      </div>

      <div class="nav-right">
        <span v-if="isMatching" class="nav-hint">
          预计 {{ matchEstimatedSec }}s
        </span>
        <button
          class="icon-btn"
          :title="theme === 'dark' ? '切换浅色' : '切换深色'"
          :aria-label="theme === 'dark' ? '切换浅色' : '切换深色'"
          @click="toggleTheme"
        >
          <!-- Sun icon (shown in dark mode) -->
          <svg
            v-if="theme === 'dark'"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.6"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <circle cx="12" cy="12" r="4" />
            <path
              d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M4.93 19.07l1.41-1.41M17.66 6.34l1.41-1.41"
            />
          </svg>
          <!-- Moon icon (shown in light mode) -->
          <svg
            v-else
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.6"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z" />
          </svg>
        </button>

        <button
          class="icon-btn"
          :class="{ active: sidebarVisible }"
          :title="sidebarVisible ? '隐藏侧栏' : '显示侧栏'"
          :aria-label="sidebarVisible ? '隐藏侧栏' : '显示侧栏'"
          @click="toggleSidebar"
        >
          <svg
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.6"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <rect x="3" y="4" width="18" height="16" rx="2" />
            <line x1="15" y1="4" x2="15" y2="20" />
          </svg>
        </button>
      </div>
    </header>

    <!-- Gentle banner only when actually disconnected or kicked -->
    <div v-if="showConnectionBanner" class="notice-bar">
      <span>{{ connNotice }}</span>
      <button
        v-if="connStatus === 'kicked'"
        class="notice-action"
        @click="activeDrawer = 'account'"
      >
        重新登录
      </button>
    </div>

    <div v-if="toastText" class="toast-pill">{{ toastText }}</div>

    <!-- Centered main play stage -->
    <main class="stage-wrap" @click.self="activeDrawer = null">
      <div class="board-column">
        <!-- Subtle status line above board -->
        <div class="status-line" :class="{ check: isCheck }">
          <span>{{ boardStatusText }}</span>
          <span v-if="snapshot?.room_id" class="room-tag">
            #{{ snapshot.room_id }}
          </span>
        </div>

        <!-- Top player bar + compact mini captured pieces (ref/3.jpg) -->
        <div class="player-bar" :class="{ active: topSeat.isTurn }">
          <div class="player-left">
            <div class="avatar-circle" :data-side="topSeat.side">
              {{ topSeat.sideLabel }}
            </div>
            <div class="player-info">
              <div class="player-name-row">
                <span class="player-name">{{ topSeat.nickname }}</span>
                <span
                  v-if="topSeat.seated"
                  class="presence-dot"
                  :class="{ online: topSeat.online }"
                />
              </div>
              <div class="captured-strip">
                <img
                  v-for="(pt, idx) in topSeat.capturedPieces"
                  :key="`top-cap-${idx}`"
                  :src="
                    handleCapturedImageSrc(
                      topSeat.capturedSkinId,
                      topSeat.capturedSide,
                      pt,
                    )
                  "
                  :alt="
                    pieceLabel(
                      topSeat.capturedSide,
                      pt,
                      pt === PieceType.HIDDEN,
                    )
                  "
                  class="captured-mini"
                  :class="{ hidden: pt === PieceType.HIDDEN }"
                />
              </div>
            </div>
          </div>

          <div v-if="snapshot && topSeat.seated" class="clock-area">
            <span v-if="isUnlimitedGame" class="unlimited-tag">不限时</span>
            <span v-else class="clock-text">
              {{ formatMs(topSeat.stepLeftMs) }} · {{ formatMs(topSeat.totalLeftMs) }}
            </span>
          </div>
        </div>

        <!-- Static-asset wooden Xiangqi/Jieqi canvas -->
        <div class="board-frame">
          <canvas
            ref="canvasRef"
            width="540"
            height="600"
            @click="handleBoardClick"
          />
        </div>

        <!-- Bottom player bar + compact mini captured pieces (ref/3.jpg) -->
        <div class="player-bar" :class="{ active: bottomSeat.isTurn }">
          <div class="player-left">
            <div class="avatar-circle" :data-side="bottomSeat.side">
              {{ bottomSeat.sideLabel }}
            </div>
            <div class="player-info">
              <div class="player-name-row">
                <span class="player-name">{{ bottomSeat.nickname }}</span>
                <span
                  v-if="bottomSeat.seated"
                  class="presence-dot"
                  :class="{ online: bottomSeat.online }"
                />
              </div>
              <div class="captured-strip">
                <img
                  v-for="(pt, idx) in bottomSeat.capturedPieces"
                  :key="`bot-cap-${idx}`"
                  :src="
                    handleCapturedImageSrc(
                      bottomSeat.capturedSkinId,
                      bottomSeat.capturedSide,
                      pt,
                    )
                  "
                  :alt="
                    pieceLabel(
                      bottomSeat.capturedSide,
                      pt,
                      pt === PieceType.HIDDEN,
                    )
                  "
                  class="captured-mini"
                  :class="{ hidden: pt === PieceType.HIDDEN }"
                />
              </div>
            </div>
          </div>

          <div v-if="snapshot && bottomSeat.seated" class="clock-area">
            <span v-if="isUnlimitedGame" class="unlimited-tag">不限时</span>
            <span v-else class="clock-text">
              {{ formatMs(bottomSeat.stepLeftMs) }} ·
              {{ formatMs(bottomSeat.totalLeftMs) }}
            </span>
          </div>
        </div>
      </div>
    </main>

    <!-- Transparent monochrome vector right sidebar (default visible) -->
    <nav
      v-if="sidebarVisible"
      class="vector-sidebar"
      aria-label="功能侧栏"
    >
      <button
        class="rail-item"
        :class="{ active: activeDrawer === 'account' }"
        @click="toggleDrawer('account')"
      >
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.6"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <circle cx="12" cy="8" r="4" />
          <path d="M4 20c1.5-3.8 4.8-5.5 8-5.5s6.5 1.7 8 5.5" />
        </svg>
        <span>账号</span>
      </button>

      <button
        class="rail-item"
        :class="{ active: activeDrawer === 'create' }"
        @click="toggleDrawer('create')"
      >
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.6"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <rect x="4" y="4" width="16" height="16" rx="3" />
          <line x1="12" y1="8" x2="12" y2="16" />
          <line x1="8" y1="12" x2="16" y2="12" />
        </svg>
        <span>建房</span>
      </button>

      <button
        class="rail-item"
        :class="{ active: activeDrawer === 'join' }"
        @click="toggleDrawer('join')"
      >
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.6"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path d="M15 3h4a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-4" />
          <polyline points="10 17 15 12 10 7" />
          <line x1="15" y1="12" x2="3" y2="12" />
        </svg>
        <span>进房</span>
      </button>

      <button
        class="rail-item"
        :class="{ active: activeDrawer === 'rank' }"
        @click="toggleDrawer('rank')"
      >
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.6"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <rect x="4" y="13" width="4" height="7" rx="1" />
          <rect x="10" y="6" width="4" height="14" rx="1" />
          <rect x="16" y="10" width="4" height="10" rx="1" />
        </svg>
        <span>排行</span>
      </button>

      <button
        class="rail-item"
        :class="{ active: activeDrawer === 'chat' }"
        @click="toggleDrawer('chat')"
      >
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.6"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path
            d="M21 11.5a8.38 8.38 0 0 1-.9 3.8 8.5 8.5 0 0 1-7.6 4.7 8.38 8.38 0 0 1-3.8-.9L3 21l1.9-5.7a8.38 8.38 0 0 1-.9-3.8 8.5 8.5 0 0 1 4.7-7.6 8.38 8.38 0 0 1 3.8-.9h.5a8.48 8.48 0 0 1 8 8v.5z"
          />
        </svg>
        <span>聊天</span>
      </button>

      <button
        class="rail-item"
        :class="{ active: activeDrawer === 'shop' }"
        @click="toggleDrawer('shop')"
      >
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.6"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path d="M6 2L3 6v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2V6l-3-4z" />
          <line x1="3" y1="6" x2="21" y2="6" />
          <path d="M16 10a4 4 0 0 1-8 0" />
        </svg>
        <span>商城</span>
      </button>
    </nav>

    <!-- Restrained translucent side drawer -->
    <aside v-if="activeDrawer" class="side-drawer">
      <div class="drawer-header">
        <span class="drawer-title">
          {{
            activeDrawer === 'account'
              ? '账号'
              : activeDrawer === 'create'
                ? '创建房间'
                : activeDrawer === 'join'
                  ? '加入房间'
                  : activeDrawer === 'rank'
                    ? 'ELO 排行'
                    : activeDrawer === 'chat'
                      ? '聊天'
                      : '积分商城'
          }}
        </span>
        <button
          class="drawer-close"
          aria-label="关闭抽屉"
          @click="activeDrawer = null"
        >
          ×
        </button>
      </div>

      <!-- Account drawer -->
      <div v-if="activeDrawer === 'account'" class="drawer-body">
        <div v-if="loggedIn" class="profile-summary">
          <div class="profile-row">
            <span class="label">昵称</span>
            <strong>{{ myNickname }}</strong>
          </div>
          <div class="profile-row">
            <span class="label">段位</span>
            <span>{{ myRankTitle }}</span>
          </div>
          <div class="profile-row">
            <span class="label">ELO</span>
            <strong>{{ myElo }}</strong>
          </div>
          <div class="profile-row">
            <span class="label">战绩</span>
            <span>{{ myWins }} 胜 {{ myLosses }} 负</span>
          </div>
          <div class="profile-row">
            <span class="label">积分</span>
            <strong>{{ myPoints }}</strong>
          </div>
        </div>
        <div class="form-stack">
          <input
            v-model="nicknameInput"
            class="field-input"
            placeholder="输入昵称"
            @keyup.enter="handleLogin"
          />
          <button class="solid-btn" @click="handleLogin">
            {{ loggedIn ? '切换账号' : '登录' }}
          </button>
        </div>
      </div>

      <!-- Create room drawer -->
      <div v-else-if="activeDrawer === 'create'" class="drawer-body">
        <p class="drawer-desc">创建手动对局房间（执红先手），将房间号发给好友即可对弈。</p>
        <div class="form-stack">
          <input
            v-model="createRoomIdInput"
            class="field-input"
            placeholder="房间号（留空自动生成）"
            @keyup.enter="handleCreateRoom"
          />
          <button
            class="solid-btn"
            :disabled="isMatching"
            @click="handleCreateRoom"
          >
            创建房间
          </button>
        </div>
      </div>

      <!-- Join room drawer -->
      <div v-else-if="activeDrawer === 'join'" class="drawer-body">
        <p class="drawer-desc">输入好友分享的房间号加入对局（执黑后手）。</p>
        <div class="form-stack">
          <input
            v-model="joinRoomIdInput"
            class="field-input"
            placeholder="输入房间号"
            @keyup.enter="handleJoinRoom"
          />
          <button
            class="solid-btn"
            :disabled="isMatching"
            @click="handleJoinRoom"
          >
            加入房间
          </button>
        </div>
      </div>

      <!-- Leaderboard drawer -->
      <div v-else-if="activeDrawer === 'rank'" class="drawer-body">
        <div class="drawer-toolbar">
          <span class="muted-text">
            {{ selfRank > 0 ? `我的排名：第 ${selfRank} 名` : '实时榜单' }}
          </span>
          <button
            class="ghost-btn"
            :disabled="!loggedIn"
            @click="requestLeaderboard"
          >
            刷新
          </button>
        </div>
        <table class="rank-table">
          <thead>
            <tr>
              <th>#</th>
              <th>棋手</th>
              <th>ELO</th>
              <th>胜/负</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!leaderboardEntries.length">
              <td colspan="4" class="empty-cell">暂无数据</td>
            </tr>
            <tr
              v-for="entry in leaderboardEntries"
              :key="entry.uid"
              :class="{ self: entry.uid === myUid }"
            >
              <td>{{ entry.rank }}</td>
              <td>{{ entry.nickname }}</td>
              <td><strong>{{ entry.elo }}</strong></td>
              <td>{{ entry.wins }}/{{ entry.losses }}</td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- Chat drawer -->
      <div v-else-if="activeDrawer === 'chat'" class="drawer-body chat-body">
        <div class="segmented">
          <button
            class="seg-btn"
            :class="{ active: activeChatChannel === ChatChannel.WORLD }"
            @click="activeChatChannel = ChatChannel.WORLD"
          >
            世界
          </button>
          <button
            class="seg-btn"
            :class="{ active: activeChatChannel === ChatChannel.ROOM }"
            :disabled="!hasActiveRoom"
            @click="activeChatChannel = ChatChannel.ROOM"
          >
            房间
          </button>
        </div>

        <ul class="chat-feed">
          <li v-if="!visibleChatMessages.length" class="empty-cell">
            暂无消息
          </li>
          <li
            v-for="(msg, idx) in visibleChatMessages"
            :key="`${msg.sent_at_ms}-${idx}`"
          >
            <span class="chat-meta">{{ formatTimeMs(msg.sent_at_ms) }}</span>
            <strong>{{ msg.sender_nickname }}：</strong>
            <span>{{ msg.content }}</span>
          </li>
        </ul>

        <div class="chat-compose">
          <input
            v-model="chatInput"
            class="field-input"
            :disabled="!loggedIn"
            placeholder="输入消息..."
            @keyup.enter="handleSendChat"
          />
          <button
            class="solid-btn compact"
            :disabled="!loggedIn"
            @click="handleSendChat"
          >
            发送
          </button>
        </div>
      </div>

      <!-- Shop drawer -->
      <div v-else-if="activeDrawer === 'shop'" class="drawer-body">
        <div class="drawer-toolbar">
          <span class="muted-text">积分：<strong>{{ myPoints }}</strong></span>
          <button class="ghost-btn" :disabled="!loggedIn" @click="requestShopList">
            刷新
          </button>
        </div>

        <div class="segmented">
          <button
            class="seg-btn"
            :class="{ active: shopCategory === SkinCategory.UNSPECIFIED }"
            @click="shopCategory = SkinCategory.UNSPECIFIED"
          >
            全部
          </button>
          <button
            class="seg-btn"
            :class="{ active: shopCategory === SkinCategory.BOARD }"
            @click="shopCategory = SkinCategory.BOARD"
          >
            棋盘
          </button>
          <button
            class="seg-btn"
            :class="{ active: shopCategory === SkinCategory.PIECE }"
            @click="shopCategory = SkinCategory.PIECE"
          >
            棋子
          </button>
        </div>

        <div class="shop-list">
          <div
            v-for="item in visibleShopItems"
            :key="item.skin_id"
            class="shop-row"
            :class="{ equipped: item.equipped }"
          >
            <img
              :src="getSkinPreviewImageUrl(item.skin_id)"
              :alt="item.name"
              class="shop-thumb"
              :class="{ round: item.category === SkinCategory.PIECE }"
            />
            <div class="shop-info">
              <div class="shop-name">{{ item.name }}</div>
              <div class="shop-price">
                {{ item.price_points === 0 ? '免费' : `${item.price_points} 积分` }}
              </div>
            </div>
            <div class="shop-action">
              <span v-if="item.equipped" class="equipped-text">使用中</span>
              <button
                v-else-if="item.owned"
                class="ghost-btn"
                @click="handleEquipSkin(item.skin_id)"
              >
                装备
              </button>
              <button
                v-else
                class="solid-btn compact"
                :disabled="myPoints < item.price_points"
                @click="handleBuySkin(item.skin_id)"
              >
                兑换
              </button>
            </div>
          </div>
        </div>
      </div>
    </aside>
  </div>
</template>

<style scoped>
.app-root {
  --bg-page: #121316;
  --bg-nav: rgba(18, 19, 22, 0.9);
  --bg-surface: #1a1c20;
  --bg-drawer: rgba(24, 26, 31, 0.92);
  --bg-input: #14161a;
  --bg-hover: rgba(255, 255, 255, 0.06);
  --bg-active: rgba(255, 255, 255, 0.11);
  --border-subtle: rgba(255, 255, 255, 0.08);
  --border-strong: rgba(255, 255, 255, 0.16);
  --text-primary: #e4e5e7;
  --text-secondary: #9ba0a9;
  --text-muted: #6f747d;
  --icon-color: #a1a5ae;
  --icon-hover: #f3f4f6;
  --solid-bg: #e4e5e7;
  --solid-text: #121316;
  --check-accent: #c9584f;

  min-height: 100vh;
  background: var(--bg-page);
  color: var(--text-primary);
  font-family: system-ui, -apple-system, 'PingFang SC', 'Microsoft YaHei', sans-serif;
  display: flex;
  flex-direction: column;
  transition: background-color 0.2s ease, color 0.2s ease;
}

.app-root[data-theme='light'] {
  --bg-page: #f5f4f0;
  --bg-nav: rgba(245, 244, 240, 0.92);
  --bg-surface: #ffffff;
  --bg-drawer: rgba(255, 255, 255, 0.94);
  --bg-input: #f2f1ed;
  --bg-hover: rgba(0, 0, 0, 0.05);
  --bg-active: rgba(0, 0, 0, 0.09);
  --border-subtle: rgba(0, 0, 0, 0.08);
  --border-strong: rgba(0, 0, 0, 0.16);
  --text-primary: #18191c;
  --text-secondary: #555961;
  --text-muted: #7c818a;
  --icon-color: #555961;
  --icon-hover: #111315;
  --solid-bg: #1d1f24;
  --solid-text: #f5f4f0;
  --check-accent: #a6342c;
}

/* Minimalist top bar (50px) */
.nav-bar {
  height: 50px;
  padding: 0 20px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-nav);
  backdrop-filter: blur(10px);
  position: sticky;
  top: 0;
  z-index: 20;
}

.nav-left {
  display: flex;
  align-items: center;
  gap: 18px;
  min-width: 0;
  overflow-x: auto;
}

.brand {
  font-size: 14px;
  font-weight: 600;
  letter-spacing: 0.04em;
  color: var(--text-primary);
  white-space: nowrap;
}

.nav-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}

.nav-pve-group {
  display: inline-flex;
  align-items: center;
  border: 1px solid var(--border-subtle);
  border-radius: 6px;
  overflow: hidden;
}

.nav-pve-group .nav-btn {
  border: none;
  border-radius: 0;
  border-left: 1px solid var(--border-subtle);
}

.nav-select {
  height: 30px;
  padding: 0 8px;
  border: none;
  background: transparent;
  color: var(--text-secondary);
  font-size: 13px;
  cursor: pointer;
  outline: none;
}

.nav-select option {
  background: var(--bg-surface);
  color: var(--text-primary);
}

.nav-btn {
  height: 30px;
  padding: 0 11px;
  border-radius: 6px;
  border: 1px solid var(--border-subtle);
  background: transparent;
  color: var(--text-primary);
  font-size: 13px;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 0.15s ease, border-color 0.15s ease;
}

.nav-btn:hover:not(:disabled) {
  background: var(--bg-hover);
  border-color: var(--border-strong);
}

.nav-btn.active {
  background: var(--bg-active);
  border-color: var(--border-strong);
}

.nav-btn:disabled {
  opacity: 0.35;
  cursor: not-allowed;
}

.nav-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.nav-hint {
  font-size: 12px;
  color: var(--text-muted);
  margin-right: 4px;
}

.icon-btn {
  width: 32px;
  height: 32px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid transparent;
  border-radius: 6px;
  background: transparent;
  color: var(--icon-color);
  cursor: pointer;
  transition: color 0.15s ease, background-color 0.15s ease;
}

.icon-btn svg {
  width: 18px;
  height: 18px;
}

.icon-btn:hover {
  color: var(--icon-hover);
  background: var(--bg-hover);
}

.icon-btn.active {
  color: var(--icon-hover);
}

/* Gentle disconnect/kicked notice & ephemeral toast */
.notice-bar {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 6px 16px;
  font-size: 12px;
  color: var(--text-secondary);
  background: var(--bg-surface);
  border-bottom: 1px solid var(--border-subtle);
}

.notice-action {
  padding: 2px 8px;
  border-radius: 4px;
  border: 1px solid var(--border-strong);
  background: transparent;
  color: var(--text-primary);
  font-size: 12px;
  cursor: pointer;
}

.toast-pill {
  position: fixed;
  top: 62px;
  left: 50%;
  transform: translateX(-50%);
  padding: 6px 14px;
  border-radius: 999px;
  background: var(--bg-drawer);
  border: 1px solid var(--border-strong);
  color: var(--text-primary);
  font-size: 12px;
  z-index: 40;
  pointer-events: none;
}

/* Centered main board stage */
.stage-wrap {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 14px 72px 22px 20px;
}

.board-column {
  width: min(540px, 100%);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.status-line {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12px;
  color: var(--text-secondary);
  padding: 0 2px;
  min-height: 18px;
}

.status-line.check {
  color: var(--check-accent);
  font-weight: 500;
}

.room-tag {
  color: var(--text-muted);
  font-variant-numeric: tabular-nums;
}

/* Compact top & bottom player bars with mini captured piece strip (ref/3.jpg) */
.player-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 7px 10px;
  border-radius: 8px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  transition: border-color 0.15s ease;
}

.player-bar.active {
  border-color: var(--border-strong);
}

.player-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  flex: 1;
}

.avatar-circle {
  width: 34px;
  height: 34px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 14px;
  font-weight: 600;
  flex-shrink: 0;
  background: var(--bg-hover);
  border: 1px solid var(--border-strong);
  color: var(--text-primary);
}

.avatar-circle[data-side='1'] {
  color: #c2554a;
}

.player-info {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
  flex: 1;
}

.player-name-row {
  display: flex;
  align-items: center;
  gap: 6px;
}

.player-name {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.presence-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--text-muted);
  flex-shrink: 0;
}

.presence-dot.online {
  background: #6c9a76;
}

.captured-strip {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 2px;
  min-height: 22px;
}

.captured-mini {
  width: 22px;
  height: 22px;
  display: block;
  object-fit: contain;
  user-select: none;
}

.captured-mini.hidden {
  filter: brightness(0.62) saturate(0.55);
  opacity: 0.82;
}

.clock-area {
  flex-shrink: 0;
  font-size: 12px;
  color: var(--text-secondary);
  font-variant-numeric: tabular-nums;
}

.unlimited-tag {
  color: var(--text-muted);
  font-size: 12px;
}

.clock-text {
  font-weight: 500;
  letter-spacing: 0.02em;
}

.board-frame {
  width: 100%;
  display: flex;
  justify-content: center;
}

.board-frame canvas {
  display: block;
  width: 100% !important;
  height: auto !important;
  border-radius: 6px;
  cursor: pointer;
  box-shadow: 0 12px 34px rgba(0, 0, 0, 0.35);
}

/* Transparent monochrome vector right sidebar */
.vector-sidebar {
  position: fixed;
  right: 12px;
  top: 50%;
  transform: translateY(-50%);
  display: flex;
  flex-direction: column;
  gap: 8px;
  background: transparent;
  border: none;
  box-shadow: none;
  z-index: 30;
}

.rail-item {
  width: 48px;
  padding: 7px 4px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 3px;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--icon-color);
  font-size: 11px;
  cursor: pointer;
  transition: color 0.15s ease, background-color 0.15s ease;
}

.rail-item svg {
  width: 20px;
  height: 20px;
}

.rail-item:hover {
  color: var(--icon-hover);
  background: var(--bg-hover);
}

.rail-item.active {
  color: var(--icon-hover);
  background: var(--bg-active);
}

/* Translucent floating drawer beside the right sidebar */
.side-drawer {
  position: fixed;
  top: 64px;
  right: 72px;
  bottom: 20px;
  width: min(320px, calc(100vw - 92px));
  display: flex;
  flex-direction: column;
  background: var(--bg-drawer);
  border: 1px solid var(--border-subtle);
  border-radius: 10px;
  backdrop-filter: blur(14px);
  box-shadow: 0 14px 40px rgba(0, 0, 0, 0.28);
  z-index: 25;
  overflow: hidden;
}

.drawer-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 14px;
  border-bottom: 1px solid var(--border-subtle);
}

.drawer-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
}

.drawer-close {
  width: 26px;
  height: 26px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 18px;
  line-height: 1;
  cursor: pointer;
}

.drawer-close:hover {
  color: var(--text-primary);
  background: var(--bg-hover);
}

.drawer-body {
  flex: 1;
  padding: 14px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.drawer-desc {
  margin: 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--text-secondary);
}

.drawer-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12px;
}

.muted-text {
  color: var(--text-secondary);
}

.profile-summary {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
  font-size: 13px;
}

.profile-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.profile-row .label {
  color: var(--text-muted);
  font-size: 12px;
}

.form-stack {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.field-input {
  width: 100%;
  box-sizing: border-box;
  height: 34px;
  padding: 0 10px;
  border-radius: 6px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-input);
  color: var(--text-primary);
  font-size: 13px;
  outline: none;
}

.field-input:focus {
  border-color: var(--border-strong);
}

.solid-btn {
  height: 34px;
  padding: 0 14px;
  border-radius: 6px;
  border: none;
  background: var(--solid-bg);
  color: var(--solid-text);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
}

.solid-btn.compact {
  height: 30px;
  padding: 0 10px;
  font-size: 12px;
}

.solid-btn:disabled {
  opacity: 0.35;
  cursor: not-allowed;
}

.ghost-btn {
  height: 28px;
  padding: 0 10px;
  border-radius: 6px;
  border: 1px solid var(--border-subtle);
  background: transparent;
  color: var(--text-primary);
  font-size: 12px;
  cursor: pointer;
}

.ghost-btn:hover:not(:disabled) {
  background: var(--bg-hover);
  border-color: var(--border-strong);
}

.ghost-btn:disabled {
  opacity: 0.35;
  cursor: not-allowed;
}

.segmented {
  display: flex;
  gap: 4px;
  padding: 3px;
  border-radius: 7px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
}

.seg-btn {
  flex: 1;
  height: 26px;
  border: none;
  border-radius: 5px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  cursor: pointer;
}

.seg-btn.active {
  background: var(--bg-active);
  color: var(--text-primary);
  font-weight: 500;
}

.seg-btn:disabled {
  opacity: 0.35;
  cursor: not-allowed;
}

.rank-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
}

.rank-table th,
.rank-table td {
  padding: 7px 6px;
  text-align: left;
  border-bottom: 1px solid var(--border-subtle);
}

.rank-table th {
  color: var(--text-muted);
  font-weight: 500;
}

.rank-table tr.self {
  background: var(--bg-hover);
}

.empty-cell {
  text-align: center;
  color: var(--text-muted);
  padding: 18px 0;
  font-size: 12px;
}

.chat-body {
  height: 100%;
}

.chat-feed {
  flex: 1;
  list-style: none;
  margin: 0;
  padding: 8px 10px;
  overflow-y: auto;
  border-radius: 8px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
  font-size: 12px;
  line-height: 1.6;
}

.chat-meta {
  color: var(--text-muted);
  font-size: 11px;
  margin-right: 5px;
}

.chat-compose {
  display: flex;
  gap: 6px;
}

.shop-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.shop-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 10px;
  border-radius: 8px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
}

.shop-row.equipped {
  border-color: var(--border-strong);
}

.shop-thumb {
  width: 40px;
  height: 44px;
  object-fit: cover;
  border-radius: 4px;
  flex-shrink: 0;
}

.shop-thumb.round {
  width: 40px;
  height: 40px;
  object-fit: contain;
  border-radius: 50%;
}

.shop-info {
  flex: 1;
  min-width: 0;
}

.shop-name {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-primary);
}

.shop-price {
  font-size: 11px;
  color: var(--text-muted);
  margin-top: 2px;
}

.equipped-text {
  font-size: 11px;
  color: var(--text-secondary);
}

@media (max-width: 680px) {
  .stage-wrap {
    padding: 12px 60px 18px 10px;
  }
  .vector-sidebar {
    right: 6px;
  }
  .side-drawer {
    right: 60px;
  }
}
</style>
