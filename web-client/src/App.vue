<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import {
  BoardRenderer,
  getPieceAssetUrl,
  getSkinPreviewImageUrl,
} from './game/boardRenderer';
import { soundEngine } from './game/sound';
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
  type VisiblePiece,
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

const CANVAS_LOGICAL_WIDTH = 630;
const CANVAS_LOGICAL_HEIGHT = 700;

const DEFAULT_ELO = 1200;
const DEFAULT_MATCH_ESTIMATED_SEC = 8;
const SECONDS_PER_MINUTE = 60;
const CLOCK_TICK_MS = 1_000;
const MAX_CHAT_HISTORY = 80;
const LEADERBOARD_TOP_N = 20;
const TOAST_DURATION_MS = 2_800;
const RANDOM_NICK_MIN = 1000;
const RANDOM_NICK_SPAN = 9000;

interface DifficultyOption {
  value: AiDifficultyValue;
  label: string;
}

const AI_DIFFICULTY_OPTIONS: readonly DifficultyOption[] = [
  { value: AiDifficulty.EASY, label: '入门' },
  { value: AiDifficulty.MEDIUM, label: '进阶' },
  { value: AiDifficulty.MASTER, label: '大师' },
];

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
const isFullscreen = ref(false);
const isMuted = ref(soundEngine.isMuted());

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
const pendingNewPvE = ref(false);
const shopCategory = ref<SkinCategoryValue>(SkinCategory.UNSPECIFIED);
const shopItems = ref<SkinItem[]>([]);
const pendingOrderNos = ref<Record<number, string>>({});

const isMatching = ref(false);
const matchElapsedSec = ref(0);
const matchEstimatedSec = ref(DEFAULT_MATCH_ESTIMATED_SEC);

const createRoomIdInput = ref('');
const joinRoomIdInput = ref('');

interface PendingOptimisticMove {
  from: Position;
  to: Position;
  piece: VisiblePiece;
}

const snapshot = ref<RoomSnapshot | null>(null);
const lastMatchId = ref<string>('');
const selectedPos = ref<Position | null>(null);
const pendingOptimisticMove = ref<PendingOptimisticMove | null>(null);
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

function toggleSound(): void {
  isMuted.value = soundEngine.toggleMuted();
  showToast(isMuted.value ? '已静音' : '音效已开启');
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

function enterFullscreen(): void {
  isFullscreen.value = true;
  activeDrawer.value = null;
  const el = document.documentElement;
  if (typeof el.requestFullscreen === 'function' && !document.fullscreenElement) {
    void el.requestFullscreen().catch(() => {
      // Fallback gracefully to full-viewport CSS focus mode.
    });
  }
}

function exitFullscreen(): void {
  isFullscreen.value = false;
  if (
    document.fullscreenElement &&
    typeof document.exitFullscreen === 'function'
  ) {
    void document.exitFullscreen().catch(() => {
      // Ignore exitFullscreen rejection.
    });
  }
}

function toggleFullscreen(): void {
  if (isFullscreen.value) {
    exitFullscreen();
  } else {
    enterFullscreen();
  }
}

function handleFullscreenChange(): void {
  if (!document.fullscreenElement && isFullscreen.value) {
    isFullscreen.value = false;
  }
}

function handleWindowKeyDown(ev: KeyboardEvent): void {
  if (ev.key === 'Escape' && isFullscreen.value) {
    exitFullscreen();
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

const isPvERoom = computed(() => {
  if (!snapshot.value) return false;
  return (
    snapshot.value.room_id.startsWith('PVE-') ||
    snapshot.value.red_player.uid < 0 ||
    snapshot.value.black_player.uid < 0
  );
});

const canUndo = computed(
  () =>
    snapshot.value !== null &&
    snapshot.value.state === RoomState.PLAYING &&
    isPvERoom.value &&
    snapshot.value.move_count > 0,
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

interface CapturedItem {
  type: PieceTypeValue;
  wasHidden: boolean;
}

interface SeatBarData {
  side: SideValue;
  sideLabel: string;
  nickname: string;
  online: boolean;
  seated: boolean;
  isTurn: boolean;
  stepLeftMs: number;
  totalLeftMs: number;
  capturedItems: CapturedItem[];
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
  const rawCaptured = snap
    ? isRed
      ? snap.red_captured || []
      : snap.black_captured || []
    : [];
  const rawHiddenFlags = snap
    ? isRed
      ? snap.red_captured_hidden || []
      : snap.black_captured_hidden || []
    : [];
  const capturedItems: CapturedItem[] = rawCaptured.map((pt, idx) => ({
    type: pt,
    wasHidden: Boolean(rawHiddenFlags[idx] || pt === PieceType.HIDDEN),
  }));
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
    capturedItems,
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
    return loggedIn.value
      ? '选择「匹配」或右侧「新对局」开始对弈'
      : '请在右侧「账号」登录开始对局';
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
  () =>
    connStatus.value === 'kicked' ||
    (connStatus.value === 'disconnected' && connNotice.value !== ''),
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

const displayPieces = computed<VisiblePiece[]>(() => {
  const base = snapshot.value?.pieces ?? [];
  const opt = pendingOptimisticMove.value;
  if (!opt) return base;
  const next = base.filter(
    (p) =>
      !(p.row === opt.from.row && p.col === opt.from.col) &&
      !(p.row === opt.to.row && p.col === opt.to.col),
  );
  next.push({
    ...opt.piece,
    row: opt.to.row,
    col: opt.to.col,
  });
  return next;
});

function redrawBoard(): void {
  if (!renderer) return;
  if (!snapshot.value) {
    renderer.drawEmptyBoard(perspective.value, activeBoardSkinId.value);
    return;
  }
  renderer.render({
    pieces: displayPieces.value,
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
      pendingNewPvE.value = false;
      pendingOptimisticMove.value = null;
      stopMatchTimer();
    }
    if (env.cmd === CmdId.SHOP_BUY_REQ || env.cmd === CmdId.SHOP_BUY_RESP) {
      pendingOrderNos.value = {};
    }
    if (
      (env.cmd === CmdId.MOVE_BROADCAST || env.cmd === CmdId.MOVE_REQ) &&
      pendingOptimisticMove.value
    ) {
      const rejected = pendingOptimisticMove.value;
      pendingOptimisticMove.value = null;
      renderer?.rollbackOptimisticMove({
        from: rejected.from,
        to: rejected.to,
        side: rejected.piece.side,
        type: rejected.piece.type,
        isHidden: rejected.piece.is_hidden,
      });
      redrawBoard();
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
      pendingNewPvE.value = false;
      pendingOptimisticMove.value = null;
      stopMatchTimer();
      lastMove.value = null;
      isCheck.value = false;
      lastSettlement.value = null;
      roomMessages.value = [];
      renderer?.cancelAnimations();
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
      const prevMoveCount = snapshot.value?.move_count ?? 0;
      const isNewRoom =
        !snapshot.value || snapshot.value.room_id !== snap.room_id;
      const isUndoReset = !isNewRoom && snap.move_count < prevMoveCount;
      snapshot.value = snap;
      pendingOptimisticMove.value = null;
      if (snap.match_id) {
        lastMatchId.value = snap.match_id;
      }
      selectedPos.value = null;
      syncClocksFromSnapshot(snap);
      if (isNewRoom || isUndoReset) {
        renderer?.cancelAnimations();
        lastMove.value = null;
        isCheck.value = false;
      }
      if (isNewRoom) {
        roomMessages.value = [];
        lastSettlement.value = null;
        if (activeDrawer.value === 'create' || activeDrawer.value === 'join') {
          activeDrawer.value = null;
        }
      } else if (isUndoReset) {
        soundEngine.playSelect();
        showToast('已悔棋');
      }
      if (snap.state !== RoomState.PLAYING) {
        isCheck.value = false;
      }
      redrawBoard();
      break;
    }

    case CmdId.MOVE_BROADCAST: {
      const bc = env.payload as MoveBroadcast;
      const movedPiece = bc.snapshot.pieces.find(
        (p) => p.row === bc.move.to.row && p.col === bc.move.to.col,
      );
      const opt = pendingOptimisticMove.value;
      const matchedOptimistic =
        opt !== null &&
        bc.actor_uid === myUid.value &&
        opt.from.row === bc.move.from.row &&
        opt.from.col === bc.move.from.col &&
        opt.to.row === bc.move.to.row &&
        opt.to.col === bc.move.to.col;
      pendingOptimisticMove.value = null;

      if (movedPiece && renderer) {
        if (matchedOptimistic) {
          renderer.confirmOptimisticMove({
            from: bc.move.from,
            to: bc.move.to,
            side: movedPiece.side,
            finalType: movedPiece.type,
            revealed: bc.revealed,
            finalIsHidden: movedPiece.is_hidden,
          });
        } else {
          renderer.animateMove({
            from: bc.move.from,
            to: bc.move.to,
            side: movedPiece.side,
            finalType: movedPiece.type,
            revealed: bc.revealed,
            finalIsHidden: movedPiece.is_hidden,
          });
        }
      }

      snapshot.value = bc.snapshot;
      if (bc.snapshot.match_id) {
        lastMatchId.value = bc.snapshot.match_id;
      }
      lastMove.value = bc.move;
      selectedPos.value = null;
      isCheck.value = bc.is_check;
      syncClocksFromSnapshot(bc.snapshot);
      redrawBoard();

      if (bc.captured) {
        soundEngine.playCapture();
      } else {
        soundEngine.playMove();
      }
      if (bc.is_check) {
        soundEngine.playCheck();
      }
      break;
    }

    case CmdId.GAME_OVER_NOTIFY: {
      const over = env.payload as GameOverNotify;
      pendingOptimisticMove.value = null;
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
      if (pendingNewPvE.value) {
        pendingNewPvE.value = false;
        handleStartPvE();
      }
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
      pendingNewPvE.value = false;
      pendingOptimisticMove.value = null;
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
      pendingNewPvE.value = false;
      pendingOptimisticMove.value = null;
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
  if (isFullscreen.value) {
    exitFullscreen();
  }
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

function handleNewPvEGame(): void {
  if (!ensureLoggedIn()) return;
  if (isMatching.value) {
    showToast('请先取消当前匹配');
    return;
  }
  if (!hasActiveRoom.value) {
    handleStartPvE();
    return;
  }
  if (isPvERoom.value && snapshot.value) {
    pendingNewPvE.value = true;
    wsClient.send(CmdId.RESIGN_REQ, { room_id: snapshot.value.room_id });
    return;
  }
  showToast('排位对局进行中，请先结束当前对局');
}

function handleUndo(): void {
  if (!snapshot.value || !canUndo.value) return;
  wsClient.send(CmdId.UNDO_REQ, { room_id: snapshot.value.room_id });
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
  pendingNewPvE.value = false;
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
  if (pendingOptimisticMove.value) return;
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
    if (
      selectedPos.value &&
      selectedPos.value.row === pos.row &&
      selectedPos.value.col === pos.col
    ) {
      selectedPos.value = null;
      redrawBoard();
      return;
    }
    selectedPos.value = pos;
    soundEngine.playSelect();
    redrawBoard();
    return;
  }

  if (selectedPos.value) {
    const from = { ...selectedPos.value };
    const to = { ...pos };
    const movingPiece = snapshot.value.pieces.find(
      (p) => p.row === from.row && p.col === from.col,
    );
    if (!movingPiece) {
      selectedPos.value = null;
      redrawBoard();
      return;
    }
    selectedPos.value = null;
    pendingOptimisticMove.value = {
      from,
      to,
      piece: { ...movingPiece },
    };
    renderer.startOptimisticMove({
      from,
      to,
      side: movingPiece.side,
      type: movingPiece.type,
      isHidden: movingPiece.is_hidden,
    });
    redrawBoard();
    wsClient.send(CmdId.MOVE_REQ, {
      room_id: snapshot.value.room_id,
      from,
      to,
    });
  }
}

function capturedPieceTitle(side: SideValue, item: CapturedItem): string {
  if (item.type === PieceType.HIDDEN) {
    return '暗吃（未知）';
  }
  const label = pieceLabel(side, item.type, false);
  return item.wasHidden ? `暗吃：${label}` : label;
}

function handleCapturedImageSrc(
  skinId: number,
  side: SideValue,
  pieceType: PieceTypeValue,
): string {
  return getPieceAssetUrl(
    skinId,
    side,
    pieceType,
    pieceType === PieceType.HIDDEN,
  );
}

watch([activeBoardSkinId, redPieceSkinId, blackPieceSkinId], () => {
  renderer?.preloadSkin(
    activeBoardSkinId.value,
    redPieceSkinId.value,
    blackPieceSkinId.value,
  );
  redrawBoard();
});

watch(perspective, () => {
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
    renderer.preloadSkin(
      activeBoardSkinId.value,
      redPieceSkinId.value,
      blackPieceSkinId.value,
    );
    renderer.drawEmptyBoard(Side.RED, activeBoardSkinId.value);
  }

  document.addEventListener('fullscreenchange', handleFullscreenChange);
  window.addEventListener('keydown', handleWindowKeyDown);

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
  document.removeEventListener('fullscreenchange', handleFullscreenChange);
  window.removeEventListener('keydown', handleWindowKeyDown);
  renderer?.destroy();
  renderer = null;
  wsClient.disconnect();
});
</script>

<template>
  <div
    class="app-root"
    :class="{ 'is-fullscreen': isFullscreen }"
    :data-theme="theme"
  >
    <!-- Ultra-minimal top navigation bar -->
    <header v-if="!isFullscreen" class="nav-bar">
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
    <div v-if="showConnectionBanner && !isFullscreen" class="notice-bar">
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

    <!-- Centered main play stage: enlarged board + close-by right action toolbar -->
    <main class="stage-wrap" @click.self="activeDrawer = null">
      <div class="stage-play-area">
        <div class="board-column">
          <!-- Subtle status line above board (no room tag) -->
          <div class="status-line" :class="{ check: isCheck }">
            <span>{{ boardStatusText }}</span>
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
                    v-for="(item, idx) in topSeat.capturedItems"
                    :key="`top-cap-${idx}`"
                    :src="
                      handleCapturedImageSrc(
                        topSeat.capturedSkinId,
                        topSeat.capturedSide,
                        item.type,
                      )
                    "
                    :alt="
                      pieceLabel(
                        topSeat.capturedSide,
                        item.type,
                        item.type === PieceType.HIDDEN,
                      )
                    "
                    :title="capturedPieceTitle(topSeat.capturedSide, item)"
                    class="captured-mini"
                    :class="{ 'was-hidden': item.wasHidden }"
                  />
                </div>
              </div>
            </div>

            <div
              v-if="snapshot && topSeat.seated && !isUnlimitedGame"
              class="clock-area"
            >
              <span class="clock-text">
                {{ formatMs(topSeat.stepLeftMs) }} ·
                {{ formatMs(topSeat.totalLeftMs) }}
              </span>
            </div>
          </div>

          <!-- Enlarged static-asset wooden Xiangqi/Jieqi canvas -->
          <div class="board-frame">
            <canvas
              ref="canvasRef"
              :width="CANVAS_LOGICAL_WIDTH"
              :height="CANVAS_LOGICAL_HEIGHT"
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
                    v-for="(item, idx) in bottomSeat.capturedItems"
                    :key="`bot-cap-${idx}`"
                    :src="
                      handleCapturedImageSrc(
                        bottomSeat.capturedSkinId,
                        bottomSeat.capturedSide,
                        item.type,
                      )
                    "
                    :alt="
                      pieceLabel(
                        bottomSeat.capturedSide,
                        item.type,
                        item.type === PieceType.HIDDEN,
                      )
                    "
                    :title="capturedPieceTitle(bottomSeat.capturedSide, item)"
                    class="captured-mini"
                    :class="{ 'was-hidden': item.wasHidden }"
                  />
                </div>
              </div>
            </div>

            <div
              v-if="snapshot && bottomSeat.seated && !isUnlimitedGame"
              class="clock-area"
            >
              <span class="clock-text">
                {{ formatMs(bottomSeat.stepLeftMs) }} ·
                {{ formatMs(bottomSeat.totalLeftMs) }}
              </span>
            </div>
          </div>
        </div>

        <!-- Dedicated minimalist action column flush to the right of the board -->
        <aside class="board-toolbar" aria-label="对局功能栏">
          <div class="difficulty-group" role="group" aria-label="难度选择">
            <span class="toolbar-group-label">难度</span>
            <button
              v-for="opt in AI_DIFFICULTY_OPTIONS"
              :key="opt.value"
              class="diff-pill"
              :class="{ active: selectedAiDifficulty === opt.value }"
              @click="selectedAiDifficulty = opt.value"
            >
              {{ opt.label }}
            </button>
          </div>

          <div class="toolbar-divider" />

          <button
            class="tool-btn"
            :disabled="isMatching"
            title="按当前难度开始新的人机对局"
            @click="handleNewPvEGame"
          >
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.6"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <circle cx="12" cy="12" r="9" />
              <line x1="12" y1="8" x2="12" y2="16" />
              <line x1="8" y1="12" x2="16" y2="12" />
            </svg>
            <span>新对局</span>
          </button>

          <button
            class="tool-btn"
            :disabled="!canUndo"
            title="人机悔棋"
            @click="handleUndo"
          >
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.6"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <polyline points="9 14 4 9 9 4" />
              <path d="M20 20v-7a4 4 0 0 0-4-4H4" />
            </svg>
            <span>悔棋</span>
          </button>

          <button
            class="tool-btn"
            :disabled="!snapshot || snapshot.state !== RoomState.PLAYING"
            title="认输"
            @click="handleResign"
          >
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.6"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <path d="M4 15s1-1 4-1 5 2 8 2 4-1 4-1V3s-1 1-4 1-5-2-8-2-4 1-4 1z" />
              <line x1="4" y1="22" x2="4" y2="15" />
            </svg>
            <span>认输</span>
          </button>

          <button
            class="tool-btn"
            title="翻转棋盘视角"
            @click="manualFlip = !manualFlip"
          >
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.6"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <polyline points="17 1 21 5 17 9" />
              <path d="M3 11V9a4 4 0 0 1 4-4h14" />
              <polyline points="7 23 3 19 7 15" />
              <path d="M21 13v2a4 4 0 0 1-4 4H3" />
            </svg>
            <span>翻转</span>
          </button>

          <button
            class="tool-btn"
            :disabled="!exportableMatchId"
            title="保存棋谱 JSON"
            @click="handleSaveReplay"
          >
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.6"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
              <polyline points="7 10 12 15 17 10" />
              <line x1="12" y1="15" x2="12" y2="3" />
            </svg>
            <span>保存</span>
          </button>

          <button
            class="tool-btn"
            :class="{ active: isFullscreen }"
            :title="isFullscreen ? '退出全屏 (Esc)' : '全屏专注对弈'"
            @click="toggleFullscreen"
          >
            <svg
              v-if="!isFullscreen"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.6"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <polyline points="15 3 21 3 21 9" />
              <polyline points="9 21 3 21 3 15" />
              <line x1="21" y1="3" x2="14" y2="10" />
              <line x1="3" y1="21" x2="10" y2="14" />
            </svg>
            <svg
              v-else
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.6"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <polyline points="4 14 10 14 10 20" />
              <polyline points="20 10 14 10 14 4" />
              <line x1="14" y1="10" x2="21" y2="3" />
              <line x1="3" y1="21" x2="10" y2="14" />
            </svg>
            <span>{{ isFullscreen ? '退出' : '全屏' }}</span>
          </button>

          <button
            class="tool-btn"
            :class="{ muted: isMuted }"
            :title="isMuted ? '开启音效' : '静音'"
            @click="toggleSound"
          >
            <svg
              v-if="!isMuted"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.6"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5" />
              <path d="M15.54 8.46a5 5 0 0 1 0 7.07" />
              <path d="M19.07 4.93a10 10 0 0 1 0 14.14" />
            </svg>
            <svg
              v-else
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.6"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5" />
              <line x1="23" y1="9" x2="17" y2="15" />
              <line x1="17" y1="9" x2="23" y2="15" />
            </svg>
            <span>{{ isMuted ? '静音' : '音效' }}</span>
          </button>
        </aside>
      </div>
    </main>

    <!-- Transparent monochrome vector outer right sidebar -->
    <nav
      v-if="sidebarVisible && !isFullscreen"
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
    <aside v-if="activeDrawer && !isFullscreen" class="side-drawer">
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
          <p class="dev-hint">测试账号 dev 自带 999,999 积分</p>
        </div>
      </div>

      <!-- Create room drawer -->
      <div v-else-if="activeDrawer === 'create'" class="drawer-body">
        <p class="drawer-desc">
          创建手动对局房间（执红先手），将房间号发给好友即可对弈。
        </p>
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
            class="solid-btn compact send-btn"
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
  --bg-active: rgba(255, 255, 255, 0.12);
  --border-subtle: rgba(255, 255, 255, 0.08);
  --border-strong: rgba(255, 255, 255, 0.18);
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
  --border-strong: rgba(0, 0, 0, 0.18);
  --text-primary: #18191c;
  --text-secondary: #555961;
  --text-muted: #7c818a;
  --icon-color: #555961;
  --icon-hover: #111315;
  --solid-bg: #1d1f24;
  --solid-text: #f5f4f0;
  --check-accent: #a6342c;
}

/* Minimalist top bar (48px) */
.nav-bar {
  height: 48px;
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
  gap: 16px;
  min-width: 0;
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

.nav-btn {
  height: 30px;
  padding: 0 12px;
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
  top: 58px;
  left: 50%;
  transform: translateX(-50%);
  padding: 6px 14px;
  border-radius: 999px;
  background: var(--bg-drawer);
  border: 1px solid var(--border-strong);
  color: var(--text-primary);
  font-size: 12px;
  z-index: 50;
  pointer-events: none;
}

.app-root.is-fullscreen .toast-pill {
  top: 14px;
}

/* Centered main play stage */
.stage-wrap {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 12px 76px 18px 20px;
}

.stage-play-area {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 14px;
  max-width: 100%;
}

/* Enlarged default board (strict 9:10 ratio, gracefully responsive) */
.board-column {
  width: min(630px, calc(min(78vh, 660px) * 0.9), calc(100vw - 170px));
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.status-line {
  display: flex;
  align-items: center;
  justify-content: flex-start;
  font-size: 12px;
  color: var(--text-secondary);
  padding: 0 2px;
  min-height: 18px;
}

.status-line.check {
  color: var(--check-accent);
  font-weight: 500;
}

/* Compact top & bottom player bars with mini captured piece strip (ref/3.jpg) */
.player-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 6px 10px;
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
  width: 32px;
  height: 32px;
  border-radius: 50%;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 13px;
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
  gap: 2px;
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
  gap: 3px;
  min-height: 31px;
}

.captured-mini {
  width: 31px;
  height: 31px;
  display: block;
  flex-shrink: 0;
  object-fit: contain;
  user-select: none;
  border-radius: 50%;
}

/* Captured unrevealed pieces show real face with darkened wood tint (ref/3.jpg) */
.captured-mini.was-hidden {
  filter: brightness(0.66) contrast(1.06) saturate(0.86);
  box-shadow: 0 0 0 1px rgba(0, 0, 0, 0.45);
}

.dev-hint {
  margin: 2px 0 0;
  font-size: 11px;
  color: var(--text-muted);
  text-align: center;
}

.clock-area {
  flex-shrink: 0;
  font-size: 12px;
  color: var(--text-secondary);
  font-variant-numeric: tabular-nums;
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
  box-shadow: 0 14px 38px rgba(0, 0, 0, 0.36);
}

/* Dedicated minimalist board-right toolbar */
.board-toolbar {
  width: 66px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 6px;
  padding: 10px 6px;
  border-radius: 10px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
}

.difficulty-group {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.toolbar-group-label {
  font-size: 10px;
  text-align: center;
  color: var(--text-muted);
  letter-spacing: 0.06em;
  margin-bottom: 1px;
}

.diff-pill {
  height: 24px;
  padding: 0 4px;
  border-radius: 5px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-secondary);
  font-size: 11px;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 0.14s ease, color 0.14s ease, border-color 0.14s ease;
}

.diff-pill:hover {
  color: var(--text-primary);
  background: var(--bg-hover);
}

.diff-pill.active {
  color: var(--text-primary);
  background: var(--bg-active);
  border-color: var(--border-strong);
  font-weight: 500;
}

.toolbar-divider {
  height: 1px;
  margin: 2px 4px;
  background: var(--border-subtle);
}

.tool-btn {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 3px;
  padding: 6px 2px;
  border: 1px solid transparent;
  border-radius: 7px;
  background: transparent;
  color: var(--icon-color);
  font-size: 11px;
  cursor: pointer;
  white-space: nowrap;
  transition: color 0.14s ease, background-color 0.14s ease, border-color 0.14s ease;
}

.tool-btn svg {
  width: 17px;
  height: 17px;
}

.tool-btn:hover:not(:disabled) {
  color: var(--icon-hover);
  background: var(--bg-hover);
  border-color: var(--border-subtle);
}

.tool-btn.active {
  color: var(--icon-hover);
  background: var(--bg-active);
  border-color: var(--border-strong);
}

.tool-btn.muted {
  color: var(--text-muted);
}

.tool-btn:disabled {
  opacity: 0.32;
  cursor: not-allowed;
}

/* Fullscreen focus mode: board + compact bars scale proportionally to fill viewport */
.app-root.is-fullscreen {
  height: 100vh;
  min-height: 100vh;
  overflow: hidden;
}

.app-root.is-fullscreen .stage-wrap {
  height: 100vh;
  padding: 10px 16px;
  box-sizing: border-box;
}

.app-root.is-fullscreen .board-column {
  width: min(calc((100vh - 188px) * 0.9), calc(100vw - 112px));
  gap: 7px;
}

.app-root.is-fullscreen .status-line {
  font-size: 13px;
}

.app-root.is-fullscreen .player-bar {
  padding: 8px 14px;
}

.app-root.is-fullscreen .avatar-circle {
  width: 38px;
  height: 38px;
  font-size: 15px;
}

.app-root.is-fullscreen .player-name {
  font-size: 15px;
}

.app-root.is-fullscreen .clock-area {
  font-size: 14px;
}

.app-root.is-fullscreen .captured-strip {
  gap: 4px;
  min-height: clamp(34px, 4.4vh, 44px);
}

.app-root.is-fullscreen .captured-mini {
  width: clamp(34px, 4.4vh, 44px);
  height: clamp(34px, 4.4vh, 44px);
}

.app-root.is-fullscreen .board-toolbar {
  background: var(--bg-drawer);
  backdrop-filter: blur(12px);
}

/* Transparent monochrome vector outer right sidebar */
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
  top: 60px;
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
  min-width: 0;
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
  white-space: nowrap;
  flex-shrink: 0;
}

.solid-btn.compact {
  height: 30px;
  padding: 0 12px;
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
  white-space: nowrap;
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
  align-items: center;
  gap: 6px;
}

.chat-compose .field-input {
  flex: 1;
  min-width: 0;
}

.chat-compose .send-btn {
  height: 34px;
  padding: 0 12px;
  white-space: nowrap;
  flex-shrink: 0;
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

@media (max-width: 780px) {
  .stage-wrap {
    padding: 10px 60px 16px 10px;
  }
  .stage-play-area {
    flex-direction: column;
    gap: 10px;
  }
  .board-column {
    width: min(560px, calc(100vw - 74px));
  }
  .board-toolbar {
    width: auto;
    max-width: 100%;
    flex-direction: row;
    flex-wrap: wrap;
    justify-content: center;
    padding: 6px 8px;
  }
  .difficulty-group {
    flex-direction: row;
    align-items: center;
  }
  .toolbar-divider {
    width: 1px;
    height: 24px;
    margin: 0 2px;
  }
  .tool-btn {
    padding: 4px 6px;
  }
  .vector-sidebar {
    right: 6px;
  }
  .side-drawer {
    right: 60px;
  }
}
</style>
