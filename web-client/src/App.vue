<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import AssetPreloadOverlay from './components/AssetPreloadOverlay.vue';
import AuthView, { type AuthViewMode } from './components/AuthView.vue';
import BattleSidebar from './components/BattleSidebar.vue';
import BattleToolbar from './components/BattleToolbar.vue';
import ComingSoonView from './components/ComingSoonView.vue';
import HomeView from './components/HomeView.vue';
import JieqiLobbyView from './components/JieqiLobbyView.vue';
import LeaderboardDrawer from './components/LeaderboardDrawer.vue';
import NavBar from './components/NavBar.vue';
import PlayerHudBar, {
  type CapturedItem,
  type SeatBarData,
} from './components/PlayerHudBar.vue';
import PvpOverlays from './components/PvpOverlays.vue';
import ReplayBar from './components/ReplayBar.vue';
import ReplayDrawer from './components/ReplayDrawer.vue';
import RoomChatPopover from './components/RoomChatPopover.vue';
import RoomDialogs from './components/RoomDialogs.vue';
import ShopBackpackDrawer from './components/ShopBackpackDrawer.vue';
import WallpaperContextMenu from './components/WallpaperContextMenu.vue';
import WallpaperGalleryModal from './components/WallpaperGalleryModal.vue';
import { useReplay } from './composables/useReplay';
import {
  MAX_BOARD_OPACITY,
  MIN_BOARD_OPACITY,
  useWallpaper,
} from './composables/useWallpaper';
import {
  AI_AVATAR_URL,
  type PreloadProgress,
  isAssetsPreloaded,
  preloadAllGameAssets,
} from './game/assetPreloader';
import { type AuthResponse } from './game/authApi';
import {
  BoardRenderer,
  PIECE_SKINS,
  type UndoMoveItem,
  type UndoReviveItem,
} from './game/boardRenderer';
import { getIdenticonDataUrl } from './game/identicon';
import {
  getJieqiLegalTargets,
  isPositionInTargets,
} from './game/jieqiRules';
import {
  type SavedReplay,
  getCustomAvatarUrl,
} from './game/replayStorage';
import { soundEngine } from './game/sound';
import {
  AiDifficulty,
  type AiDifficultyValue,
  type AnalyzeResp,
  type ChatBroadcast,
  ChatChannel,
  type ChatHistoryNotify,
  CmdId,
  DEFAULT_BOARD_SKIN_ID,
  DEFAULT_INITIAL_POINTS,
  DEFAULT_PIECE_SKIN_ID,
  type DifficultyRecord,
  type DrawOfferNotify,
  type DrawOfferResp,
  ErrorCode,
  GameMode,
  type GameOverNotify,
  GameOverReason,
  type HintResp,
  type LeaderboardEntry,
  type LeaderboardResp,
  type LoginResp,
  type MatchCancelResp,
  type MatchFoundNotify,
  type MatchStartResp,
  type PeerPresenceNotify,
  type RoomLobbyNotify,
  MatchType,
  type Move,
  type MoveBroadcast,
  PieceType,
  type PieceTypeValue,
  type PlayerView,
  type Position,
  type PvEStats,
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
  type UndoOfferNotify,
  type UndoResp,
  type UpdateProfileResp,
  type UseItemResp,
  type VisiblePiece,
  type WsEnvelope,
} from './game/types';
import { type ConnectionStatus, WsClient } from './net/wsClient';

type DrawerTab =
  | 'create'
  | 'join'
  | 'rank'
  | 'shop'
  | 'backpack'
  | 'replay';
type AppView = 'home' | 'xiangqi' | 'jieqi' | 'banqi' | 'game' | 'auth';
type PveReadyStage = 'none' | 'waiting' | 'stamped';
type LobbyFriendMode = 'create' | 'join';

const GUEST_NICKNAME_PREFIX = '游客';
const MIN_RENAME_RUNES = 2;
const MAX_RENAME_RUNES = 16;
const WEEKLY_FREE_RENAMES = 1;

const STORAGE_JWT_KEY = 'xiangqi_jwt_token';
const STORAGE_NICKNAME_KEY = 'xiangqi_nickname';
const STORAGE_AI_PIECE_SKIN_KEY = 'xiangqi_ai_piece_skin_id';
const STORAGE_PVE_SIDE_KEY = 'xiangqi_pve_preferred_side';

const CANVAS_LOGICAL_WIDTH = 630;
const CANVAS_LOGICAL_HEIGHT = 700;

const DEFAULT_ELO = 1200;
const DEFAULT_MATCH_ESTIMATED_SEC = 8;
const SECONDS_PER_MINUTE = 60;
const CLOCK_TICK_MS = 1_000;
const CLOCK_POLL_MS = 250;
const MAX_CHAT_HISTORY = 80;
const LEADERBOARD_TOP_N = 20;
const TOAST_DURATION_MS = 2_800;
const VERSION_CHECK_INTERVAL_MS = 60_000;
const CURRENT_APP_VERSION =
  typeof __APP_BUILD_VERSION__ === 'string' ? __APP_BUILD_VERSION__ : '';
const RANDOM_NICK_MIN = 1000;
const RANDOM_NICK_SPAN = 9000;

function emptyPvEStats(): PvEStats {
  return {
    easy: { wins: 0, losses: 0, draws: 0 },
    medium: { wins: 0, losses: 0, draws: 0 },
    master: { wins: 0, losses: 0, draws: 0 },
  };
}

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
let unmounted = false;

const currentView = ref<AppView>('home');
const pveReadyStage = ref<PveReadyStage>('none');
const lobbyFriendMode = ref<LobbyFriendMode>('create');
const tabTakenOver = ref(false);
const kickedModalOpen = ref(false);
let pveReadyStartTimer: number | null = null;
let sessionChannel: BroadcastChannel | null = null;
const TAB_ID =
  typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
    ? crypto.randomUUID()
    : `${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;

function clearPveReadyTimer(): void {
  if (pveReadyStartTimer !== null) {
    window.clearTimeout(pveReadyStartTimer);
    pveReadyStartTimer = null;
  }
}
const STORAGE_RECEIVE_OPPONENT_CHAT_KEY = 'xiangqi_receive_opponent_chat';
const SIX_DIGIT_ROOM_ID_RE = /^\d{6}$/;

let isPersistentAuthSession = false;

function loadStoredAuthToken(): { token: string; persistent: boolean } {
  try {
    const sessionToken = sessionStorage.getItem(STORAGE_JWT_KEY) || '';
    if (sessionToken) {
      return { token: sessionToken, persistent: false };
    }
  } catch {
    // Ignore storage restrictions.
  }
  try {
    const localToken = localStorage.getItem(STORAGE_JWT_KEY) || '';
    if (localToken) {
      return { token: localToken, persistent: true };
    }
  } catch {
    // Ignore storage restrictions.
  }
  return { token: '', persistent: false };
}

function saveStoredAuthToken(token: string, rememberMe: boolean): void {
  isPersistentAuthSession = rememberMe;
  try {
    if (rememberMe) {
      localStorage.setItem(STORAGE_JWT_KEY, token);
      sessionStorage.removeItem(STORAGE_JWT_KEY);
    } else {
      sessionStorage.setItem(STORAGE_JWT_KEY, token);
      localStorage.removeItem(STORAGE_JWT_KEY);
    }
  } catch {
    // Ignore storage restrictions.
  }
}

function clearStoredAuthToken(): void {
  isPersistentAuthSession = false;
  try {
    sessionStorage.removeItem(STORAGE_JWT_KEY);
  } catch {
    // Ignore storage restrictions.
  }
  try {
    localStorage.removeItem(STORAGE_JWT_KEY);
  } catch {
    // Ignore storage restrictions.
  }
}

function loadStoredNickname(): string {
  try {
    const sessionNick = sessionStorage.getItem(STORAGE_NICKNAME_KEY) || '';
    if (sessionNick) return sessionNick;
  } catch {
    // Ignore storage restrictions.
  }
  try {
    return localStorage.getItem(STORAGE_NICKNAME_KEY) || '';
  } catch {
    return '';
  }
}

function saveStoredNickname(nickname: string, rememberMe: boolean): void {
  try {
    if (rememberMe) {
      localStorage.setItem(STORAGE_NICKNAME_KEY, nickname);
      sessionStorage.removeItem(STORAGE_NICKNAME_KEY);
    } else {
      sessionStorage.setItem(STORAGE_NICKNAME_KEY, nickname);
      localStorage.removeItem(STORAGE_NICKNAME_KEY);
    }
  } catch {
    // Ignore storage restrictions.
  }
}

function clearStoredNickname(): void {
  try {
    sessionStorage.removeItem(STORAGE_NICKNAME_KEY);
  } catch {
    // Ignore storage restrictions.
  }
  try {
    localStorage.removeItem(STORAGE_NICKNAME_KEY);
  } catch {
    // Ignore storage restrictions.
  }
}

function readStoredReceiveOpponentChat(): boolean {
  try {
    const raw = localStorage.getItem(STORAGE_RECEIVE_OPPONENT_CHAT_KEY);
    return raw === null ? true : raw === '1';
  } catch {
    return true;
  }
}

const sidebarVisible = ref(true);
const activeDrawer = ref<DrawerTab | null>(null);
const isFullscreen = ref(false);
const isMuted = ref(soundEngine.isMuted());
const soundEnabled = computed(() => !isMuted.value);
const receiveOpponentChat = ref<boolean>(readStoredReceiveOpponentChat());
const isPreloadingAssets = ref(false);
const showPreloadOverlay = ref(false);
const preloadFailed = ref(false);
const preloadProgress = ref<PreloadProgress>({
  loaded: 0,
  total: 0,
  percent: 0,
  currentLabel: '正在准备棋盘与棋子资源…',
});
const PRELOAD_OVERLAY_DELAY_MS = 120;
const PRELOAD_COMPLETE_SETTLE_MS = 140;
const ROOM_RESTORE_TIMEOUT_MS = 5_000;
let preloadOverlayTimer: number | null = null;
let pendingPreloadRetryAction: (() => Promise<void>) | null = null;
let pendingRoomRestoreId: string | null = null;
let resolvePendingRoomRestore: (() => void) | null = null;
let pendingRoomRestoreTimer: number | null = null;

function clearPreloadOverlayTimer(): void {
  if (preloadOverlayTimer !== null) {
    window.clearTimeout(preloadOverlayTimer);
    preloadOverlayTimer = null;
  }
}

function settlePendingRoomRestore(): void {
  if (pendingRoomRestoreTimer !== null) {
    window.clearTimeout(pendingRoomRestoreTimer);
    pendingRoomRestoreTimer = null;
  }
  pendingRoomRestoreId = null;
  const resolve = resolvePendingRoomRestore;
  resolvePendingRoomRestore = null;
  resolve?.();
}

const connStatus = ref<ConnectionStatus>('disconnected');
const connNotice = ref('');
const toastText = ref('');
let toastTimer: number | null = null;

const renameInput = ref('');
const loggedIn = ref(false);
const isGuest = ref(false);
const myUid = ref<number>(0);
const myUsername = ref<string>('');
const myNickname = ref<string>('');
const myAvatarId = ref<string>('');

const authMode = ref<AuthViewMode>('login');
const authReturnView = ref<Exclude<AppView, 'game' | 'auth'>>('home');
const authResetNonce = ref(0);
const remainingRenames = ref<number>(WEEKLY_FREE_RENAMES);
const isUpdatingProfile = ref(false);
const isUsingItem = ref(false);
const navBarRef = ref<InstanceType<typeof NavBar> | null>(null);

const myCustomAvatarUrl = computed<string | null>(() =>
  getCustomAvatarUrl(myAvatarId.value),
);
const myAvatarSrc = computed<string>(() => {
  if (myCustomAvatarUrl.value) return myCustomAvatarUrl.value;
  return getIdenticonDataUrl(myUid.value || myNickname.value || 'guest');
});

function closeAccountPopover(): void {
  navBarRef.value?.closeAccountPopover();
}
const myToken = ref<string>('');
const myElo = ref<number>(DEFAULT_ELO);
const myWins = ref<number>(0);
const myLosses = ref<number>(0);
const myDraws = ref<number>(0);
const myPvEStats = ref<PvEStats>(emptyPvEStats());
const myPvPStats = ref<DifficultyRecord>({ wins: 0, losses: 0, draws: 0 });
const myPoints = ref<number>(DEFAULT_INITIAL_POINTS);
const mySkins = ref<SkinLoadout>({
  board_skin_id: DEFAULT_BOARD_SKIN_ID,
  piece_skin_id: DEFAULT_PIECE_SKIN_ID,
});

const selectedAiDifficulty = ref<AiDifficultyValue>(AiDifficulty.MEDIUM);
const preferredPvESide = ref<SideValue>(Side.RED);
const pendingUndoRequest = ref(false);
const showAiSkinPicker = ref(false);
const battleToolbarRef = ref<InstanceType<typeof BattleToolbar> | null>(null);
const aiPieceSkinId = ref<number>(0);
const shopCategory = ref<SkinCategoryValue>(SkinCategory.UNSPECIFIED);
const backpackCategory = ref<SkinCategoryValue>(SkinCategory.PIECE);
const shopItems = ref<SkinItem[]>([]);
const pendingOrderNos = ref<Record<number, string>>({});

const isMatching = ref(false);
const matchElapsedSec = ref(0);
const matchEstimatedSec = ref(DEFAULT_MATCH_ESTIMATED_SEC);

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
interface PendingHintContext {
  roomId: string;
  moveCount: number;
}

const lastMove = ref<Move | null>(null);
const hintMove = ref<Move | null>(null);
const isRequestingHint = ref(false);
const pendingHintContext = ref<PendingHintContext | null>(null);
const MAX_PVP_UNDO_PER_MATCH = 3;
const MAX_PVP_DRAW_PER_MATCH = 3;

const isOfferingDraw = ref(false);
const isRequestingUndo = ref(false);
const pvpUndoUsedThisTurn = ref(false);
const pvpDrawUsedThisTurn = ref(false);
const pvpUndoRemaining = ref(MAX_PVP_UNDO_PER_MATCH);
const pvpDrawRemaining = ref(MAX_PVP_DRAW_PER_MATCH);
const incomingDrawOffer = ref<{ roomId: string; fromNickname: string } | null>(
  null,
);
const incomingUndoOffer = ref<{
  roomId: string;
  fromNickname: string;
  steps: number;
  expiresAtMs: number;
} | null>(null);
const undoCountdownSec = ref(0);
let undoCountdownTimer: number | null = null;

function stopUndoOfferCountdown(): void {
  if (undoCountdownTimer !== null) {
    window.clearInterval(undoCountdownTimer);
    undoCountdownTimer = null;
  }
  undoCountdownSec.value = 0;
}

function startUndoOfferCountdown(expiresAtMs: number): void {
  stopUndoOfferCountdown();
  const update = (): void => {
    const leftMs = expiresAtMs - Date.now();
    if (leftMs <= 0) {
      stopUndoOfferCountdown();
      return;
    }
    undoCountdownSec.value = Math.ceil(leftMs / 1000);
  };
  update();
  undoCountdownTimer = window.setInterval(update, 250);
}

function clearPvPRequestStates(
  resetTurnUsage = false,
  resetMatchQuotas = false,
): void {
  isOfferingDraw.value = false;
  isRequestingUndo.value = false;
  incomingDrawOffer.value = null;
  incomingUndoOffer.value = null;
  stopUndoOfferCountdown();
  if (resetTurnUsage) {
    pvpUndoUsedThisTurn.value = false;
    pvpDrawUsedThisTurn.value = false;
  }
  if (resetMatchQuotas) {
    pvpUndoRemaining.value = MAX_PVP_UNDO_PER_MATCH;
    pvpDrawRemaining.value = MAX_PVP_DRAW_PER_MATCH;
  }
}
const updateAvailable = ref(false);
const updateBannerDismissed = ref(false);
let versionCheckTimer: number | null = null;

interface TimeControlPreset {
  readonly id: string;
  readonly label: string;
  readonly desc: string;
  readonly totalMs: number;
  readonly stepMs: number;
}

const PVP_TIME_PRESETS: readonly TimeControlPreset[] = [
  { id: '5m-30s', label: '快棋', desc: '5分/30秒', totalMs: 5 * 60_000, stepMs: 30_000 },
  { id: '10m-60s', label: '标准', desc: '10分/60秒', totalMs: 10 * 60_000, stepMs: 60_000 },
  { id: '15m-60s', label: '经典', desc: '15分/60秒', totalMs: 15 * 60_000, stepMs: 60_000 },
  { id: '20m-90s', label: '慢棋', desc: '20分/90秒', totalMs: 20 * 60_000, stepMs: 90_000 },
  { id: '30m-120s', label: '锦标赛', desc: '30分/120秒', totalMs: 30 * 60_000, stepMs: 120_000 },
];

const selectedPvpPresetId = ref<string>('10m-60s');
const pvpLobbyState = ref<RoomLobbyNotify | null>(null);
const hudTimePickerOpen = ref(false);
const roomDialogMode = ref<'create' | 'join' | null>(null);
const LOW_TIME_WARN_SEC = 10;
const LOW_TIME_URGENT_SEC = 5;
const CLOCK_ZERO_WATCHDOG_MS = 2_500;
const CLOCK_ZERO_CLAMP_THRESHOLD_MS = 1_000;
let lastCountdownTickKey = '';
let lastClockTickAtMs = 0;
let clockZeroSinceMs = 0;
let lastClockWatchdogKey = '';
const isCheck = ref(false);
const manualFlip = ref(false);
const lastSettlement = ref<GameOverNotify | null>(null);

const chatInput = ref('');
const chatPopoverOpen = ref(false);
const roomChatRef = ref<InstanceType<typeof RoomChatPopover> | null>(null);
const unreadChatCount = ref(0);
const roomMessages = ref<ChatBroadcast[]>([]);

const RELOAD_AFTER_LEAVE_TIMEOUT_MS = 600;
const leaveRoomConfirmOpen = ref(false);
let pendingReloadAfterLeave = false;
let reloadAfterLeaveTimer: number | null = null;

function clearReloadAfterLeaveTimer(): void {
  if (reloadAfterLeaveTimer !== null) {
    window.clearTimeout(reloadAfterLeaveTimer);
    reloadAfterLeaveTimer = null;
  }
}

const isBattleView = computed(
  () => currentView.value === 'game' || isFullscreen.value,
);

const {
  boardOpacity,
  activeWallpaper,
  displayedWallpaper,
  previousWallpaper,
  isWallpaperImageLoading,
  wallpaperGalleryOpen,
  wallpaperTab,
  wallhavenCategory,
  wallhavenSort,
  favoriteWallpapers,
  wallpaperLoading,
  wallpaperLoadingMore,
  galleryHasMore,
  wallpaperError,
  wallpaperGalleryRef,
  isSwitchingRandomWallpaper,
  wallpaperContextMenu,
  wallpaperContextMenuRef,
  showBattleWallpaper,
  battleWallpaperStyle,
  previousWallpaperStyle,
  activeWallpaperDownloadUrl,
  isActiveWallpaperFavorited,
  galleryItems,
  updateBoardOpacity,
  handleToggleFavoriteWallpaper,
  applyWallpaper,
  resetBattleWallpaper,
  loadWallpaperSource,
  handleWallpaperGridScroll,
  openWallpaperGallery,
  closeWallpaperGallery,
  selectWallpaperTab,
  selectWallhavenCategory,
  selectWallhavenSort,
  handleWallhavenNextBatch,
  handleRandomSwitchWallpaper,
  triggerWallpaperDownload,
  handleStageContextMenu,
} = useWallpaper({
  isBattleView,
  authToken: myToken,
  showToast,
});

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

function handleSetSoundEnabled(enabled: boolean): void {
  soundEngine.setMuted(!enabled);
  isMuted.value = soundEngine.isMuted();
  showToast(enabled ? '下棋音效已开启' : '下棋音效已关闭');
}

function handleSetReceiveOpponentChat(enabled: boolean): void {
  receiveOpponentChat.value = enabled;
  try {
    localStorage.setItem(STORAGE_RECEIVE_OPPONENT_CHAT_KEY, enabled ? '1' : '0');
  } catch {
    // Ignore storage restrictions.
  }
  if (!enabled) {
    unreadChatCount.value = 0;
  }
  showToast(enabled ? '已开启接收对方消息' : '已关闭接收对方消息');
}

const visibleRoomMessages = computed<ChatBroadcast[]>(() => {
  if (receiveOpponentChat.value) {
    return roomMessages.value;
  }
  return roomMessages.value.filter((msg) => msg.sender_uid === myUid.value);
});

function toggleDrawer(tab: DrawerTab): void {
  if (tab === 'create' || tab === 'join') {
    activeDrawer.value = null;
    const nextMode = roomDialogMode.value === tab ? null : tab;
    if (nextMode === 'join') {
      joinRoomIdInput.value = '';
    }
    roomDialogMode.value = nextMode;
    return;
  }
  roomDialogMode.value = null;
  if (activeDrawer.value === tab) {
    activeDrawer.value = null;
    return;
  }
  activeDrawer.value = tab;
  if (tab === 'rank' && loggedIn.value) {
    requestLeaderboard();
  } else if ((tab === 'shop' || tab === 'backpack') && loggedIn.value) {
    requestShopList();
  }
}

function toggleSidebar(): void {
  sidebarVisible.value = !sidebarVisible.value;
  if (!sidebarVisible.value) {
    activeDrawer.value = null;
    roomDialogMode.value = null;
  }
}

function enterFullscreen(): void {
  isFullscreen.value = true;
  activeDrawer.value = null;
  roomDialogMode.value = null;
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
  if (
    (ev.ctrlKey || ev.metaKey) &&
    !ev.altKey &&
    !ev.shiftKey &&
    ev.key.toLowerCase() === 'g'
  ) {
    const activeEl = document.activeElement as HTMLElement | null;
    const isTyping =
      activeEl !== null &&
      (activeEl.tagName === 'INPUT' ||
        activeEl.tagName === 'TEXTAREA' ||
        activeEl.tagName === 'SELECT' ||
        activeEl.isContentEditable);
    if (isBattleView.value && !isTyping) {
      ev.preventDefault();
      if (wallpaperGalleryOpen.value) {
        closeWallpaperGallery();
      } else {
        openWallpaperGallery();
      }
      return;
    }
  }
  if (ev.key === 'Escape') {
    if (roomDialogMode.value) {
      roomDialogMode.value = null;
    }
    if (leaveRoomConfirmOpen.value) {
      leaveRoomConfirmOpen.value = false;
    }
    if (hudTimePickerOpen.value) {
      hudTimePickerOpen.value = false;
    }
    if (wallpaperContextMenu.value.open) {
      wallpaperContextMenu.value.open = false;
    }
    if (wallpaperGalleryOpen.value) {
      closeWallpaperGallery();
    }
    if (roomChatRef.value?.isEmojiPickerOpen()) {
      roomChatRef.value.closeEmojiPicker();
    }
    if (navBarRef.value?.isAccountPopoverOpen()) {
      closeAccountPopover();
    }
    if (showAiSkinPicker.value) {
      showAiSkinPicker.value = false;
    }
    if (chatPopoverOpen.value) {
      chatPopoverOpen.value = false;
      roomChatRef.value?.closeEmojiPicker();
    }
    if (isFullscreen.value) {
      exitFullscreen();
    }
  }
}

function handleDocumentPointerDown(ev: PointerEvent): void {
  soundEngine.preload();
  const target = ev.target as Node | null;
  if (wallpaperContextMenu.value.open) {
    if (!wallpaperContextMenuRef.value?.containsTarget(target)) {
      wallpaperContextMenu.value.open = false;
    }
  }
  if (roomChatRef.value?.isEmojiPickerOpen()) {
    if (!roomChatRef.value.containsEmojiTarget(target)) {
      roomChatRef.value.closeEmojiPicker();
    }
  }
  if (navBarRef.value?.isAccountPopoverOpen()) {
    if (!navBarRef.value.containsAccountTarget(target)) {
      closeAccountPopover();
    }
  }
  if (showAiSkinPicker.value) {
    if (!battleToolbarRef.value?.containsAiSkinTarget(target)) {
      showAiSkinPicker.value = false;
    }
  }
  if (chatPopoverOpen.value) {
    if (!roomChatRef.value?.containsTarget(target)) {
      chatPopoverOpen.value = false;
      roomChatRef.value?.closeEmojiPicker();
    }
  }
}

const mySide = computed<SideValue>(() => {
  if (!snapshot.value || !myUid.value) return Side.NONE;
  if (snapshot.value.red_player.uid === myUid.value) return Side.RED;
  if (snapshot.value.black_player.uid === myUid.value) return Side.BLACK;
  return Side.NONE;
});

const perspective = computed<SideValue>(() => {
  const base =
    !snapshot.value && pveReadyStage.value !== 'none'
      ? preferredPvESide.value
      : mySide.value === Side.BLACK
        ? Side.BLACK
        : Side.RED;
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
  () =>
    (snapshot.value !== null && snapshot.value.state !== RoomState.FINISHED) ||
    (pvpLobbyState.value !== null && pvpLobbyState.value.phase !== 'closed'),
);

const isPvERoom = computed(() => {
  if (!snapshot.value) return false;
  return (
    snapshot.value.room_id.startsWith('PVE-') ||
    /^8\d{5}$/.test(snapshot.value.room_id) ||
    snapshot.value.red_player.uid < 0 ||
    snapshot.value.black_player.uid < 0
  );
});

const isPvPRoom = computed(() => {
  if (pvpLobbyState.value && pvpLobbyState.value.phase !== 'closed') {
    return true;
  }
  return Boolean(snapshot.value && !isPvERoom.value);
});

const isPvpHost = computed(
  () => Boolean(pvpLobbyState.value && pvpLobbyState.value.host_uid === myUid.value),
);

const canAdjustHudClock = computed(() =>
  Boolean(
    pvpLobbyState.value &&
      (pvpLobbyState.value.phase === 'pregame' ||
        pvpLobbyState.value.phase === 'postgame') &&
      isPvpHost.value &&
      !activeReplay.value,
  ),
);

watch(canAdjustHudClock, (allowed) => {
  if (!allowed) {
    hudTimePickerOpen.value = false;
  }
});

const myPvpReady = computed(() => {
  const lobby = pvpLobbyState.value;
  if (!lobby) return false;
  if (lobby.red_uid === myUid.value) return lobby.red_ready;
  if (lobby.black_uid === myUid.value) return lobby.black_ready;
  return false;
});

const opponentPvpReady = computed(() => {
  const lobby = pvpLobbyState.value;
  if (!lobby) return false;
  if (lobby.red_uid === myUid.value) return lobby.black_ready;
  if (lobby.black_uid === myUid.value) return lobby.red_ready;
  return false;
});

const opponentPvpSeated = computed(() => {
  const lobby = pvpLobbyState.value;
  if (!lobby) return false;
  if (lobby.red_uid === myUid.value) return lobby.black_uid > 0;
  if (lobby.black_uid === myUid.value) return lobby.red_uid > 0;
  return false;
});

function getSelectedPvpPreset(): TimeControlPreset {
  return (
    PVP_TIME_PRESETS.find((p) => p.id === selectedPvpPresetId.value) ??
    PVP_TIME_PRESETS[1]
  );
}

const activePvEDifficulty = computed<AiDifficultyValue>(() => {
  if (!snapshot.value || !isPvERoom.value) {
    return selectedAiDifficulty.value;
  }
  const botNick =
    snapshot.value.red_player.uid < 0
      ? snapshot.value.red_player.nickname
      : snapshot.value.black_player.uid < 0
        ? snapshot.value.black_player.nickname
        : '';
  if (botNick.includes('入门')) return AiDifficulty.EASY;
  if (botNick.includes('大师')) return AiDifficulty.MASTER;
  if (botNick.includes('进阶')) return AiDifficulty.MEDIUM;
  return selectedAiDifficulty.value;
});

const isUndoSupportedForRoom = computed(
  () =>
    isPvPRoom.value ||
    (isPvERoom.value && activePvEDifficulty.value === AiDifficulty.EASY),
);

const canUndo = computed(() => {
  if (
    !snapshot.value ||
    snapshot.value.state !== RoomState.PLAYING ||
    !isUndoSupportedForRoom.value
  ) {
    return false;
  }
  if (isPvPRoom.value) {
    if (
      isRequestingUndo.value ||
      pvpUndoUsedThisTurn.value ||
      pvpUndoRemaining.value <= 0 ||
      mySide.value === Side.NONE ||
      snapshot.value.current_turn === mySide.value
    ) {
      return false;
    }
    return snapshot.value.move_count >= 1;
  }
  return snapshot.value.move_count > 0;
});

const canOfferDraw = computed(() => {
  if (
    !snapshot.value ||
    snapshot.value.state !== RoomState.PLAYING ||
    (!isPvERoom.value && !isPvPRoom.value) ||
    isOfferingDraw.value
  ) {
    return false;
  }
  if (isPvPRoom.value) {
    return (
      !pvpDrawUsedThisTurn.value &&
      pvpDrawRemaining.value > 0 &&
      mySide.value !== Side.NONE &&
      snapshot.value.current_turn === mySide.value
    );
  }
  return true;
});

const isInPlayingMatch = computed(
  () =>
    snapshot.value !== null &&
    snapshot.value.state === RoomState.PLAYING &&
    snapshot.value.winner === Side.NONE &&
    (!pvpLobbyState.value || pvpLobbyState.value.phase === 'playing'),
);

const {
  savedReplays,
  activeGameFrames,
  activeReplay,
  replayStepIndex,
  isAnalyzingStep,
  isBatchAnalyzing,
  analyzingStepIndex,
  currentReplayFrame,
  currentReplayNextMove,
  currentReplayAnalysis,
  replayTotalAnalyzableSteps,
  replayAnalyzedCount,
  replayAnalysisPercent,
  loadSavedReplaysForUser,
  clearSavedReplays,
  saveCompletedReplay,
  enterReplay,
  clearReplayState,
  exitReplay,
  setReplayStep,
  handleReplayFileChange,
  handleDeleteReplay,
  analyzeWholeReplay,
  stopBatchAnalysis,
  handleAnalyzeResp,
  handleAnalyzeError,
} = useReplay({
  myUid,
  loggedIn,
  isInPlayingMatch,
  hasActiveRoom,
  hasSnapshot: () => snapshot.value !== null,
  isInGameView: () => currentView.value === 'game',
  getActiveRoomId: () =>
    snapshot.value?.room_id || pvpLobbyState.value?.room_id || '',
  hasLobbyOrSnapshot: () => Boolean(snapshot.value || pvpLobbyState.value),
  ensureLoggedIn,
  ensureAssetsPreloaded,
  showToast,
  sendWs: (cmd, payload) => wsClient.send(cmd, payload),
  isWsOpen: () => wsClient.isOpen(),
  getRenderer: () => renderer,
  redrawBoard,
  onBeforeEnterReplay: () => {
    const activeRoomId =
      snapshot.value?.room_id || pvpLobbyState.value?.room_id || '';
    if (activeRoomId || snapshot.value || pvpLobbyState.value) {
      resetBoardAndMatchState();
    }
    clearPveReadyTimer();
    pveReadyStage.value = 'none';
    showAiSkinPicker.value = false;
  },
  enterGameLobby,
  goJieqiLobby,
});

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

const aiDifficultyLabel = computed<string>(() => {
  switch (selectedAiDifficulty.value) {
    case AiDifficulty.EASY:
      return '入门';
    case AiDifficulty.MASTER:
      return '大师';
    default:
      return '进阶';
  }
});

function buildSeatBar(side: SideValue): SeatBarData {
  const isRed = side === Side.RED;
  const replay = activeReplay.value;
  if (replay) {
    const isMe = side === replay.mySide;
    const isBot = !isMe && replay.isPvE;
    const nickname = isMe
      ? myNickname.value.trim() || '我'
      : replay.opponentName.trim() || (isBot ? '揭棋 AI' : '对手');
    const sideCustomAvatar = getCustomAvatarUrl(
      isRed ? replay.redAvatar : replay.blackAvatar,
    );
    const avatarUrl = isBot
      ? AI_AVATAR_URL
      : sideCustomAvatar ||
        (isMe
          ? myAvatarSrc.value
          : getIdenticonDataUrl(replay.opponentName || nickname));
    const capturedSide: SideValue = isRed ? Side.BLACK : Side.RED;
    const capturedSkinId =
      capturedSide === Side.RED ? redPieceSkinId.value : blackPieceSkinId.value;
    return {
      side,
      sideLabel: isRed ? '红' : '黑',
      nickname,
      isBot,
      isReady: false,
      avatarUrl,
      avatarFallback: nickname.slice(0, 1) || '棋',
      online: true,
      seated: true,
      isTurn: replay.frames[replayStepIndex.value]?.turn === side,
      stepLeftMs: 0,
      totalLeftMs: 0,
      lowTimeSec: null,
      isUrgentLowTime: false,
      capturedItems: [],
      capturedSide,
      capturedSkinId,
    };
  }

  const snap = snapshot.value;
  if (!snap && pveReadyStage.value !== 'none') {
    const isMySeat = side === preferredPvESide.value;
    const isBot = !isMySeat;
    const nickname = isMySeat
      ? myNickname.value.trim() || '棋友'
      : aiDifficultyLabel.value;
    const capturedSide: SideValue = isRed ? Side.BLACK : Side.RED;
    const capturedSkinId =
      capturedSide === Side.RED ? redPieceSkinId.value : blackPieceSkinId.value;
    return {
      side,
      sideLabel: isRed ? '红' : '黑',
      nickname,
      isBot,
      isReady: isBot || pveReadyStage.value === 'stamped',
      avatarUrl: isBot ? AI_AVATAR_URL : myAvatarSrc.value,
      avatarFallback: nickname.slice(0, 1) || '棋',
      online: true,
      seated: true,
      isTurn: false,
      stepLeftMs: 0,
      totalLeftMs: 0,
      lowTimeSec: null,
      isUrgentLowTime: false,
      capturedItems: [],
      capturedSide,
      capturedSkinId,
    };
  }

  const player: PlayerView | undefined = snap
    ? isRed
      ? snap.red_player
      : snap.black_player
    : undefined;
  const seated = Boolean(player && player.uid !== 0);
  const isBot = Boolean(player && player.uid < 0);
  const isMe = Boolean(
    (seated && player?.uid === myUid.value) ||
      (!seated && side === bottomSide.value && loggedIn.value),
  );
  const nickname = seated
    ? player?.nickname || (isRed ? '红方' : '黑方')
    : side === bottomSide.value && loggedIn.value
      ? myNickname.value
      : '等待入座';
  const lobby = pvpLobbyState.value;
  const peerAvatarId =
    player?.avatar_id ||
    (lobby && (!snap || lobby.room_id === snap.room_id)
      ? isRed
        ? lobby.red_avatar
        : lobby.black_avatar
      : '');
  const peerCustomAvatar = getCustomAvatarUrl(peerAvatarId || '');
  const avatarUrl = isBot
    ? AI_AVATAR_URL
    : isMe
      ? myAvatarSrc.value
      : seated
        ? peerCustomAvatar ||
          getIdenticonDataUrl(player?.uid || player?.nickname || nickname)
        : null;
  const avatarFallback = seated ? nickname.slice(0, 1) || '棋' : '待';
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

  const isTurn = Boolean(
    snap && snap.state === RoomState.PLAYING && snap.current_turn === side,
  );
  const stepLeftMs = isRed ? redStepLeftMs.value : blackStepLeftMs.value;
  const totalLeftMs = isRed ? redTotalLeftMs.value : blackTotalLeftMs.value;
  let lowTimeSec: number | null = null;
  let isUrgentLowTime = false;
  if (isTurn && seated && !isUnlimitedGame.value) {
    const positiveClocks = [stepLeftMs, totalLeftMs].filter((ms) => ms > 0);
    const effectiveMs =
      positiveClocks.length > 0 ? Math.min(...positiveClocks) : 0;
    const sec = Math.ceil(effectiveMs / CLOCK_TICK_MS);
    if (sec >= 1 && sec <= LOW_TIME_WARN_SEC) {
      lowTimeSec = sec;
      isUrgentLowTime = sec <= LOW_TIME_URGENT_SEC;
    }
  }
  const pvpReady = Boolean(
    lobby &&
      (lobby.phase === 'pregame' || lobby.phase === 'postgame') &&
      (isRed ? lobby.red_ready : lobby.black_ready),
  );

  return {
    side,
    sideLabel: isRed ? '红' : '黑',
    nickname,
    isBot,
    isReady: pvpReady,
    avatarUrl,
    avatarFallback,
    online: seated ? Boolean(player?.online) : false,
    seated,
    isTurn,
    stepLeftMs,
    totalLeftMs,
    lowTimeSec,
    isUrgentLowTime,
    capturedItems,
    capturedSide,
    capturedSkinId,
  };
}

const topSeat = computed<SeatBarData>(() => buildSeatBar(topSide.value));
const bottomSeat = computed<SeatBarData>(() => buildSeatBar(bottomSide.value));

const boardStatusText = computed(() => {
  if (!snapshot.value || snapshot.value.state !== RoomState.FINISHED) {
    return '';
  }
  if (settlementSummary.value) {
    return settlementSummary.value;
  }
  return snapshot.value.winner === Side.RED
    ? '红方胜'
    : snapshot.value.winner === Side.BLACK
      ? '黑方胜'
      : '和棋';
});

const visibleShopItems = computed<SkinItem[]>(() => {
  if (shopCategory.value === SkinCategory.UNSPECIFIED) {
    return shopItems.value;
  }
  return shopItems.value.filter((item) => item.category === shopCategory.value);
});

const visibleBackpackItems = computed<SkinItem[]>(() =>
  shopItems.value.filter((item) => {
    if (item.category !== backpackCategory.value) {
      return false;
    }
    if (item.consumable) {
      return (item.owned_count ?? 0) > 0;
    }
    return item.owned;
  }),
);

const ownedPieceSkins = computed<SkinItem[]>(() => {
  const owned = shopItems.value.filter(
    (item) => item.category === SkinCategory.PIECE && item.owned,
  );
  if (owned.length > 0) {
    return owned;
  }
  const fallbackMeta = PIECE_SKINS[DEFAULT_PIECE_SKIN_ID];
  return [
    {
      skin_id: DEFAULT_PIECE_SKIN_ID,
      name: fallbackMeta?.name ?? '传统檀木棋子',
      category: SkinCategory.PIECE,
      price_points: 0,
      asset_key: fallbackMeta?.assetKey ?? 'piece_classic_wood',
      owned: true,
      equipped: true,
    },
  ];
});

const effectiveAiPieceSkinId = computed<number>(() => {
  const chosen = aiPieceSkinId.value;
  if (
    chosen > 0 &&
    ownedPieceSkins.value.some((item) => item.skin_id === chosen)
  ) {
    return chosen;
  }
  return mySkins.value.piece_skin_id || DEFAULT_PIECE_SKIN_ID;
});

function aiPieceSkinStorageKey(uid: number): string {
  return uid > 0 ? `${STORAGE_AI_PIECE_SKIN_KEY}_${uid}` : STORAGE_AI_PIECE_SKIN_KEY;
}

function loadAiPieceSkinForUid(uid: number): void {
  aiPieceSkinId.value = 0;
  if (uid <= 0) return;
  try {
    const saved = Number(localStorage.getItem(aiPieceSkinStorageKey(uid)));
    if (Number.isInteger(saved) && saved > 0) {
      aiPieceSkinId.value = saved;
    }
  } catch {
    // Ignore storage restrictions.
  }
}

function selectAiPieceSkin(skinId: number, skinName: string): void {
  aiPieceSkinId.value = skinId;
  try {
    localStorage.setItem(aiPieceSkinStorageKey(myUid.value), String(skinId));
  } catch {
    // Ignore storage quota errors.
  }
  showAiSkinPicker.value = false;
  redrawBoard();
  showToast(`AI 棋子已切换为「${skinName}」`);
}

function toggleAiSkinPicker(): void {
  if (activeReplay.value) return;
  showAiSkinPicker.value = !showAiSkinPicker.value;
  if (showAiSkinPicker.value) {
    chatPopoverOpen.value = false;
  }
  if (showAiSkinPicker.value && loggedIn.value && shopItems.value.length === 0) {
    requestShopList();
  }
}

function scrollChatFeedToBottom(): void {
  roomChatRef.value?.scrollToBottom();
}

function toggleChatPopover(): void {
  chatPopoverOpen.value = !chatPopoverOpen.value;
  if (chatPopoverOpen.value) {
    unreadChatCount.value = 0;
    showAiSkinPicker.value = false;
    scrollChatFeedToBottom();
  }
}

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
  if (snapshot.value && snapshot.value.red_player.uid < 0) {
    return effectiveAiPieceSkinId.value;
  }
  if (snapshot.value?.red_player.skins?.piece_skin_id) {
    return snapshot.value.red_player.skins.piece_skin_id;
  }
  return mySkins.value.piece_skin_id || DEFAULT_PIECE_SKIN_ID;
});

const blackPieceSkinId = computed<number>(() => {
  if (snapshot.value && snapshot.value.black_player.uid < 0) {
    return effectiveAiPieceSkinId.value;
  }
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
  return `${winText} · 棋力 ${formatSignedDelta(myDelta)}${rewardPart}`;
});

const showConnectionBanner = computed(
  () =>
    !kickedModalOpen.value &&
    !tabTakenOver.value &&
    connStatus.value === 'disconnected' &&
    connNotice.value !== '',
);

function formatSignedDelta(delta: number): string {
  return delta >= 0 ? `+${delta}` : `${delta}`;
}

function chatMessageKey(msg: ChatBroadcast): string {
  return `${msg.sender_uid}:${msg.sent_at_ms}:${msg.content}`;
}

function mergeRoomMessages(incoming: readonly ChatBroadcast[]): void {
  if (!incoming.length) return;
  const seen = new Set<string>();
  const merged: ChatBroadcast[] = [];
  for (const msg of [...roomMessages.value, ...incoming]) {
    if (msg.channel !== ChatChannel.ROOM) continue;
    const key = chatMessageKey(msg);
    if (seen.has(key)) continue;
    seen.add(key);
    merged.push(msg);
  }
  merged.sort((a, b) => a.sent_at_ms - b.sent_at_ms);
  roomMessages.value = merged.slice(-MAX_CHAT_HISTORY);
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

function triggerLowTimeCountdownTick(): void {
  const snap = snapshot.value;
  if (
    !snap ||
    snap.state !== RoomState.PLAYING ||
    snap.winner !== Side.NONE ||
    snap.game_over_reason !== GameOverReason.NONE ||
    (pvpLobbyState.value && pvpLobbyState.value.phase !== 'playing') ||
    isUnlimitedGame.value
  ) {
    lastCountdownTickKey = '';
    return;
  }
  const activeStepMs =
    snap.current_turn === Side.RED
      ? redStepLeftMs.value
      : snap.current_turn === Side.BLACK
        ? blackStepLeftMs.value
        : 0;
  const activeTotalMs =
    snap.current_turn === Side.RED
      ? redTotalLeftMs.value
      : snap.current_turn === Side.BLACK
        ? blackTotalLeftMs.value
        : 0;
  if (activeStepMs <= 0 || activeTotalMs <= 0) {
    lastCountdownTickKey = '';
    return;
  }
  const effectiveMs = Math.min(activeStepMs, activeTotalMs);
  const sec = Math.ceil(effectiveMs / CLOCK_TICK_MS);
  if (sec >= 1 && sec <= LOW_TIME_WARN_SEC) {
    const tickKey = `${snap.room_id}:${snap.move_count}:${snap.current_turn}:${sec}`;
    if (tickKey !== lastCountdownTickKey) {
      lastCountdownTickKey = tickKey;
      soundEngine.playCountdownTick(sec <= LOW_TIME_URGENT_SEC);
    }
  } else {
    lastCountdownTickKey = '';
  }
}

function syncClocksFromSnapshot(snap: RoomSnapshot): void {
  redStepLeftMs.value = Math.max(0, snap.red_player.step_left_ms || 0);
  redTotalLeftMs.value = Math.max(0, snap.red_player.total_left_ms || 0);
  blackStepLeftMs.value = Math.max(0, snap.black_player.step_left_ms || 0);
  blackTotalLeftMs.value = Math.max(0, snap.black_player.total_left_ms || 0);
  lastClockTickAtMs = Date.now();
  triggerLowTimeCountdownTick();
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

const selectedLegalTargets = computed<Position[]>(() => {
  if (
    activeReplay.value ||
    !snapshot.value ||
    snapshot.value.state !== RoomState.PLAYING ||
    !isMyTurn.value ||
    !selectedPos.value ||
    pendingOptimisticMove.value
  ) {
    return [];
  }
  return getJieqiLegalTargets(
    snapshot.value.pieces,
    selectedPos.value,
    mySide.value,
  );
});

function redrawBoard(): void {
  if (!renderer) return;
  if (activeReplay.value && currentReplayFrame.value) {
    const frame = currentReplayFrame.value;
    const replayPerspective =
      activeReplay.value.mySide === Side.BLACK
        ? manualFlip.value
          ? Side.RED
          : Side.BLACK
        : manualFlip.value
          ? Side.BLACK
          : Side.RED;
    const fallbackOwnSkinId =
      mySkins.value.piece_skin_id || DEFAULT_PIECE_SKIN_ID;
    const replayRedSkinId =
      activeReplay.value.redPieceSkinId ??
      (activeReplay.value.mySide === Side.RED
        ? fallbackOwnSkinId
        : effectiveAiPieceSkinId.value);
    const replayBlackSkinId =
      activeReplay.value.blackPieceSkinId ??
      (activeReplay.value.mySide === Side.BLACK
        ? fallbackOwnSkinId
        : effectiveAiPieceSkinId.value);
    renderer.render({
      pieces: frame.pieces,
      selected: null,
      lastMove: frame.move,
      hintMove: currentReplayAnalysis.value
        ? {
            from: currentReplayAnalysis.value.from,
            to: currentReplayAnalysis.value.to,
          }
        : null,
      perspective: replayPerspective,
      boardSkinId: activeBoardSkinId.value,
      redPieceSkinId: replayRedSkinId,
      blackPieceSkinId: replayBlackSkinId,
    });
    return;
  }
  if (!snapshot.value) {
    renderer.drawEmptyBoard(perspective.value, activeBoardSkinId.value);
    return;
  }
  renderer.render({
    pieces: displayPieces.value,
    selected: selectedPos.value,
    legalTargets: selectedLegalTargets.value,
    lastMove: lastMove.value,
    hintMove: hintMove.value,
    perspective: perspective.value,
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

function handleUseItem(itemId: number): void {
  if (!loggedIn.value || isUsingItem.value) return;
  if (isGuest.value) {
    showToast('游客账号暂不支持使用道具，请先注册正式账号');
    return;
  }
  isUsingItem.value = true;
  wsClient.send(CmdId.USE_ITEM_REQ, { item_id: itemId });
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
  showToast('正在保存棋谱');
}

function handleEnvelope(env: WsEnvelope): void {
  if (env.code !== ErrorCode.OK && env.cmd !== CmdId.KICK_OUT_NOTIFY) {
    if (env.cmd === CmdId.LOGIN_RESP) {
      if (env.code === ErrorCode.UNAUTHORIZED) {
        myToken.value = '';
        clearStoredAuthToken();
        loggedIn.value = false;
        isGuest.value = false;
      }
      settlePendingAuthLogin(false);
      if (pendingUrlJoinRoomId) {
        authReturnView.value = 'jieqi';
        openAuthView('login');
        showToast('请先登录后进入房间');
        return;
      }
    }
    if (env.cmd === CmdId.MATCH_START_RESP) {
      isMatching.value = false;
      pendingOptimisticMove.value = null;
      stopMatchTimer();
    }
    if (env.cmd === CmdId.SHOP_BUY_REQ || env.cmd === CmdId.SHOP_BUY_RESP) {
      pendingOrderNos.value = {};
    }
    if (env.cmd === CmdId.HINT_REQ || env.cmd === CmdId.HINT_RESP) {
      isRequestingHint.value = false;
      pendingHintContext.value = null;
    }
    if (
      env.cmd === CmdId.DRAW_OFFER_REQ ||
      env.cmd === CmdId.DRAW_OFFER_RESP ||
      env.cmd === CmdId.DRAW_REPLY_REQ
    ) {
      isOfferingDraw.value = false;
    }
    if (
      env.cmd === CmdId.UNDO_REQ ||
      env.cmd === CmdId.UNDO_RESP ||
      env.cmd === CmdId.UNDO_REPLY_REQ ||
      env.cmd === CmdId.ROOM_SNAPSHOT_NOTIFY
    ) {
      pendingUndoRequest.value = false;
      isRequestingUndo.value = false;
    }
    if (
      env.cmd === CmdId.ROOM_SNAPSHOT_REQ ||
      env.cmd === CmdId.ROOM_SNAPSHOT_NOTIFY
    ) {
      settlePendingRoomRestore();
    }
    if (env.cmd === CmdId.UPDATE_PROFILE_REQ || env.cmd === CmdId.UPDATE_PROFILE_RESP) {
      isUpdatingProfile.value = false;
    }
    if (env.cmd === CmdId.USE_ITEM_REQ || env.cmd === CmdId.USE_ITEM_RESP) {
      isUsingItem.value = false;
    }
    if (env.cmd === CmdId.LEAVE_ROOM_REQ || env.cmd === CmdId.LEAVE_ROOM_RESP) {
      if (pendingReloadAfterLeave) {
        pendingReloadAfterLeave = false;
        clearReloadAfterLeaveTimer();
        window.location.reload();
        return;
      }
    }
    if (env.cmd === CmdId.ANALYZE_REQ || env.cmd === CmdId.ANALYZE_RESP) {
      handleAnalyzeError();
    }
    const isMoveRejection =
      env.cmd === CmdId.MOVE_BROADCAST || env.cmd === CmdId.MOVE_REQ;
    if (isMoveRejection) {
      if (pendingOptimisticMove.value) {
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
      } else if (selectedPos.value) {
        renderer?.animateInvalidMove(selectedPos.value);
      }
      soundEngine.playInvalid();
      if (
        env.code === ErrorCode.GAME_ALREADY_OVER &&
        snapshot.value &&
        snapshot.value.state === RoomState.PLAYING &&
        snapshot.value.room_id
      ) {
        wsClient.send(CmdId.ROOM_SNAPSHOT_REQ, {
          room_id: snapshot.value.room_id,
        });
      }
      return;
    }
    if (
      env.code === ErrorCode.GAME_ALREADY_OVER &&
      snapshot.value &&
      snapshot.value.state === RoomState.PLAYING &&
      snapshot.value.room_id
    ) {
      wsClient.send(CmdId.ROOM_SNAPSHOT_REQ, {
        room_id: snapshot.value.room_id,
      });
    }
    showToast(env.message || '操作失败');
    return;
  }

  switch (env.cmd) {
    case CmdId.LOGIN_RESP: {
      const data = env.payload as LoginResp;
      const prevUid = myUid.value;
      const uidChanged = prevUid !== 0 && prevUid !== data.uid;
      if (uidChanged) {
        shopItems.value = [];
        if (!data.room_id) {
          resetBoardAndMatchState();
        }
      }
      myUid.value = data.uid;
      myUsername.value = data.username || '';
      myNickname.value = data.nickname;
      isGuest.value =
        data.is_guest ?? data.nickname.startsWith(GUEST_NICKNAME_PREFIX);
      myAvatarId.value = data.avatar_id || '';
      remainingRenames.value = data.remaining_renames ?? WEEKLY_FREE_RENAMES;
      renameInput.value = data.nickname;
      loadSavedReplaysForUser(data.uid);
      myToken.value = data.token;
      myElo.value = data.elo;
      myWins.value = data.wins;
      myLosses.value = data.losses;
      myDraws.value = data.draws ?? 0;
      myPvEStats.value = data.pve_stats
        ? {
            easy: { ...data.pve_stats.easy },
            medium: { ...data.pve_stats.medium },
            master: { ...data.pve_stats.master },
          }
        : emptyPvEStats();
      myPvPStats.value = data.pvp_stats
        ? { ...data.pvp_stats }
        : { wins: 0, losses: 0, draws: 0 };
      myPoints.value = data.points ?? DEFAULT_INITIAL_POINTS;
      mySkins.value = data.skins
        ? { ...data.skins }
        : {
            board_skin_id: DEFAULT_BOARD_SKIN_ID,
            piece_skin_id: DEFAULT_PIECE_SKIN_ID,
          };
      loadAiPieceSkinForUid(data.uid);
      loggedIn.value = true;
      tabTakenOver.value = false;
      kickedModalOpen.value = false;
      try {
        sessionChannel?.postMessage({
          type: 'tab_takeover',
          tabId: TAB_ID,
          uid: data.uid,
        });
      } catch {
        // Ignore BroadcastChannel posting errors.
      }
      settlePendingAuthLogin(true);
      const persistSession = isPersistentAuthSession && !isGuest.value;
      saveStoredAuthToken(data.token, persistSession);
      saveStoredNickname(data.nickname, persistSession);
      requestLeaderboard();
      requestShopList();
      redrawBoard();
      if (data.room_id) {
        if (pendingUrlJoinRoomId && pendingUrlJoinRoomId !== data.room_id) {
          pendingUrlJoinRoomId = '';
          showToast('当前有进行中的对局，请先结束或离开');
        } else if (pendingUrlJoinRoomId === data.room_id) {
          pendingUrlJoinRoomId = '';
        }
        joinRoomIdInput.value = data.room_id;
        void restoreActiveRoomOnLogin(data.room_id);
      } else if (pendingUrlJoinRoomId) {
        const directRoomId = pendingUrlJoinRoomId;
        pendingUrlJoinRoomId = '';
        void triggerUrlDirectJoin(directRoomId);
      } else if (
        !activeReplay.value &&
        (pvpLobbyState.value !== null || snapshot.value !== null)
      ) {
        const wasInGameView = currentView.value === 'game';
        resetBoardAndMatchState();
        if (wasInGameView) {
          currentView.value = 'home';
          showToast('房间已过期或已关闭');
        }
      }
      break;
    }

    case CmdId.UPDATE_PROFILE_RESP: {
      const resp = env.payload as UpdateProfileResp;
      isUpdatingProfile.value = false;
      if (resp.gift_redeemed) {
        const delta = resp.gift_delta ?? 1_000_000;
        myPoints.value =
          typeof resp.points === 'number'
            ? resp.points
            : myPoints.value + delta;
        renameInput.value = resp.nickname;
        remainingRenames.value = resp.remaining_renames;
        showToast(`兑换成功，积分 +${delta.toLocaleString()}`);
        break;
      }
      const nickChanged = resp.nickname !== myNickname.value;
      myNickname.value = resp.nickname;
      renameInput.value = resp.nickname;
      myAvatarId.value = resp.avatar_id || '';
      remainingRenames.value = resp.remaining_renames;
      saveStoredNickname(
        resp.nickname,
        isPersistentAuthSession && !isGuest.value,
      );
      requestLeaderboard();
      showToast(nickChanged ? '昵称已更新' : '头像已更新');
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
      clearPveReadyTimer();
      pveReadyStage.value = 'none';
      currentView.value = 'game';
      isMatching.value = false;
      pendingOptimisticMove.value = null;
      pendingUndoRequest.value = false;
      hintMove.value = null;
      isRequestingHint.value = false;
      pendingHintContext.value = null;
      isOfferingDraw.value = false;
      stopMatchTimer();
      lastMove.value = null;
      isCheck.value = false;
      lastSettlement.value = null;
      roomMessages.value = [];
      unreadChatCount.value = 0;
      renderer?.cancelAnimations();
      if (found.match_id) {
        lastMatchId.value = found.match_id;
      }
      break;
    }

    case CmdId.CHAT_BROADCAST: {
      const msg = env.payload as ChatBroadcast;
      if (msg.channel === ChatChannel.ROOM) {
        const key = chatMessageKey(msg);
        const alreadyExists = roomMessages.value.some(
          (existing) => chatMessageKey(existing) === key,
        );
        if (!alreadyExists) {
          roomMessages.value = [...roomMessages.value, msg].slice(
            -MAX_CHAT_HISTORY,
          );
          if (chatPopoverOpen.value) {
            scrollChatFeedToBottom();
          } else if (
            msg.sender_uid !== myUid.value &&
            receiveOpponentChat.value
          ) {
            unreadChatCount.value += 1;
          }
        }
      }
      break;
    }

    case CmdId.CHAT_HISTORY_NOTIFY: {
      const hist = env.payload as ChatHistoryNotify;
      if (
        hist &&
        Array.isArray(hist.messages) &&
        snapshot.value?.room_id &&
        hist.room_id === snapshot.value.room_id
      ) {
        mergeRoomMessages(hist.messages);
        if (chatPopoverOpen.value) {
          scrollChatFeedToBottom();
        }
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
        myWins.value = selfEntry.wins;
        myLosses.value = selfEntry.losses;
      }
      break;
    }

    case CmdId.ROOM_SNAPSHOT_NOTIFY: {
      const snap = env.payload as RoomSnapshot;
      clearPveReadyTimer();
      pveReadyStage.value = 'none';
      const isRestoringThisRoom =
        pendingRoomRestoreId !== null &&
        (pendingRoomRestoreId === '*' || pendingRoomRestoreId === snap.room_id);
      const deferGameView = isRestoringThisRoom || isPreloadingAssets.value;
      if (!deferGameView) {
        currentView.value = 'game';
      }
      const prevPieces = snapshot.value?.pieces ?? [];
      const prevMoveCount = snapshot.value?.move_count ?? 0;
      const isDifferentRoom =
        !snapshot.value || snapshot.value.room_id !== snap.room_id;
      const isNewRoom =
        isDifferentRoom ||
        (Boolean(snap.match_id) &&
          Boolean(snapshot.value?.match_id) &&
          snapshot.value?.match_id !== snap.match_id);
      const isUndoReset =
        !isNewRoom &&
        snap.move_count < prevMoveCount &&
        (pendingUndoRequest.value || isPvPRoom.value);
      const wasPvEUndo = pendingUndoRequest.value && isPvERoom.value;
      pendingUndoRequest.value = false;
      isRequestingUndo.value = false;
      snapshot.value = snap;
      pendingOptimisticMove.value = null;
      hintMove.value = null;
      isRequestingHint.value = false;
      pendingHintContext.value = null;
      if (snap.match_id) {
        lastMatchId.value = snap.match_id;
      }
      selectedPos.value = null;
      syncClocksFromSnapshot(snap);
      if (isNewRoom) {
        clearPvPRequestStates(true, true);
        clearReplayState();
        manualFlip.value = false;
        activeGameFrames.value = [
          {
            moveNumber: snap.move_count,
            turn: snap.current_turn,
            move: null,
            pieces: snap.pieces.map((p) => ({ ...p })),
          },
        ];
        renderer?.cancelAnimations();
        lastMove.value = null;
        isCheck.value = false;
        if (isDifferentRoom) {
          roomMessages.value = [];
          unreadChatCount.value = 0;
        }
        lastSettlement.value = null;
        roomDialogMode.value = null;
        if (activeDrawer.value === 'create' || activeDrawer.value === 'join') {
          activeDrawer.value = null;
        }
      } else if (isUndoReset) {
        if (activeGameFrames.value.length > snap.move_count + 1) {
          activeGameFrames.value = activeGameFrames.value.slice(
            0,
            snap.move_count + 1,
          );
        }
        lastMove.value = null;
        isCheck.value = false;
        const prevById = new Map<number, VisiblePiece>();
        for (const p of prevPieces) {
          prevById.set(p.piece_id, p);
        }
        const undoMoves: UndoMoveItem[] = [];
        const undoRevived: UndoReviveItem[] = [];
        for (const after of snap.pieces) {
          const before = prevById.get(after.piece_id);
          if (!before) {
            undoRevived.push({ piece: { ...after } });
            continue;
          }
          if (
            before.row !== after.row ||
            before.col !== after.col ||
            before.is_hidden !== after.is_hidden
          ) {
            undoMoves.push({
              from: { row: before.row, col: before.col },
              to: { row: after.row, col: after.col },
              side: after.side,
              beforeType: before.type,
              beforeIsHidden: before.is_hidden,
              afterType: after.type,
              afterIsHidden: after.is_hidden,
              rehide: !before.is_hidden && after.is_hidden,
            });
          }
        }
        // Stagger opponent (AI) returning first, then player's piece
        undoMoves.sort((a, b) => {
          const aOwn = a.side === mySide.value ? 1 : 0;
          const bOwn = b.side === mySide.value ? 1 : 0;
          return aOwn - bOwn;
        });
        undoMoves.forEach((m, idx) => {
          m.delayMs = idx * 65;
        });
        undoRevived.forEach((r, idx) => {
          r.delayMs = idx * 45;
        });
        if (undoMoves.length > 0 || undoRevived.length > 0) {
          renderer?.animateUndo({ moves: undoMoves, revived: undoRevived });
        } else {
          renderer?.cancelAnimations();
        }
        soundEngine.playSelect();
        if (wasPvEUndo) {
          showToast('已悔棋');
        }
      }
      if (snap.state === RoomState.PLAYING) {
        if (pvpLobbyState.value) {
          if (pvpLobbyState.value.room_id === snap.room_id) {
            if (pvpLobbyState.value.phase !== 'playing') {
              pvpLobbyState.value = {
                ...pvpLobbyState.value,
                phase: 'playing',
              };
            }
          } else {
            pvpLobbyState.value = null;
          }
        }
      } else {
        isCheck.value = false;
      }
      if (isRestoringThisRoom) {
        settlePendingRoomRestore();
      }
      if (!deferGameView) {
        redrawBoard();
      }
      break;
    }

    case CmdId.HINT_RESP: {
      const resp = env.payload as HintResp;
      const pending = pendingHintContext.value;
      const snap = snapshot.value;
      const matchesCurrentTurn =
        pending !== null &&
        snap !== null &&
        snap.room_id === resp.room_id &&
        pending.roomId === resp.room_id &&
        pending.moveCount === snap.move_count &&
        (resp.move_count === undefined || resp.move_count === snap.move_count) &&
        snap.state === RoomState.PLAYING &&
        isMyTurn.value;

      if (matchesCurrentTurn) {
        isRequestingHint.value = false;
        pendingHintContext.value = null;
        hintMove.value = {
          from: { ...resp.from },
          to: { ...resp.to },
        };
        soundEngine.playSelect();
        redrawBoard();
      } else if (!pending) {
        isRequestingHint.value = false;
      }
      break;
    }

    case CmdId.DRAW_OFFER_RESP: {
      const resp = env.payload as DrawOfferResp;
      if (typeof resp.remaining_count === 'number') {
        pvpDrawRemaining.value = Math.max(0, resp.remaining_count);
      } else if (resp.pending && isPvPRoom.value) {
        pvpDrawRemaining.value = Math.max(0, pvpDrawRemaining.value - 1);
      }
      if (resp.pending) {
        isOfferingDraw.value = true;
        if (isPvPRoom.value) {
          pvpDrawUsedThisTurn.value = true;
        }
        showToast(resp.message || '已向对手发送和棋请求，等待对方回应');
        break;
      }
      isOfferingDraw.value = false;
      if (resp.accepted) {
        showToast(resp.message || '双方同意和棋');
      } else if (resp.message) {
        showToast(resp.message);
      } else if (isPvERoom.value) {
        showToast('AI 评估当前占优，婉拒了你的和棋请求');
      }
      break;
    }

    case CmdId.DRAW_OFFER_NOTIFY: {
      const notify = env.payload as DrawOfferNotify;
      if (!notify) break;
      if (
        notify.active &&
        snapshot.value &&
        snapshot.value.room_id === notify.room_id &&
        snapshot.value.state === RoomState.PLAYING
      ) {
        incomingDrawOffer.value = {
          roomId: notify.room_id,
          fromNickname: notify.from_nickname || '对手',
        };
      } else if (
        !notify.active &&
        (!incomingDrawOffer.value ||
          incomingDrawOffer.value.roomId === notify.room_id)
      ) {
        incomingDrawOffer.value = null;
      }
      break;
    }

    case CmdId.UNDO_OFFER_NOTIFY: {
      const notify = env.payload as UndoOfferNotify;
      if (!notify) break;
      if (
        notify.active &&
        snapshot.value &&
        snapshot.value.room_id === notify.room_id &&
        snapshot.value.state === RoomState.PLAYING
      ) {
        const timeoutMs = Math.max(1, notify.timeout_sec ?? 10) * 1000;
        const expiresAtMs =
          notify.expires_at_ms && notify.expires_at_ms > Date.now()
            ? notify.expires_at_ms
            : Date.now() + timeoutMs;
        incomingUndoOffer.value = {
          roomId: notify.room_id,
          fromNickname: notify.from_nickname || '对手',
          steps: notify.steps || 1,
          expiresAtMs,
        };
        startUndoOfferCountdown(expiresAtMs);
      } else if (
        !notify.active &&
        (!incomingUndoOffer.value ||
          incomingUndoOffer.value.roomId === notify.room_id)
      ) {
        incomingUndoOffer.value = null;
        stopUndoOfferCountdown();
      }
      break;
    }

    case CmdId.UNDO_RESP: {
      const resp = env.payload as UndoResp;
      if (!resp) break;
      if (typeof resp.remaining_count === 'number') {
        pvpUndoRemaining.value = Math.max(0, resp.remaining_count);
      } else if (resp.pending && isPvPRoom.value) {
        pvpUndoRemaining.value = Math.max(0, pvpUndoRemaining.value - 1);
      }
      if (resp.pending) {
        isRequestingUndo.value = true;
        if (isPvPRoom.value) {
          pvpUndoUsedThisTurn.value = true;
        }
        showToast(resp.message || '已向对手发送悔棋请求，等待对方回应');
        break;
      }
      isRequestingUndo.value = false;
      pendingUndoRequest.value = false;
      if (resp.message) {
        showToast(resp.message);
      }
      break;
    }

    case CmdId.ANALYZE_RESP: {
      handleAnalyzeResp(env.payload as AnalyzeResp);
      break;
    }

    case CmdId.LEAVE_ROOM_RESP: {
      if (pendingReloadAfterLeave) {
        pendingReloadAfterLeave = false;
        clearReloadAfterLeaveTimer();
        window.location.reload();
      }
      break;
    }

    case CmdId.MOVE_BROADCAST: {
      const bc = env.payload as MoveBroadcast;
      const currentSnap = snapshot.value;
      if (
        currentSnap &&
        currentSnap.room_id === bc.snapshot.room_id &&
        (!currentSnap.match_id ||
          !bc.snapshot.match_id ||
          currentSnap.match_id === bc.snapshot.match_id) &&
        currentSnap.state === RoomState.FINISHED &&
        bc.snapshot.state !== RoomState.FINISHED
      ) {
        pendingOptimisticMove.value = null;
        break;
      }
      clearPvPRequestStates(bc.actor_uid === myUid.value);
      const movedPiece = bc.snapshot.pieces.find(
        (p) => p.row === bc.move.to.row && p.col === bc.move.to.col,
      );
      const prevCapturedPiece = bc.captured
        ? snapshot.value?.pieces.find(
            (p) => p.row === bc.move.to.row && p.col === bc.move.to.col,
          ) ?? null
        : null;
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
            captured: bc.captured,
            capturedPiece: prevCapturedPiece,
          });
        } else {
          renderer.animateMove({
            from: bc.move.from,
            to: bc.move.to,
            side: movedPiece.side,
            finalType: movedPiece.type,
            revealed: bc.revealed,
            finalIsHidden: movedPiece.is_hidden,
            captured: bc.captured,
            capturedPiece: prevCapturedPiece,
          });
        }
      }

      snapshot.value = bc.snapshot;
      activeGameFrames.value = [
        ...activeGameFrames.value,
        {
          moveNumber: bc.snapshot.move_count,
          turn: bc.snapshot.current_turn,
          move: { from: { ...bc.move.from }, to: { ...bc.move.to } },
          pieces: bc.snapshot.pieces.map((p) => ({ ...p })),
          revealed: bc.revealed,
          captured: bc.captured,
          actorSide: movedPiece?.side,
        },
      ];
      if (bc.snapshot.match_id) {
        lastMatchId.value = bc.snapshot.match_id;
      }
      lastMove.value = bc.move;
      selectedPos.value = null;
      hintMove.value = null;
      isRequestingHint.value = false;
      pendingHintContext.value = null;
      isCheck.value = bc.is_check;
      syncClocksFromSnapshot(bc.snapshot);
      redrawBoard();

      if (bc.captured) {
        soundEngine.playCapture();
      } else if (bc.revealed) {
        soundEngine.playFlip();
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
      const activeRoomId =
        snapshot.value?.room_id || pvpLobbyState.value?.room_id || '';
      if (!activeRoomId || (over.room_id && over.room_id !== activeRoomId)) {
        // 忽略已主动离开的旧房间终局推送，避免打断当前大厅或新房间界面。
        requestLeaderboard();
        break;
      }
      pendingOptimisticMove.value = null;
      hintMove.value = null;
      isRequestingHint.value = false;
      pendingHintContext.value = null;
      clearPvPRequestStates(true, true);
      isCheck.value = false;
      if (
        over.reason === GameOverReason.STEP_TIMEOUT ||
        over.reason === GameOverReason.TOTAL_TIMEOUT
      ) {
        if (over.winner === Side.RED) {
          blackStepLeftMs.value = 0;
          if (over.reason === GameOverReason.TOTAL_TIMEOUT) {
            blackTotalLeftMs.value = 0;
          }
        } else if (over.winner === Side.BLACK) {
          redStepLeftMs.value = 0;
          if (over.reason === GameOverReason.TOTAL_TIMEOUT) {
            redTotalLeftMs.value = 0;
          }
        }
      } else if (over.reason === GameOverReason.DISCONNECT_TIMEOUT) {
        if (
          over.winner === Side.RED &&
          blackStepLeftMs.value <= CLOCK_ZERO_CLAMP_THRESHOLD_MS
        ) {
          blackStepLeftMs.value = 0;
        } else if (
          over.winner === Side.BLACK &&
          redStepLeftMs.value <= CLOCK_ZERO_CLAMP_THRESHOLD_MS
        ) {
          redStepLeftMs.value = 0;
        }
      }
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
          red_player: {
            ...snapshot.value.red_player,
            step_left_ms: redStepLeftMs.value,
            total_left_ms: redTotalLeftMs.value,
          },
          black_player: {
            ...snapshot.value.black_player,
            step_left_ms: blackStepLeftMs.value,
            total_left_ms: blackTotalLeftMs.value,
          },
        };
      }
      if (myUid.value === over.red_uid) {
        if (over.red_elo !== undefined) {
          myElo.value = over.red_elo;
        }
        if (over.red_points !== undefined && over.red_points > 0) {
          myPoints.value = over.red_points;
        }
        if (over.red_pve_stats) {
          myPvEStats.value = {
            easy: { ...over.red_pve_stats.easy },
            medium: { ...over.red_pve_stats.medium },
            master: { ...over.red_pve_stats.master },
          };
        }
        if (over.red_pvp_stats) {
          myPvPStats.value = { ...over.red_pvp_stats };
        }
        if (over.winner === Side.RED) myWins.value += 1;
        else if (over.winner === Side.BLACK) myLosses.value += 1;
        else myDraws.value += 1;
      } else if (myUid.value === over.black_uid) {
        if (over.black_elo !== undefined) {
          myElo.value = over.black_elo;
        }
        if (over.black_points !== undefined && over.black_points > 0) {
          myPoints.value = over.black_points;
        }
        if (over.black_pve_stats) {
          myPvEStats.value = {
            easy: { ...over.black_pve_stats.easy },
            medium: { ...over.black_pve_stats.medium },
            master: { ...over.black_pve_stats.master },
          };
        }
        if (over.black_pvp_stats) {
          myPvPStats.value = { ...over.black_pvp_stats };
        }
        if (over.winner === Side.BLACK) myWins.value += 1;
        else if (over.winner === Side.RED) myLosses.value += 1;
        else myDraws.value += 1;
      }
      if (over.winner !== Side.NONE) {
        const isMyWin =
          (myUid.value === over.red_uid && over.winner === Side.RED) ||
          (myUid.value === over.black_uid && over.winner === Side.BLACK);
        const isMyLoss =
          (myUid.value === over.red_uid && over.winner === Side.BLACK) ||
          (myUid.value === over.black_uid && over.winner === Side.RED);
        if (isMyWin) {
          soundEngine.playWin();
        } else if (isMyLoss) {
          soundEngine.playLose();
        }
      }
      requestLeaderboard();
      requestShopList();
      if (myUid.value > 0 && snapshot.value && activeGameFrames.value.length > 0) {
        const snap = snapshot.value;
        const myGameSide: SideValue =
          snap.red_player.uid === myUid.value
            ? Side.RED
            : snap.black_player.uid === myUid.value
              ? Side.BLACK
              : Side.RED;
        const oppName =
          myGameSide === Side.RED
            ? snap.black_player.nickname || '对手'
            : snap.red_player.nickname || '对手';
        const saved: SavedReplay = {
          id: over.match_id || `${over.room_id}-${Date.now()}`,
          uid: myUid.value,
          opponentName: oppName,
          isPvE: isPvERoom.value,
          aiDifficulty: isPvERoom.value ? selectedAiDifficulty.value : undefined,
          mySide: myGameSide,
          winner: over.winner,
          reason: over.reason,
          totalMoves: snap.move_count,
          finishedAtMs: Date.now(),
          frames: activeGameFrames.value.map((f) => ({
            ...f,
            move: f.move
              ? { from: { ...f.move.from }, to: { ...f.move.to } }
              : null,
            pieces: f.pieces.map((p) => ({ ...p })),
          })),
          analysis: {},
          redPieceSkinId: redPieceSkinId.value,
          blackPieceSkinId: blackPieceSkinId.value,
          redAvatar:
            snap.red_player.avatar_id || pvpLobbyState.value?.red_avatar || undefined,
          blackAvatar:
            snap.black_player.avatar_id ||
            pvpLobbyState.value?.black_avatar ||
            undefined,
        };
        saveCompletedReplay(saved);
      }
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
        board_skin_id: equippedBoard?.skin_id ?? DEFAULT_BOARD_SKIN_ID,
        piece_skin_id: equippedPiece?.skin_id ?? DEFAULT_PIECE_SKIN_ID,
      };
      if (
        aiPieceSkinId.value > 0 &&
        !shopItems.value.some(
          (i) =>
            i.category === SkinCategory.PIECE &&
            i.owned &&
            i.skin_id === aiPieceSkinId.value,
        )
      ) {
        aiPieceSkinId.value = 0;
      }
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

    case CmdId.USE_ITEM_RESP: {
      const resp = env.payload as UseItemResp;
      isUsingItem.value = false;
      remainingRenames.value = resp.remaining_renames;
      shopItems.value = shopItems.value.map((item) =>
        item.skin_id === resp.item_id
          ? {
              ...item,
              owned_count: resp.remaining_count,
              owned: resp.remaining_count > 0,
            }
          : item,
      );
      showToast('已使用改名卡，获得 1 次改名机会');
      requestShopList();
      break;
    }

    case CmdId.ROOM_LOBBY_NOTIFY: {
      const notify = env.payload as RoomLobbyNotify;
      if (!notify) break;
      if (notify.phase === 'closed') {
        clearPvPRequestStates();
        pvpLobbyState.value = null;
        hudTimePickerOpen.value = false;
        snapshot.value = null;
        lastSettlement.value = null;
        roomMessages.value = [];
        unreadChatCount.value = 0;
        if (notify.notice) {
          showToast(notify.notice);
        }
        currentView.value = 'home';
        break;
      }
      const prevLobby = pvpLobbyState.value;
      const timeControlChanged =
        !prevLobby ||
        prevLobby.total_timeout_ms !== notify.total_timeout_ms ||
        prevLobby.step_timeout_ms !== notify.step_timeout_ms;
      pvpLobbyState.value = notify;
      if (notify.phase === 'playing') {
        hudTimePickerOpen.value = false;
        lastSettlement.value = null;
      } else if (
        (notify.phase === 'pregame' || timeControlChanged) &&
        notify.total_timeout_ms > 0 &&
        notify.step_timeout_ms > 0
      ) {
        redStepLeftMs.value = notify.step_timeout_ms;
        blackStepLeftMs.value = notify.step_timeout_ms;
        redTotalLeftMs.value = notify.total_timeout_ms;
        blackTotalLeftMs.value = notify.total_timeout_ms;
      }
      const matchedPreset = PVP_TIME_PRESETS.find(
        (p) =>
          p.totalMs === notify.total_timeout_ms &&
          p.stepMs === notify.step_timeout_ms,
      );
      if (matchedPreset) {
        selectedPvpPresetId.value = matchedPreset.id;
      }
      if (notify.notice) {
        showToast(notify.notice);
      }
      break;
    }

    case CmdId.PEER_PRESENCE_NOTIFY: {
      const ev = env.payload as PeerPresenceNotify;
      if (!ev || !snapshot.value || snapshot.value.room_id !== ev.room_id) {
        break;
      }
      if (snapshot.value.red_player.uid === ev.uid) {
        snapshot.value = {
          ...snapshot.value,
          red_player: { ...snapshot.value.red_player, online: ev.online },
        };
      } else if (snapshot.value.black_player.uid === ev.uid) {
        snapshot.value = {
          ...snapshot.value,
          black_player: { ...snapshot.value.black_player, online: ev.online },
        };
      }
      break;
    }

    case CmdId.KICK_OUT_NOTIFY: {
      clearPveReadyTimer();
      pveReadyStage.value = 'none';
      pvpLobbyState.value = null;
      loggedIn.value = false;
      isGuest.value = false;
      isMatching.value = false;
      pendingOptimisticMove.value = null;
      hintMove.value = null;
      isRequestingHint.value = false;
      pendingHintContext.value = null;
      clearPvPRequestStates();
      isUsingItem.value = false;
      stopMatchTimer();
      connNotice.value = '';
      kickedModalOpen.value = true;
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
      pendingOptimisticMove.value = null;
      hintMove.value = null;
      isRequestingHint.value = false;
      pendingHintContext.value = null;
      clearPvPRequestStates();
      isUsingItem.value = false;
      stopMatchTimer();
      return;
    }
    if (status === 'connected') {
      if (myToken.value) {
        wsClient.send(CmdId.LOGIN_REQ, { token: myToken.value });
      } else if (
        myNickname.value &&
        myNickname.value.startsWith(GUEST_NICKNAME_PREFIX)
      ) {
        wsClient.send(CmdId.LOGIN_REQ, {
          nickname: myNickname.value,
          is_guest: true,
        });
      }
    }
  },
  onEnvelope: handleEnvelope,
});

let pendingAuthResolvers: Array<(ok: boolean) => void> = [];
let pendingAuthTimer: number | null = null;
const GUEST_AUTH_TIMEOUT_MS = 6_000;

function settlePendingAuthLogin(ok: boolean): void {
  if (pendingAuthTimer !== null) {
    window.clearTimeout(pendingAuthTimer);
    pendingAuthTimer = null;
  }
  const resolvers = pendingAuthResolvers;
  pendingAuthResolvers = [];
  for (const resolve of resolvers) {
    resolve(ok);
  }
}

function resetBoardAndMatchState(): void {
  clearPveReadyTimer();
  pveReadyStage.value = 'none';
  pvpLobbyState.value = null;
  hudTimePickerOpen.value = false;
  lastCountdownTickKey = '';
  settlePendingRoomRestore();
  stopMatchTimer();
  stopBatchAnalysis();
  isMatching.value = false;
  snapshot.value = null;
  lastMove.value = null;
  selectedPos.value = null;
  pendingOptimisticMove.value = null;
  hintMove.value = null;
  isRequestingHint.value = false;
  pendingHintContext.value = null;
  pendingUndoRequest.value = false;
  clearPvPRequestStates(true, true);
  isCheck.value = false;
  lastSettlement.value = null;
  lastMatchId.value = '';
  roomMessages.value = [];
  unreadChatCount.value = 0;
  chatPopoverOpen.value = false;
  activeGameFrames.value = [];
  activeReplay.value = null;
  replayStepIndex.value = 0;
  manualFlip.value = false;
  renderer?.cancelAnimations();
}

function openAuthView(mode: AuthViewMode): void {
  closeAccountPopover();
  clearPveReadyTimer();
  pveReadyStage.value = 'none';
  if (isFullscreen.value) {
    exitFullscreen();
  }
  const wasAuthView = currentView.value === 'auth';
  if (currentView.value !== 'auth' && currentView.value !== 'game') {
    authReturnView.value = currentView.value;
  }
  const effectiveMode: AuthViewMode =
    mode === 'upgrade' && !(loggedIn.value && isGuest.value) ? 'register' : mode;
  authMode.value = effectiveMode;
  currentView.value = 'auth';
  if (wasAuthView) {
    authResetNonce.value += 1;
  }
}

function switchAuthMode(mode: 'login' | 'register'): void {
  if (authMode.value === mode) return;
  authMode.value = mode;
}

function applyHttpAuthSuccess(
  resp: AuthResponse,
  successToast: string,
  rememberMe = false,
): void {
  const switchingAccount = myUid.value !== 0 && myUid.value !== resp.uid;
  if (switchingAccount) {
    resetBoardAndMatchState();
    shopItems.value = [];
    aiPieceSkinId.value = 0;
    mySkins.value = {
      board_skin_id: DEFAULT_BOARD_SKIN_ID,
      piece_skin_id: DEFAULT_PIECE_SKIN_ID,
    };
    redrawBoard();
  }
  myToken.value = resp.token;
  myUid.value = resp.uid;
  myUsername.value = resp.username || '';
  myNickname.value = resp.nickname;
  myAvatarId.value = resp.avatar_id || '';
  myElo.value = resp.elo;
  isGuest.value = resp.is_guest;
  renameInput.value = resp.nickname;
  saveStoredAuthToken(resp.token, rememberMe);
  saveStoredNickname(resp.nickname, rememberMe);

  if (!wsClient.isOpen()) {
    wsClient.connect(defaultWsUrl);
  } else {
    wsClient.send(CmdId.LOGIN_REQ, { token: resp.token });
  }
  currentView.value = authReturnView.value;
  showToast(successToast);
}

function handleAuthSuccess(payload: {
  resp: AuthResponse;
  toast: string;
  rememberMe?: boolean;
}): void {
  applyHttpAuthSuccess(payload.resp, payload.toast, payload.rememberMe ?? false);
}

async function handleQuickGuestExperience(): Promise<void> {
  closeAccountPopover();
  if (loggedIn.value && isGuest.value) {
    if (currentView.value === 'auth') {
      currentView.value = authReturnView.value;
    }
    showToast(`当前已是游客身份（${myNickname.value}）`);
    return;
  }
  if (loggedIn.value && !isGuest.value) {
    handleLogout();
  }
  const ok = await ensureAuthenticatedSession();
  if (ok) {
    if (currentView.value === 'auth') {
      currentView.value = authReturnView.value;
    }
    showToast(`已以游客身份进入（${myNickname.value}）`);
  }
}

function handleLogout(): void {
  settlePendingAuthLogin(false);
  loggedIn.value = false;
  isGuest.value = false;
  isUsingItem.value = false;
  myUid.value = 0;
  myUsername.value = '';
  myNickname.value = '';
  renameInput.value = '';
  myToken.value = '';
  myAvatarId.value = '';
  myElo.value = DEFAULT_ELO;
  myWins.value = 0;
  myLosses.value = 0;
  myDraws.value = 0;
  myPoints.value = DEFAULT_INITIAL_POINTS;
  myPvEStats.value = emptyPvEStats();
  myPvPStats.value = { wins: 0, losses: 0, draws: 0 };
  clearSavedReplays();
  shopItems.value = [];
  aiPieceSkinId.value = 0;
  mySkins.value = {
    board_skin_id: DEFAULT_BOARD_SKIN_ID,
    piece_skin_id: DEFAULT_PIECE_SKIN_ID,
  };
  resetBoardAndMatchState();
  closeAccountPopover();
  clearStoredAuthToken();
  clearStoredNickname();
  wsClient.disconnect();
  redrawBoard();
  showToast('已退出登录');
}

function ensureAuthenticatedSession(): Promise<boolean> {
  if (loggedIn.value) {
    return Promise.resolve(true);
  }
  return new Promise<boolean>((resolve) => {
    const firstWaiter = pendingAuthResolvers.length === 0;
    pendingAuthResolvers.push(resolve);
    if (!firstWaiter) {
      return;
    }
    pendingAuthTimer = window.setTimeout(() => {
      settlePendingAuthLogin(false);
      showToast('连接超时，请稍后重试');
    }, GUEST_AUTH_TIMEOUT_MS);

    const guestNick = `游客_${Math.floor(RANDOM_NICK_MIN + Math.random() * RANDOM_NICK_SPAN)}`;
    myNickname.value = guestNick;
    myToken.value = '';
    clearStoredAuthToken();
    if (!wsClient.isOpen()) {
      wsClient.connect(defaultWsUrl);
    } else {
      wsClient.send(CmdId.LOGIN_REQ, { nickname: guestNick, is_guest: true });
    }
  });
}

function ensureLoggedIn(): boolean {
  if (loggedIn.value) return true;
  openAuthView('login');
  showToast('请先登录账号');
  return false;
}

interface HistoryRouteState {
  view: AppView;
  roomId?: string;
  replay?: boolean;
  authMode?: AuthViewMode;
}

let isHandlingPopState = false;
let lastSyncedHash = '';
let pendingUrlJoinRoomId = '';
let urlJoinInFlight = false;

function extractDirectRoomIdFromLocation(): string {
  const parsedHash = parseHashToRoute(window.location.hash);
  if (
    parsedHash.view === 'game' &&
    parsedHash.roomId &&
    SIX_DIGIT_ROOM_ID_RE.test(parsedHash.roomId)
  ) {
    return parsedHash.roomId;
  }
  const pathMatch = window.location.pathname.match(/^\/room\/(\d{6})\/?$/);
  if (pathMatch && pathMatch[1]) {
    return pathMatch[1];
  }
  try {
    const queryRoom = new URLSearchParams(window.location.search).get('room') || '';
    if (SIX_DIGIT_ROOM_ID_RE.test(queryRoom)) {
      return queryRoom;
    }
  } catch {
    // Ignore malformed query strings.
  }
  return '';
}

function replaceUrlToLobbyClean(): void {
  const targetHash = '#/jieqi';
  lastSyncedHash = targetHash;
  try {
    window.history.replaceState({ view: 'jieqi' }, '', `/${targetHash}`);
  } catch {
    // Ignore History API restrictions in sandboxed environments.
  }
}

async function triggerUrlDirectJoin(roomId: string): Promise<void> {
  if (!SIX_DIGIT_ROOM_ID_RE.test(roomId)) {
    return;
  }
  if (!loggedIn.value) {
    pendingUrlJoinRoomId = roomId;
    authReturnView.value = 'jieqi';
    openAuthView('login');
    showToast('请先登录后进入房间');
    return;
  }
  const activeRoomId =
    snapshot.value?.room_id || pvpLobbyState.value?.room_id || '';
  if (activeRoomId === roomId) {
    enterGameLobby();
    syncHistoryRoute(true);
    return;
  }
  if (isInPlayingMatch.value) {
    showToast('当前有进行中的对局，请先结束或离开');
    syncHistoryRoute(true);
    return;
  }
  if (urlJoinInFlight) {
    return;
  }
  urlJoinInFlight = true;
  joinRoomIdInput.value = roomId;
  try {
    await handleJoinRoom();
  } finally {
    urlJoinInFlight = false;
  }
  if (unmounted) {
    return;
  }
  const joinedRoomId =
    snapshot.value?.room_id || pvpLobbyState.value?.room_id || '';
  if (joinedRoomId !== roomId && !isInPlayingMatch.value) {
    if (currentView.value === 'game' && !activeReplay.value && !joinedRoomId) {
      navigateToView('jieqi');
    } else if (currentView.value === 'home') {
      navigateToView('jieqi');
    }
    replaceUrlToLobbyClean();
  }
}

function handleHashChange(): void {
  if (isHandlingPopState) return;
  const directRoomId = extractDirectRoomIdFromLocation();
  if (!directRoomId) return;
  const activeRoomId =
    snapshot.value?.room_id || pvpLobbyState.value?.room_id || '';
  if (directRoomId !== activeRoomId) {
    void triggerUrlDirectJoin(directRoomId);
  }
}

function computeCurrentRouteHash(): { hash: string; state: HistoryRouteState } {
  const view = currentView.value;
  if (view === 'game') {
    if (activeReplay.value) {
      return {
        hash: '#/replay',
        state: { view: 'game', replay: true },
      };
    }
    const roomId = snapshot.value?.room_id || pvpLobbyState.value?.room_id || '';
    if (roomId) {
      return {
        hash: `#/room/${encodeURIComponent(roomId)}`,
        state: { view: 'game', roomId },
      };
    }
    return {
      hash: '#/room/pve',
      state: { view: 'game' },
    };
  }
  if (view === 'auth') {
    const isRegister =
      authMode.value === 'register' || authMode.value === 'upgrade';
    return {
      hash: isRegister ? '#/auth/register' : '#/auth/login',
      state: { view: 'auth', authMode: authMode.value },
    };
  }
  if (view === 'jieqi') {
    return { hash: '#/jieqi', state: { view: 'jieqi' } };
  }
  if (view === 'xiangqi') {
    return { hash: '#/xiangqi', state: { view: 'xiangqi' } };
  }
  if (view === 'banqi') {
    return { hash: '#/banqi', state: { view: 'banqi' } };
  }
  return { hash: '#/', state: { view: 'home' } };
}

function parseHashToRoute(rawHash: string): HistoryRouteState {
  const path = (rawHash || '').replace(/^#/, '') || '/';
  if (path === '/jieqi') return { view: 'jieqi' };
  if (path === '/xiangqi') return { view: 'xiangqi' };
  if (path === '/banqi') return { view: 'banqi' };
  if (path === '/auth/login') return { view: 'auth', authMode: 'login' };
  if (path === '/auth/register') return { view: 'auth', authMode: 'register' };
  if (path === '/replay') return { view: 'game', replay: true };
  if (path.startsWith('/room/')) {
    const rawId = path.slice('/room/'.length);
    try {
      return { view: 'game', roomId: decodeURIComponent(rawId) };
    } catch {
      return { view: 'game', roomId: rawId };
    }
  }
  return { view: 'home' };
}

function syncHistoryRoute(replace = false): void {
  if (isHandlingPopState) return;
  const { hash, state } = computeCurrentRouteHash();
  if (!replace && hash === lastSyncedHash && window.location.hash === hash) {
    return;
  }
  lastSyncedHash = hash;
  try {
    if (replace) {
      window.history.replaceState(state, '', hash);
    } else {
      window.history.pushState(state, '', hash);
    }
  } catch {
    // Ignore History API restrictions in sandboxed environments.
  }
}

function initHistoryRouteFromLocation(): void {
  const directRoomId = extractDirectRoomIdFromLocation();
  const parsed = parseHashToRoute(window.location.hash);
  isHandlingPopState = true;
  try {
    if (directRoomId) {
      pendingUrlJoinRoomId = directRoomId;
      currentView.value = 'jieqi';
    } else if (
      parsed.view === 'jieqi' ||
      parsed.view === 'xiangqi' ||
      parsed.view === 'banqi' ||
      parsed.view === 'home'
    ) {
      currentView.value = parsed.view;
    } else if (parsed.view === 'auth') {
      openAuthView(parsed.authMode === 'register' ? 'register' : 'login');
    } else {
      // Cold load on #/room/... or #/replay before WS reconnect: land on home cleanly;
      // if the user has an active room, WS LOGIN_RESP will restore it automatically.
      currentView.value = 'home';
    }
  } finally {
    isHandlingPopState = false;
  }
  if (!directRoomId) {
    syncHistoryRoute(true);
  }
}

function handlePopState(ev: PopStateEvent): void {
  const state = (ev.state as HistoryRouteState | null) ?? null;
  const target = state?.view ? state : parseHashToRoute(window.location.hash);

  // 1. Pressing Back from Replay: exit replay cleanly to target lobby (default Jieqi Lobby).
  if (activeReplay.value && !target.replay) {
    isHandlingPopState = true;
    try {
      clearReplayState();
      const destView: Exclude<AppView, 'game'> =
        target.view === 'home' ||
        target.view === 'xiangqi' ||
        target.view === 'banqi' ||
        target.view === 'jieqi'
          ? target.view
          : 'jieqi';
      navigateToView(destView);
      redrawBoard();
      lastSyncedHash = window.location.hash || computeCurrentRouteHash().hash;
    } finally {
      isHandlingPopState = false;
    }
    const expected = computeCurrentRouteHash();
    if (window.location.hash !== expected.hash) {
      syncHistoryRoute(true);
    }
    return;
  }

  // 2. Pressing Back from Room view:
  if (currentView.value === 'game' && target.view !== 'game') {
    if (isInPlayingMatch.value && isPvPRoom.value) {
      syncHistoryRoute(false);
      showToast('在线对战进行中，请先认输或完成对局后再退出');
      return;
    }
    isHandlingPopState = true;
    try {
      leaveRoomConfirmOpen.value = false;
      const activeRoomId =
        snapshot.value?.room_id || pvpLobbyState.value?.room_id || '';
      if (activeRoomId && wsClient.isOpen()) {
        wsClient.send(CmdId.LEAVE_ROOM_REQ, { room_id: activeRoomId });
      }
      if (activeRoomId || snapshot.value || pvpLobbyState.value) {
        resetBoardAndMatchState();
        redrawBoard();
      }
      const destView: Exclude<AppView, 'game'> =
        target.view === 'home' ||
        target.view === 'xiangqi' ||
        target.view === 'banqi' ||
        target.view === 'jieqi'
          ? target.view
          : 'jieqi';
      navigateToView(destView);
      lastSyncedHash = window.location.hash || computeCurrentRouteHash().hash;
    } finally {
      isHandlingPopState = false;
    }
    const expected = computeCurrentRouteHash();
    if (window.location.hash !== expected.hash) {
      syncHistoryRoute(true);
    }
    return;
  }

  // 3. Navigating between non-game views (home / jieqi / xiangqi / banqi / auth):
  isHandlingPopState = true;
  try {
    if (target.view === 'auth') {
      const mode: AuthViewMode =
        target.authMode === 'register' || target.authMode === 'upgrade'
          ? target.authMode
          : 'login';
      openAuthView(mode);
    } else if (target.view === 'game') {
      const targetDirectRoomId =
        target.roomId && SIX_DIGIT_ROOM_ID_RE.test(target.roomId)
          ? target.roomId
          : '';
      const activeRoomId =
        snapshot.value?.room_id || pvpLobbyState.value?.room_id || '';
      if (targetDirectRoomId && targetDirectRoomId !== activeRoomId) {
        isHandlingPopState = false;
        void triggerUrlDirectJoin(targetDirectRoomId);
        return;
      }
      if (hasActiveRoom.value || snapshot.value || activeReplay.value) {
        enterGameLobby();
      } else {
        navigateToView('jieqi');
      }
    } else {
      navigateToView(target.view);
    }
    lastSyncedHash = window.location.hash || computeCurrentRouteHash().hash;
  } finally {
    isHandlingPopState = false;
  }
  const expected = computeCurrentRouteHash();
  if (window.location.hash !== expected.hash) {
    syncHistoryRoute(true);
  }
}

watch(
  [
    currentView,
    () => Boolean(activeReplay.value),
    () => snapshot.value?.room_id || pvpLobbyState.value?.room_id || '',
    authMode,
  ],
  ([nextView, nextReplay], [prevView, prevReplay]) => {
    if (isHandlingPopState) return;
    const isSameLogicalScreen =
      nextView === prevView && nextReplay === prevReplay;
    syncHistoryRoute(isSameLogicalScreen);
  },
  { flush: 'sync' },
);

function navigateToView(view: Exclude<AppView, 'game'>): void {
  if (currentView.value === 'auth' && view !== 'auth') {
    pendingUrlJoinRoomId = '';
  }
  clearPveReadyTimer();
  pveReadyStage.value = 'none';
  chatPopoverOpen.value = false;
  if (isFullscreen.value) {
    exitFullscreen();
  }
  currentView.value = view;
}

function goHome(): void {
  navigateToView('home');
}

function goXiangqiLobby(): void {
  navigateToView('xiangqi');
}

function goJieqiLobby(): void {
  navigateToView('jieqi');
}

function goBanqiLobby(): void {
  navigateToView('banqi');
}

function handleReconnectFromTakeover(): void {
  tabTakenOver.value = false;
  kickedModalOpen.value = false;
  connNotice.value = '';
  const hasStoredCred =
    Boolean(myToken.value) ||
    Boolean(
      myNickname.value && myNickname.value.startsWith(GUEST_NICKNAME_PREFIX),
    );
  if (!hasStoredCred) {
    if (connStatus.value === 'kicked') {
      connStatus.value = 'disconnected';
    }
    openAuthView('login');
    return;
  }
  if (!wsClient.isOpen()) {
    wsClient.connect(defaultWsUrl);
  } else if (myToken.value) {
    wsClient.send(CmdId.LOGIN_REQ, { token: myToken.value });
  } else {
    wsClient.send(CmdId.LOGIN_REQ, {
      nickname: myNickname.value,
      is_guest: true,
    });
  }
}

function handleReturnToLoginFromKick(): void {
  tabTakenOver.value = false;
  kickedModalOpen.value = false;
  connNotice.value = '';
  if (connStatus.value === 'kicked') {
    connStatus.value = 'disconnected';
  }
  openAuthView('login');
}

async function handleEnterPvEReadyRoom(): Promise<void> {
  if (isPreloadingAssets.value) return;
  if (isMatching.value) {
    showToast('请先取消当前匹配');
    return;
  }
  if (hasActiveRoom.value && !isPvERoom.value) {
    showToast('排位对局进行中，请先结束当前对局');
    return;
  }
  const [authed, assetsOk] = await Promise.all([
    ensureAuthenticatedSession(),
    ensureAssetsPreloaded(undefined, handleEnterPvEReadyRoom),
  ]);
  if (unmounted || !authed || !assetsOk) return;
  if (hasActiveRoom.value && isPvERoom.value) {
    pveReadyStage.value = 'none';
    enterGameLobby();
    return;
  }
  resetBoardAndMatchState();
  pveReadyStage.value = 'waiting';
  enterGameLobby();
}

function handleConfirmPvEReady(): void {
  if (pveReadyStage.value !== 'waiting') return;
  pveReadyStage.value = 'stamped';
  clearPveReadyTimer();
  pveReadyStartTimer = window.setTimeout(() => {
    pveReadyStartTimer = null;
    if (
      unmounted ||
      currentView.value !== 'game' ||
      pveReadyStage.value !== 'stamped'
    ) {
      return;
    }
    pveReadyStage.value = 'none';
    handleStartPvE();
  }, 520);
}

function handleCancelPvEReady(): void {
  clearPveReadyTimer();
  pveReadyStage.value = 'none';
  goJieqiLobby();
}

function enterGameLobby(): void {
  currentView.value = 'game';
  void nextTick(() => {
    redrawBoard();
  });
}

let activePreloadOps = 0;

async function ensureAssetsPreloaded(
  extraWait?: Promise<void>,
  onRetry?: () => Promise<void>,
  immediateOverlay = false,
): Promise<boolean> {
  if (isAssetsPreloaded() && !extraWait) {
    return true;
  }
  preloadFailed.value = false;
  pendingPreloadRetryAction = onRetry ?? null;
  activePreloadOps += 1;
  isPreloadingAssets.value = true;
  if (immediateOverlay) {
    clearPreloadOverlayTimer();
    showPreloadOverlay.value = true;
  } else if (!showPreloadOverlay.value && preloadOverlayTimer === null) {
    preloadOverlayTimer = window.setTimeout(() => {
      preloadOverlayTimer = null;
      if (activePreloadOps > 0 && !unmounted) {
        showPreloadOverlay.value = true;
      }
    }, PRELOAD_OVERLAY_DELAY_MS);
  }
  let preloadOk = true;
  try {
    const assetTask = isAssetsPreloaded()
      ? Promise.resolve({ ok: true, failedCount: 0, failedUrls: [] })
      : preloadAllGameAssets(
          (progress) => {
            preloadProgress.value = progress;
          },
          {
            boardSkinId: activeBoardSkinId.value,
            pieceSkinIds: [redPieceSkinId.value, blackPieceSkinId.value],
          },
        );
    const [result] = await Promise.all([
      assetTask,
      extraWait ?? Promise.resolve(),
    ]);
    preloadOk = result.ok;
    if (!preloadOk) {
      if (!unmounted) {
        clearPreloadOverlayTimer();
        preloadFailed.value = true;
        showPreloadOverlay.value = true;
      }
      return false;
    }
    pendingPreloadRetryAction = null;
    if (activePreloadOps === 1) {
      clearPreloadOverlayTimer();
      if (showPreloadOverlay.value && !unmounted) {
        await new Promise<void>((resolve) => {
          window.setTimeout(resolve, PRELOAD_COMPLETE_SETTLE_MS);
        });
      }
    }
    return true;
  } finally {
    activePreloadOps = Math.max(0, activePreloadOps - 1);
    if (activePreloadOps === 0) {
      clearPreloadOverlayTimer();
      isPreloadingAssets.value = false;
      if (preloadOk && !preloadFailed.value) {
        showPreloadOverlay.value = false;
      }
    }
  }
}

function handleRetryPreload(): void {
  if (isPreloadingAssets.value) return;
  preloadFailed.value = false;
  const retryAction = pendingPreloadRetryAction;
  if (retryAction) {
    void retryAction();
    return;
  }
  void ensureAssetsPreloaded();
}

function handleDismissPreloadFailure(): void {
  if (isPreloadingAssets.value) return;
  clearPreloadOverlayTimer();
  preloadFailed.value = false;
  showPreloadOverlay.value = false;
  pendingPreloadRetryAction = null;
  if (currentView.value === 'game') {
    goJieqiLobby();
  }
}

async function restoreActiveRoomOnLogin(roomId: string): Promise<void> {
  settlePendingRoomRestore();
  pendingRoomRestoreId = roomId;
  const snapshotReady = new Promise<void>((resolve) => {
    resolvePendingRoomRestore = resolve;
    pendingRoomRestoreTimer = window.setTimeout(() => {
      settlePendingRoomRestore();
    }, ROOM_RESTORE_TIMEOUT_MS);
  });
  wsClient.send(CmdId.ROOM_SNAPSHOT_REQ, { room_id: roomId });
  const assetsOk = await ensureAssetsPreloaded(snapshotReady, () =>
    restoreActiveRoomOnLogin(roomId),
  );
  if (unmounted || !assetsOk) return;
  enterGameLobby();
}

async function handlePvEEntryWithPreload(): Promise<void> {
  if (isPreloadingAssets.value) return;
  if (isMatching.value) {
    showToast('请先取消当前匹配');
    return;
  }
  if (hasActiveRoom.value && !isPvERoom.value) {
    showToast('排位对局进行中，请先结束当前对局');
    return;
  }
  const [authed, assetsOk] = await Promise.all([
    ensureAuthenticatedSession(),
    ensureAssetsPreloaded(undefined, handlePvEEntryWithPreload),
  ]);
  if (unmounted || !authed || !assetsOk) return;
  enterGameLobby();
  handleStartPvE();
}

function handleStartMatch(): void {
  showToast('PVP 在线匹配敬请期待');
}

function handleStartPvE(): void {
  if (!ensureLoggedIn()) return;
  if (isMatching.value) return;
  if (hasActiveRoom.value && !isPvERoom.value) return;
  manualFlip.value = false;
  pendingUndoRequest.value = false;
  lastMove.value = null;
  hintMove.value = null;
  isRequestingHint.value = false;
  pendingHintContext.value = null;
  isCheck.value = false;
  lastSettlement.value = null;
  selectedPos.value = null;
  pendingOptimisticMove.value = null;
  wsClient.send(CmdId.MATCH_START_REQ, {
    mode: GameMode.JIEQI,
    match_type: MatchType.PVE_AI,
    ai_difficulty: selectedAiDifficulty.value,
    preferred_side: preferredPvESide.value,
  });
}

function selectPreferredSide(side: SideValue): void {
  if (preferredPvESide.value === side) return;
  preferredPvESide.value = side;
  try {
    localStorage.setItem(STORAGE_PVE_SIDE_KEY, String(side));
  } catch {
    // Ignore storage quota errors.
  }
}

function scheduleReloadAfterLeave(roomId: string): void {
  pendingReloadAfterLeave = true;
  clearReloadAfterLeaveTimer();
  wsClient.send(CmdId.LEAVE_ROOM_REQ, { room_id: roomId });
  reloadAfterLeaveTimer = window.setTimeout(() => {
    if (pendingReloadAfterLeave) {
      pendingReloadAfterLeave = false;
      reloadAfterLeaveTimer = null;
      window.location.reload();
    }
  }, RELOAD_AFTER_LEAVE_TIMEOUT_MS);
}

function handleNewPvEGame(): void {
  if (updateAvailable.value) {
    if (
      snapshot.value &&
      hasActiveRoom.value &&
      isPvERoom.value &&
      wsClient.isOpen()
    ) {
      scheduleReloadAfterLeave(snapshot.value.room_id);
      return;
    }
    window.location.reload();
    return;
  }
  void handlePvEEntryWithPreload();
}

function executeLeaveRoom(): void {
  leaveRoomConfirmOpen.value = false;
  const activeRoomId =
    snapshot.value?.room_id || pvpLobbyState.value?.room_id || '';

  if (updateAvailable.value) {
    if (activeRoomId && wsClient.isOpen()) {
      scheduleReloadAfterLeave(activeRoomId);
      return;
    }
    window.location.reload();
    return;
  }

  if (activeRoomId && wsClient.isOpen()) {
    wsClient.send(CmdId.LEAVE_ROOM_REQ, { room_id: activeRoomId });
  }
  resetBoardAndMatchState();
  redrawBoard();
  goJieqiLobby();
}

function handleLeaveRoomClick(): void {
  if (snapshot.value && snapshot.value.state === RoomState.PLAYING) {
    leaveRoomConfirmOpen.value = true;
    return;
  }
  executeLeaveRoom();
}

function cancelLeaveRoom(): void {
  leaveRoomConfirmOpen.value = false;
}

function confirmLeaveRoom(): void {
  executeLeaveRoom();
}

function handleUndo(): void {
  if (!snapshot.value || !canUndo.value) return;
  hintMove.value = null;
  isRequestingHint.value = false;
  pendingHintContext.value = null;
  if (isPvPRoom.value) {
    isRequestingUndo.value = true;
  } else {
    pendingUndoRequest.value = true;
  }
  wsClient.send(CmdId.UNDO_REQ, { room_id: snapshot.value.room_id });
}

function handleOfferDraw(): void {
  if (!snapshot.value || !canOfferDraw.value) return;
  isOfferingDraw.value = true;
  wsClient.send(CmdId.DRAW_OFFER_REQ, { room_id: snapshot.value.room_id });
}

function handleReplyDrawOffer(accept: boolean): void {
  const offer = incomingDrawOffer.value;
  if (!offer) return;
  incomingDrawOffer.value = null;
  wsClient.send(CmdId.DRAW_REPLY_REQ, {
    room_id: offer.roomId,
    accept,
  });
}

function handleReplyUndoOffer(accept: boolean): void {
  const offer = incomingUndoOffer.value;
  if (!offer) return;
  incomingUndoOffer.value = null;
  stopUndoOfferCountdown();
  wsClient.send(CmdId.UNDO_REPLY_REQ, {
    room_id: offer.roomId,
    accept,
  });
}

async function checkAppVersion(): Promise<void> {
  if (!CURRENT_APP_VERSION) return;
  try {
    const resp = await fetch(`/version.json?t=${Date.now()}`, {
      cache: 'no-store',
    });
    if (!resp.ok) return;
    const data = (await resp.json()) as { version?: string };
    if (data.version && data.version !== CURRENT_APP_VERSION) {
      updateAvailable.value = true;
    }
  } catch {
    // Ignore transient network failures during background version check.
  }
}

function handleVisibilityChange(): void {
  if (document.visibilityState === 'visible') {
    void checkAppVersion();
    if (currentView.value === 'game') {
      redrawBoard();
    }
  }
}

function reloadForUpdate(): void {
  window.location.reload();
}

function handleCancelMatch(): void {
  if (!loggedIn.value || !isMatching.value) return;
  wsClient.send(CmdId.MATCH_CANCEL_REQ, {});
}

async function handleCreateRoom(): Promise<void> {
  const authed = await ensureAuthenticatedSession();
  if (unmounted || !authed) return;
  roomDialogMode.value = null;
  lastMove.value = null;
  hintMove.value = null;
  isRequestingHint.value = false;
  pendingHintContext.value = null;
  isCheck.value = false;
  lastSettlement.value = null;

  settlePendingRoomRestore();
  pendingRoomRestoreId = '*';
  const snapshotReady = new Promise<void>((resolve) => {
    resolvePendingRoomRestore = resolve;
    pendingRoomRestoreTimer = window.setTimeout(() => {
      settlePendingRoomRestore();
    }, ROOM_RESTORE_TIMEOUT_MS);
  });
  const preset = getSelectedPvpPreset();
  wsClient.send(CmdId.ROOM_CREATE_REQ, {
    mode: GameMode.JIEQI,
    total_timeout_ms: preset.totalMs,
    step_timeout_ms: preset.stepMs,
    require_ready: true,
  });
  const assetsOk = await ensureAssetsPreloaded(
    snapshotReady,
    handleCreateRoom,
    true,
  );
  if (unmounted || !assetsOk) return;
  if (snapshot.value || pvpLobbyState.value) {
    enterGameLobby();
  }
}

async function handleJoinRoom(): Promise<void> {
  const rid = joinRoomIdInput.value.replace(/\D+/g, '').slice(0, 6);
  joinRoomIdInput.value = rid;
  if (rid.length !== 6) {
    showToast('请输入 6 位数字房间号');
    return;
  }
  const authed = await ensureAuthenticatedSession();
  if (unmounted || !authed) return;
  roomDialogMode.value = null;
  lastMove.value = null;
  hintMove.value = null;
  isRequestingHint.value = false;
  pendingHintContext.value = null;
  isCheck.value = false;
  lastSettlement.value = null;

  settlePendingRoomRestore();
  pendingRoomRestoreId = rid;
  const snapshotReady = new Promise<void>((resolve) => {
    resolvePendingRoomRestore = resolve;
    pendingRoomRestoreTimer = window.setTimeout(() => {
      settlePendingRoomRestore();
    }, ROOM_RESTORE_TIMEOUT_MS);
  });
  wsClient.send(CmdId.ROOM_JOIN_REQ, { room_id: rid });
  const assetsOk = await ensureAssetsPreloaded(
    snapshotReady,
    handleJoinRoom,
    true,
  );
  if (unmounted || !assetsOk) return;
  if (snapshot.value?.room_id === rid || pvpLobbyState.value?.room_id === rid) {
    enterGameLobby();
  }
}

function handleTogglePvpReady(): void {
  const lobby = pvpLobbyState.value;
  if (!lobby || !wsClient.isOpen() || !loggedIn.value) return;
  if (lobby.phase !== 'pregame' && lobby.phase !== 'postgame') return;
  wsClient.send(CmdId.ROOM_READY_REQ, {
    room_id: lobby.room_id,
    ready: !myPvpReady.value,
  });
}

function handleSelectPvpTimePreset(preset: TimeControlPreset): void {
  selectedPvpPresetId.value = preset.id;
  hudTimePickerOpen.value = false;
  const lobby = pvpLobbyState.value;
  if (
    !lobby ||
    lobby.host_uid !== myUid.value ||
    (lobby.phase !== 'pregame' && lobby.phase !== 'postgame')
  ) {
    return;
  }
  if (
    lobby.total_timeout_ms === preset.totalMs &&
    lobby.step_timeout_ms === preset.stepMs
  ) {
    return;
  }
  wsClient.send(CmdId.ROOM_CONFIG_REQ, {
    room_id: lobby.room_id,
    total_timeout_ms: preset.totalMs,
    step_timeout_ms: preset.stepMs,
  });
}

async function copyTextToClipboard(text: string): Promise<boolean> {
  if (window.isSecureContext && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // Fall through to legacy execCommand fallback below.
    }
  }
  try {
    const textarea = document.createElement('textarea');
    textarea.value = text;
    textarea.setAttribute('readonly', '');
    textarea.style.position = 'fixed';
    textarea.style.top = '-9999px';
    textarea.style.left = '-9999px';
    textarea.style.opacity = '0';
    document.body.appendChild(textarea);
    try {
      textarea.focus();
      textarea.select();
      textarea.setSelectionRange(0, textarea.value.length);
      return document.execCommand('copy');
    } finally {
      document.body.removeChild(textarea);
    }
  } catch {
    return false;
  }
}

function toggleLobbyFriendMode(mode: 'create' | 'join'): void {
  if (mode === 'join' && lobbyFriendMode.value !== 'join') {
    joinRoomIdInput.value = '';
  }
  lobbyFriendMode.value = mode;
}

async function handleCopyRoomId(roomId: string): Promise<void> {
  if (!roomId) return;
  const ok = await copyTextToClipboard(roomId);
  showToast(ok ? '房间号已复制' : '复制失败，请手动复制');
}

function handleResign(): void {
  if (!snapshot.value || snapshot.value.state !== RoomState.PLAYING) return;
  wsClient.send(CmdId.RESIGN_REQ, { room_id: snapshot.value.room_id });
}

function handleSendChat(): void {
  if (!ensureLoggedIn()) return;
  const content = chatInput.value.trim();
  if (!content) return;
  if (!hasActiveRoom.value || !snapshot.value) {
    showToast('进入对局房间后即可与对手聊天');
    return;
  }
  wsClient.send(CmdId.CHAT_SEND_REQ, {
    channel: ChatChannel.ROOM,
    room_id: snapshot.value.room_id,
    content,
  });
  chatInput.value = '';
}

function handleUploadAvatar(dataUrl: string): void {
  if (!loggedIn.value || isUpdatingProfile.value) return;
  isUpdatingProfile.value = true;
  wsClient.send(CmdId.UPDATE_PROFILE_REQ, { avatar_id: dataUrl });
}

function handleRename(): void {
  if (!loggedIn.value || isUpdatingProfile.value) return;
  if (isGuest.value) {
    showToast('游客账号不支持修改昵称和头像，请先注册正式账号');
    return;
  }
  const nextNick = renameInput.value.trim();
  if (!nextNick) {
    showToast('请输入新昵称');
    return;
  }
  if (nextNick === myNickname.value) {
    showToast('昵称未发生变化');
    return;
  }
  isUpdatingProfile.value = true;
  wsClient.send(CmdId.UPDATE_PROFILE_REQ, { nickname: nextNick });
}

function handleBoardClick(ev: MouseEvent): void {
  if (activeReplay.value) return;
  if (!renderer || !snapshot.value) return;
  if (snapshot.value.state !== RoomState.PLAYING) return;
  if (pendingOptimisticMove.value) return;
  if (!isMyTurn.value) {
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
      soundEngine.playSelect();
      renderer.retriggerSelectAnimation(pos);
      redrawBoard();
      return;
    }
    selectedPos.value = pos;
    soundEngine.playSelect();
    redrawBoard();
    return;
  }

  if (selectedPos.value) {
    if (!isPositionInTargets(selectedLegalTargets.value, pos)) {
      renderer.animateInvalidMove(selectedPos.value);
      soundEngine.playInvalid();
      return;
    }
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
    const isCapture = Boolean(
      clickedPiece && clickedPiece.side !== mySide.value,
    );
    selectedPos.value = null;
    hintMove.value = null;
    isRequestingHint.value = false;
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
      captured: isCapture,
      capturedPiece: isCapture && clickedPiece ? { ...clickedPiece } : null,
    });
    redrawBoard();
    wsClient.send(CmdId.MOVE_REQ, {
      room_id: snapshot.value.room_id,
      from,
      to,
    });
  }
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

watch(isBattleView, (inBattle) => {
  if (inBattle) {
    void nextTick(() => redrawBoard());
  }
});

watch(isInPlayingMatch, (playing, wasPlaying) => {
  if (wasPlaying && !playing && updateAvailable.value) {
    // Match just ended: re-surface the update banner as ready to apply.
    updateBannerDismissed.value = false;
  }
});

onMounted(() => {
  document.documentElement.dataset.theme = 'dark';
  try {
    const savedSide = Number(localStorage.getItem(STORAGE_PVE_SIDE_KEY));
    if (savedSide === Side.RED || savedSide === Side.BLACK) {
      preferredPvESide.value = savedSide;
    }
  } catch {
    // Fallback to defaults.
  }

  const storedAuth = loadStoredAuthToken();
  const savedToken = storedAuth.token;
  isPersistentAuthSession = storedAuth.persistent;
  const savedNick = loadStoredNickname();
  if (savedNick) {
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

  initHistoryRouteFromLocation();
  if (pendingUrlJoinRoomId && !savedToken) {
    authReturnView.value = 'jieqi';
    openAuthView('login');
    showToast('请先登录后进入房间');
  }
  document.addEventListener('fullscreenchange', handleFullscreenChange);
  document.addEventListener('pointerdown', handleDocumentPointerDown);
  document.addEventListener('visibilitychange', handleVisibilityChange);
  window.addEventListener('keydown', handleWindowKeyDown);
  window.addEventListener('popstate', handlePopState);
  window.addEventListener('hashchange', handleHashChange);

  if (typeof BroadcastChannel !== 'undefined') {
    try {
      sessionChannel = new BroadcastChannel('xiangqi_arena_session');
      sessionChannel.onmessage = (ev: MessageEvent) => {
        const msg = ev.data as
          | { type?: string; tabId?: string; uid?: number }
          | undefined;
        if (
          msg?.type === 'tab_takeover' &&
          msg.tabId &&
          msg.tabId !== TAB_ID &&
          msg.uid &&
          msg.uid > 0 &&
          myUid.value === msg.uid &&
          loggedIn.value
        ) {
          tabTakenOver.value = true;
          kickedModalOpen.value = true;
          clearPveReadyTimer();
          pveReadyStage.value = 'none';
          loggedIn.value = false;
          isMatching.value = false;
          stopMatchTimer();
          wsClient.disconnect();
        }
      };
    } catch {
      sessionChannel = null;
    }
  }

  versionCheckTimer = window.setInterval(() => {
    void checkAppVersion();
  }, VERSION_CHECK_INTERVAL_MS);

  lastClockTickAtMs = Date.now();
  clockTimer = window.setInterval(() => {
    const now = Date.now();
    const elapsedMs = Math.max(
      0,
      Math.min(1_500, lastClockTickAtMs > 0 ? now - lastClockTickAtMs : CLOCK_POLL_MS),
    );
    lastClockTickAtMs = now;
    if (
      !snapshot.value ||
      snapshot.value.state !== RoomState.PLAYING ||
      snapshot.value.winner !== Side.NONE ||
      snapshot.value.game_over_reason !== GameOverReason.NONE ||
      (pvpLobbyState.value && pvpLobbyState.value.phase !== 'playing') ||
      isUnlimitedGame.value
    ) {
      lastCountdownTickKey = '';
      clockZeroSinceMs = 0;
      lastClockWatchdogKey = '';
      return;
    }
    let activeClockZero = false;
    if (snapshot.value.current_turn === Side.RED) {
      if (redStepLeftMs.value <= 0 || redTotalLeftMs.value <= 0) {
        lastCountdownTickKey = '';
        activeClockZero = true;
      } else {
        redStepLeftMs.value = Math.max(0, redStepLeftMs.value - elapsedMs);
        redTotalLeftMs.value = Math.max(0, redTotalLeftMs.value - elapsedMs);
        activeClockZero = redStepLeftMs.value <= 0 || redTotalLeftMs.value <= 0;
      }
    } else if (snapshot.value.current_turn === Side.BLACK) {
      if (blackStepLeftMs.value <= 0 || blackTotalLeftMs.value <= 0) {
        lastCountdownTickKey = '';
        activeClockZero = true;
      } else {
        blackStepLeftMs.value = Math.max(0, blackStepLeftMs.value - elapsedMs);
        blackTotalLeftMs.value = Math.max(0, blackTotalLeftMs.value - elapsedMs);
        activeClockZero = blackStepLeftMs.value <= 0 || blackTotalLeftMs.value <= 0;
      }
    }
    if (activeClockZero) {
      if (clockZeroSinceMs === 0) {
        clockZeroSinceMs = now;
      } else if (now - clockZeroSinceMs >= CLOCK_ZERO_WATCHDOG_MS) {
        const stallKey = `${snapshot.value.room_id}:${snapshot.value.match_id}:${snapshot.value.move_count}:${snapshot.value.current_turn}`;
        if (lastClockWatchdogKey !== stallKey && loggedIn.value && snapshot.value.room_id) {
          lastClockWatchdogKey = stallKey;
          wsClient.send(CmdId.ROOM_SNAPSHOT_REQ, {
            room_id: snapshot.value.room_id,
          });
        }
      }
      return;
    }
    clockZeroSinceMs = 0;
    triggerLowTimeCountdownTick();
  }, CLOCK_POLL_MS);
});

onBeforeUnmount(() => {
  unmounted = true;
  clearPreloadOverlayTimer();
  clearPveReadyTimer();
  clearReloadAfterLeaveTimer();
  settlePendingRoomRestore();
  settlePendingAuthLogin(false);
  if (sessionChannel) {
    try {
      sessionChannel.close();
    } catch {
      // Ignore close errors.
    }
    sessionChannel = null;
  }
  stopBatchAnalysis();
  stopUndoOfferCountdown();
  if (clockTimer !== null) {
    window.clearInterval(clockTimer);
  }
  if (toastTimer !== null) {
    window.clearTimeout(toastTimer);
  }
  if (versionCheckTimer !== null) {
    window.clearInterval(versionCheckTimer);
  }
  stopMatchTimer();
  document.removeEventListener('fullscreenchange', handleFullscreenChange);
  document.removeEventListener('pointerdown', handleDocumentPointerDown);
  document.removeEventListener('visibilitychange', handleVisibilityChange);
  window.removeEventListener('keydown', handleWindowKeyDown);
  window.removeEventListener('popstate', handlePopState);
  window.removeEventListener('hashchange', handleHashChange);
  renderer?.destroy();
  renderer = null;
  wsClient.disconnect();
});
</script>

<template>
  <div
    class="app-root"
    :class="{
      'is-fullscreen': isFullscreen,
      'has-battle-wallpaper': showBattleWallpaper,
    }"
    data-theme="dark"
  >
    <!-- Full-bleed battle room wallpaper layers (underlay + opacity crossfade foreground) -->
    <div
      v-if="showBattleWallpaper"
      class="battle-wallpaper-stack"
      aria-hidden="true"
    >
      <div
        v-if="previousWallpaper"
        class="battle-wallpaper-layer battle-wallpaper-underlay"
        :style="previousWallpaperStyle"
      />
      <div
        v-if="displayedWallpaper"
        class="battle-wallpaper-layer battle-wallpaper-foreground"
        :style="battleWallpaperStyle"
      />
      <div class="battle-wallpaper-scrim" />
    </div>

    <!-- Subtle non-intrusive wallpaper preload indicator -->
    <Transition name="ctx-fade">
      <div
        v-if="isBattleView && isWallpaperImageLoading"
        class="wallpaper-loading-pill"
        role="status"
        aria-live="polite"
      >
        <span class="wallpaper-loading-spinner" aria-hidden="true" />
        <span>壁纸加载中…</span>
      </div>
    </Transition>

    <!-- Top navigation bar with 3 direct game mode links -->
    <NavBar
      v-if="!isFullscreen"
      ref="navBarRef"
      :current-view="currentView"
      :is-matching="isMatching"
      :match-elapsed-sec="matchElapsedSec"
      :match-estimated-sec="matchEstimatedSec"
      :sidebar-visible="sidebarVisible"
      :logged-in="loggedIn"
      :is-guest="isGuest"
      :nickname="myNickname"
      :username="myUsername"
      :avatar-src="myAvatarSrc"
      :elo="myElo"
      :points="myPoints"
      :pve-stats="myPvEStats"
      :pvp-stats="myPvPStats"
      :is-in-playing-match="isInPlayingMatch"
      :remaining-renames="remainingRenames"
      :is-updating-profile="isUpdatingProfile"
      :rename-input="renameInput"
      :receive-opponent-chat="receiveOpponentChat"
      :sound-enabled="soundEnabled"
      @go-home="goHome"
      @go-xiangqi="goXiangqiLobby"
      @go-jieqi="goJieqiLobby"
      @go-banqi="goBanqiLobby"
      @cancel-match="handleCancelMatch"
      @toggle-sidebar="toggleSidebar"
      @update:rename-input="renameInput = $event"
      @rename="handleRename"
      @upload-avatar="handleUploadAvatar"
      @toast="showToast"
      @open-auth="openAuthView"
      @logout="handleLogout"
      @quick-guest="handleQuickGuestExperience"
      @update:receive-opponent-chat="handleSetReceiveOpponentChat"
      @update:sound-enabled="handleSetSoundEnabled"
    />

    <!-- Smooth non-intrusive version update banner -->
    <div
      v-if="updateAvailable && !updateBannerDismissed && !isFullscreen"
      class="update-bar"
      :class="{ ready: !isInPlayingMatch }"
      role="status"
      aria-live="polite"
    >
      <span v-if="isInPlayingMatch">发现新版本，本局结束后可刷新更新</span>
      <span v-else-if="snapshot && snapshot.state === RoomState.FINISHED">
        新版本已就绪，点击立即更新
      </span>
      <span v-else>发现新版本，点击刷新以体验最新内容</span>
      <div class="update-bar-actions">
        <button
          v-if="!isInPlayingMatch"
          class="update-action primary"
          type="button"
          @click="reloadForUpdate"
        >
          立即更新
        </button>
        <button
          class="update-action"
          type="button"
          @click="updateBannerDismissed = true"
        >
          稍后
        </button>
      </div>
    </div>

    <!-- Gentle banner only when actually disconnected -->
    <div v-if="showConnectionBanner && !isFullscreen" class="notice-bar">
      <span>{{ connNotice }}</span>
    </div>

    <div v-if="toastText" class="toast-pill">{{ toastText }}</div>

    <!-- Standalone Login / Register / Guest-Upgrade page -->
    <AuthView
      v-if="currentView === 'auth' && !isFullscreen"
      :mode="authMode"
      :my-nickname="myNickname"
      :my-token="myToken"
      :is-in-playing-match="isInPlayingMatch"
      :min-nickname-len="MIN_RENAME_RUNES"
      :max-nickname-len="MAX_RENAME_RUNES"
      :reset-nonce="authResetNonce"
      @switch-mode="switchAuthMode"
      @auth-success="handleAuthSuccess"
      @guest-login="handleQuickGuestExperience"
      @toast="showToast"
      @backdrop-click="activeDrawer = null"
    />

    <!-- Flagship minimalist homepage displaying all 3 game modes -->
    <HomeView
      v-else-if="currentView === 'home' && !isFullscreen"
      :is-preloading-assets="isPreloadingAssets"
      @enter-xiangqi="goXiangqiLobby"
      @enter-jieqi="goJieqiLobby"
      @enter-banqi="goBanqiLobby"
      @quick-pve="handleEnterPvEReadyRoom"
      @backdrop-click="activeDrawer = null"
    />

    <!-- Coming-soon mode intermediate lobby (象棋 / 翻翻棋) -->
    <ComingSoonView
      v-if="(currentView === 'xiangqi' || currentView === 'banqi') && !isFullscreen"
      :mode="currentView"
      @enter-jieqi="goJieqiLobby"
      @go-home="goHome"
      @backdrop-click="activeDrawer = null"
    />

    <!-- Jieqi intermediate lobby view (home -> jieqi -> game) -->
    <JieqiLobbyView
      v-if="currentView === 'jieqi' && !isFullscreen"
      v-model:join-room-id="joinRoomIdInput"
      :selected-ai-difficulty="selectedAiDifficulty"
      :preferred-pv-e-side="preferredPvESide"
      :has-active-room="hasActiveRoom"
      :is-pv-e-room="isPvERoom"
      :is-matching="isMatching"
      :is-preloading-assets="isPreloadingAssets"
      :my-elo="myElo"
      :lobby-friend-mode="lobbyFriendMode"
      :pvp-time-presets="PVP_TIME_PRESETS"
      :selected-pvp-preset-id="selectedPvpPresetId"
      @update:selected-ai-difficulty="selectedAiDifficulty = $event"
      @select-preferred-side="selectPreferredSide"
      @enter-pve="handleEnterPvEReadyRoom"
      @start-match="handleStartMatch"
      @toggle-friend-mode="toggleLobbyFriendMode"
      @update:selected-pvp-preset-id="selectedPvpPresetId = $event"
      @create-room="handleCreateRoom"
      @join-room="handleJoinRoom"
      @backdrop-click="activeDrawer = null"
    />

    <!-- Centered main play stage: enlarged board + close-by right action toolbar -->
    <main
      v-show="currentView === 'game' || isFullscreen"
      class="stage-wrap"
      @click.self="activeDrawer = null"
      @contextmenu="handleStageContextMenu"
    >
      <div class="stage-play-area">
        <div class="board-column">
          <!-- Post-game settlement summary line + top-right PVP room code badge -->
          <div class="status-line">
            <span class="status-line-text">{{ boardStatusText }}</span>
            <button
              v-if="pvpLobbyState && pvpLobbyState.room_id && !activeReplay"
              type="button"
              class="room-code-badge"
              title="点击复制房间号"
              @click="handleCopyRoomId(pvpLobbyState.room_id)"
            >
              <span class="room-code-badge-label">房间号</span>
              <span class="room-code-badge-num">{{ pvpLobbyState.room_id }}</span>
            </button>
          </div>

          <!-- Top player bar + compact mini captured pieces (ref/3.jpg) -->
          <PlayerHudBar
            :seat="topSeat"
            key-prefix="top"
            :show-clock="Boolean(snapshot && topSeat.seated && !isUnlimitedGame)"
            :clock-clickable="canAdjustHudClock"
            :show-presence-dot="!activeReplay"
            :is-fullscreen="isFullscreen"
            :has-battle-wallpaper="showBattleWallpaper"
            @clock-click="hudTimePickerOpen = true"
          />

          <!-- Enlarged static-asset wooden Xiangqi/Jieqi canvas -->
          <div class="board-frame">
            <canvas
              ref="canvasRef"
              :width="CANVAS_LOGICAL_WIDTH"
              :height="CANVAS_LOGICAL_HEIGHT"
              :style="{ opacity: boardOpacity / 100 }"
              @click="handleBoardClick"
            />

            <PvpOverlays
              :pve-ready-stage="pveReadyStage"
              :has-snapshot="Boolean(snapshot)"
              :has-active-replay="Boolean(activeReplay)"
              :ai-difficulty-label="aiDifficultyLabel"
              :preferred-pv-e-side="preferredPvESide"
              :pvp-lobby-state="pvpLobbyState"
              :opponent-pvp-ready="opponentPvpReady"
              :opponent-pvp-seated="opponentPvpSeated"
              :my-pvp-ready="myPvpReady"
              :top-seat-ready="topSeat.isReady"
              :bottom-seat-ready="bottomSeat.isReady"
              :incoming-draw-offer="Boolean(incomingDrawOffer)"
              :incoming-undo-offer="Boolean(incomingUndoOffer)"
              :undo-countdown-sec="undoCountdownSec"
              @confirm-pve-ready="handleConfirmPvEReady"
              @cancel-pve-ready="handleCancelPvEReady"
              @copy-room-id="handleCopyRoomId"
              @toggle-pvp-ready="handleTogglePvpReady"
              @leave-room="handleLeaveRoomClick"
              @reply-draw-offer="handleReplyDrawOffer"
              @reply-undo-offer="handleReplyUndoOffer"
            />
          </div>

          <!-- Bottom player bar + compact mini captured pieces (ref/3.jpg) -->
          <PlayerHudBar
            :seat="bottomSeat"
            key-prefix="bot"
            :show-clock="Boolean(snapshot && bottomSeat.seated && !isUnlimitedGame)"
            :clock-clickable="canAdjustHudClock"
            :show-presence-dot="!activeReplay"
            :is-fullscreen="isFullscreen"
            :has-battle-wallpaper="showBattleWallpaper"
            @clock-click="hudTimePickerOpen = true"
          />

          <!-- Compact replay playback bar when reviewing a saved match -->
          <ReplayBar
            v-if="activeReplay"
            :replay="activeReplay"
            :step-index="replayStepIndex"
            :current-analysis="currentReplayAnalysis"
            :current-next-move="currentReplayNextMove"
            :is-batch-analyzing="isBatchAnalyzing"
            :is-analyzing-step="isAnalyzingStep"
            :analyzing-step-index="analyzingStepIndex"
            :total-analyzable-steps="replayTotalAnalyzableSteps"
            :analyzed-count="replayAnalyzedCount"
            :analysis-percent="replayAnalysisPercent"
            :has-battle-wallpaper="showBattleWallpaper"
            @exit="exitReplay"
            @set-step="setReplayStep"
            @analyze-whole="analyzeWholeReplay"
            @stop-analysis="stopBatchAnalysis"
          />
        </div>

        <!-- Dedicated minimalist action column flush to the right of the board -->
        <BattleToolbar
          ref="battleToolbarRef"
          :is-pv-p-room="isPvPRoom"
          :is-pv-e-room="isPvERoom"
          :selected-ai-difficulty="selectedAiDifficulty"
          :preferred-pv-e-side="preferredPvESide"
          :is-matching="isMatching"
          :is-requesting-undo="isRequestingUndo"
          :can-undo="canUndo"
          :pvp-undo-remaining="pvpUndoRemaining"
          :is-undo-supported-for-room="isUndoSupportedForRoom"
          :has-active-replay="Boolean(activeReplay)"
          :show-ai-skin-picker="showAiSkinPicker"
          :owned-piece-skins="ownedPieceSkins"
          :effective-ai-piece-skin-id="effectiveAiPieceSkinId"
          :is-offering-draw="isOfferingDraw"
          :can-offer-draw="canOfferDraw"
          :pvp-draw-remaining="pvpDrawRemaining"
          :can-resign="Boolean(snapshot && snapshot.state === RoomState.PLAYING)"
          :can-save-replay="Boolean(exportableMatchId)"
          :is-fullscreen="isFullscreen"
          :has-battle-wallpaper="showBattleWallpaper"
          @update:selected-ai-difficulty="selectedAiDifficulty = $event"
          @select-preferred-side="selectPreferredSide"
          @new-pve-game="handleNewPvEGame"
          @undo="handleUndo"
          @toggle-ai-skin-picker="toggleAiSkinPicker"
          @close-ai-skin-picker="showAiSkinPicker = false"
          @select-ai-piece-skin="selectAiPieceSkin"
          @offer-draw="handleOfferDraw"
          @resign="handleResign"
          @flip-board="manualFlip = !manualFlip"
          @save-replay="handleSaveReplay"
          @toggle-fullscreen="toggleFullscreen"
          @leave-room="handleLeaveRoomClick"
        >
          <template #chat>
            <RoomChatPopover
              ref="roomChatRef"
              v-model="chatInput"
              :open="chatPopoverOpen"
              :unread-count="unreadChatCount"
              :has-active-room="hasActiveRoom"
              :logged-in="loggedIn"
              :is-pv-e-room="isPvERoom"
              :my-uid="myUid"
              :my-avatar-src="myAvatarSrc"
              :red-uid="snapshot?.red_player.uid ?? 0"
              :red-avatar-id="snapshot?.red_player.avatar_id || pvpLobbyState?.red_avatar || ''"
              :black-uid="snapshot?.black_player.uid ?? 0"
              :black-avatar-id="snapshot?.black_player.avatar_id || pvpLobbyState?.black_avatar || ''"
              :messages="visibleRoomMessages"
              :has-battle-wallpaper="showBattleWallpaper"
              @toggle="toggleChatPopover"
              @send="handleSendChat"
              @toast="showToast"
            />
          </template>
        </BattleToolbar>
      </div>
    </main>

    <!-- Transparent monochrome vector outer right sidebar -->
    <BattleSidebar
      v-if="sidebarVisible && !isFullscreen"
      :room-dialog-mode="roomDialogMode"
      :active-drawer="activeDrawer"
      :has-active-replay="Boolean(activeReplay)"
      :has-battle-wallpaper="showBattleWallpaper"
      @select="toggleDrawer"
    />

    <!-- Compact popover beside the right sidebar for Create / Join Room -->
    <RoomDialogs
      v-model:join-room-id="joinRoomIdInput"
      :mode="sidebarVisible && !isFullscreen ? roomDialogMode : null"
      :presets="PVP_TIME_PRESETS"
      :selected-preset-id="selectedPvpPresetId"
      :disabled="isMatching || isPreloadingAssets"
      @close="roomDialogMode = null"
      @update:selected-preset-id="selectedPvpPresetId = $event"
      @create-room="handleCreateRoom"
      @join-room="handleJoinRoom"
    />

    <!-- Restrained translucent side drawer -->
    <aside v-if="activeDrawer && !isFullscreen" class="side-drawer">
      <div class="drawer-header">
        <span class="drawer-title">
          {{
            activeDrawer === 'rank'
              ? '棋力排行'
              : activeDrawer === 'replay'
                ? '复盘分析'
                : activeDrawer === 'backpack'
                  ? '我的背包'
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

      <!-- Leaderboard drawer -->
      <LeaderboardDrawer
        v-if="activeDrawer === 'rank'"
        :entries="leaderboardEntries"
        :self-rank="selfRank"
        :my-uid="myUid"
        :logged-in="loggedIn"
        @refresh="requestLeaderboard"
      />

      <!-- Replay analysis drawer -->
      <ReplayDrawer
        v-else-if="activeDrawer === 'replay'"
        :replays="savedReplays"
        :active-replay-id="activeReplay?.id ?? null"
        :is-in-playing-match="isInPlayingMatch"
        @import-file="handleReplayFileChange"
        @open-replay="enterReplay"
        @delete-replay="handleDeleteReplay"
      />

      <!-- Shop & Backpack drawer -->
      <ShopBackpackDrawer
        v-else-if="activeDrawer === 'shop' || activeDrawer === 'backpack'"
        :mode="activeDrawer"
        :logged-in="loggedIn"
        :my-points="myPoints"
        :is-using-item="isUsingItem"
        :shop-category="shopCategory"
        :backpack-category="backpackCategory"
        :visible-shop-items="visibleShopItems"
        :visible-backpack-items="visibleBackpackItems"
        :equipped-board-skin-id="mySkins.board_skin_id"
        :equipped-piece-skin-id="mySkins.piece_skin_id"
        @refresh="requestShopList"
        @update:shop-category="shopCategory = $event"
        @update:backpack-category="backpackCategory = $event"
        @buy-skin="handleBuySkin"
        @equip-skin="handleEquipSkin"
        @use-item="handleUseItem"
      />
    </aside>

    <!-- iTab-style battle room right-click context menu -->
    <WallpaperContextMenu
      ref="wallpaperContextMenuRef"
      :visible="wallpaperContextMenu.open && isBattleView"
      :x="wallpaperContextMenu.x"
      :y="wallpaperContextMenu.y"
      :is-switching-random="isSwitchingRandomWallpaper"
      :has-wallpaper="Boolean(activeWallpaper)"
      :has-download-url="Boolean(activeWallpaperDownloadUrl)"
      :is-favorited="isActiveWallpaperFavorited"
      :board-opacity="boardOpacity"
      :min-board-opacity="MIN_BOARD_OPACITY"
      :max-board-opacity="MAX_BOARD_OPACITY"
      @random="handleRandomSwitchWallpaper"
      @download="triggerWallpaperDownload(activeWallpaper)"
      @toggle-favorite="handleToggleFavoriteWallpaper(activeWallpaper)"
      @open-gallery="openWallpaperGallery"
      @clear="resetBattleWallpaper"
      @update:board-opacity="updateBoardOpacity"
    />

    <!-- iTab-style Wallpaper Gallery modal -->
    <WallpaperGalleryModal
      ref="wallpaperGalleryRef"
      :visible="wallpaperGalleryOpen"
      :tab="wallpaperTab"
      :wallhaven-category="wallhavenCategory"
      :wallhaven-sort="wallhavenSort"
      :loading="wallpaperLoading"
      :loading-more="wallpaperLoadingMore"
      :has-more="galleryHasMore"
      :error="wallpaperError"
      :items="galleryItems"
      :active-wallpaper="activeWallpaper"
      :favorite-wallpapers="favoriteWallpapers"
      :board-opacity="boardOpacity"
      :min-board-opacity="MIN_BOARD_OPACITY"
      :max-board-opacity="MAX_BOARD_OPACITY"
      @close="closeWallpaperGallery"
      @select-tab="selectWallpaperTab"
      @select-category="selectWallhavenCategory"
      @select-sort="selectWallhavenSort"
      @next-batch="handleWallhavenNextBatch"
      @retry="loadWallpaperSource($event, true)"
      @apply="applyWallpaper"
      @toggle-favorite="handleToggleFavoriteWallpaper"
      @download="triggerWallpaperDownload"
      @clear="resetBattleWallpaper"
      @update:board-opacity="updateBoardOpacity"
      @grid-scroll="handleWallpaperGridScroll"
    />

    <!-- PVP time-control selector modal (triggered by HUD clock in non-playing PVP state) -->
    <Transition name="modal-fade">
      <div
        v-if="hudTimePickerOpen && canAdjustHudClock && pvpLobbyState"
        class="leave-confirm-backdrop"
        role="dialog"
        aria-modal="true"
        aria-label="调整局时与步时"
        @click.self="hudTimePickerOpen = false"
      >
        <div class="hud-time-dialog">
          <div class="hud-time-header">
            <h3 class="hud-time-title">调整局时与步时</h3>
            <button
              class="hud-time-close"
              type="button"
              aria-label="关闭"
              @click="hudTimePickerOpen = false"
            >
              ×
            </button>
          </div>
          <div class="hud-time-grid" role="group" aria-label="局时步时预设">
            <button
              v-for="preset in PVP_TIME_PRESETS"
              :key="`hud-${preset.id}`"
              type="button"
              class="hud-time-option"
              :class="{
                active:
                  pvpLobbyState.total_timeout_ms === preset.totalMs &&
                  pvpLobbyState.step_timeout_ms === preset.stepMs,
              }"
              @click="handleSelectPvpTimePreset(preset)"
            >
              <span class="hud-time-option-label">{{ preset.label }}</span>
              <span class="hud-time-option-desc">{{ preset.desc }}</span>
            </button>
          </div>
        </div>
      </div>
    </Transition>

    <!-- Leave active PvE room confirmation dialog -->
    <Transition name="modal-fade">
      <div
        v-if="leaveRoomConfirmOpen"
        class="leave-confirm-backdrop"
        role="dialog"
        aria-modal="true"
        aria-label="确认退出房间"
        @click.self="cancelLeaveRoom"
      >
        <div class="leave-confirm-dialog">
          <h3 class="leave-confirm-title">退出房间</h3>
          <p class="leave-confirm-text">
            {{
              isPvERoom
                ? '人机对局进行中，退出将放弃本局且不计入战绩，确定退出房间？'
                : '对局进行中，退出将视为掉线并记录逃跑，确定退出？'
            }}
          </p>
          <div class="leave-confirm-actions">
            <button
              class="ghost-btn"
              type="button"
              @click="cancelLeaveRoom"
            >
              取消
            </button>
            <button
              class="solid-btn compact"
              type="button"
              @click="confirmLeaveRoom"
            >
              确认退出
            </button>
          </div>
        </div>
      </div>
    </Transition>

    <!-- Multi-tab duplicate-login / kick-out frosted-glass modal -->
    <Transition name="modal-fade">
      <div
        v-if="kickedModalOpen || tabTakenOver"
        class="kick-modal-backdrop"
        role="alertdialog"
        aria-modal="true"
        aria-labelledby="kick-modal-title"
      >
        <div class="kick-modal-dialog">
          <h3 id="kick-modal-title" class="kick-modal-title">
            账号已在其他页面登录
          </h3>
          <div class="kick-modal-actions">
            <button
              class="kick-modal-btn secondary"
              type="button"
              @click="handleReturnToLoginFromKick"
            >
              返回登录
            </button>
            <button
              class="kick-modal-btn primary"
              type="button"
              @click="handleReconnectFromTakeover"
            >
              重新连接
            </button>
          </div>
        </div>
      </div>
    </Transition>

    <!-- Full-screen ultra-minimalist frosted-glass asset preloader overlay -->
    <AssetPreloadOverlay
      :visible="showPreloadOverlay"
      :failed="preloadFailed"
      :percent="preloadProgress.percent"
      @retry="handleRetryPreload"
      @dismiss="handleDismissPreloadFailure"
    />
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
  overflow-x: hidden;
  background: var(--bg-page);
  color: var(--text-primary);
  font-family: system-ui, -apple-system, 'PingFang SC', 'Microsoft YaHei', sans-serif;
  display: flex;
  flex-direction: column;
  transition: background-color 0.2s ease, color 0.2s ease;
}

.app-root button,
.app-root canvas {
  touch-action: manipulation;
}

/* Smooth version update banner */
.update-bar {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
  padding: 6px 16px;
  font-size: 12px;
  color: var(--text-secondary);
  background: var(--bg-surface);
  border-bottom: 1px solid var(--border-subtle);
}

.update-bar.ready {
  color: var(--text-primary);
  border-bottom-color: var(--border-strong);
  background: var(--bg-surface);
}

.update-bar-actions {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.update-action {
  padding: 2px 9px;
  border-radius: 5px;
  border: 1px solid var(--border-strong);
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  cursor: pointer;
  transition: background-color 0.14s ease, color 0.14s ease;
}

.update-action:hover {
  background: var(--bg-hover);
  color: var(--text-primary);
}

.update-action.primary {
  border-color: transparent;
  background: var(--solid-bg);
  color: var(--solid-text);
  font-weight: 500;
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
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.32);
  z-index: 200;
  pointer-events: none;
}

.app-root.is-fullscreen .toast-pill {
  top: 14px;
}

button {
  -webkit-tap-highlight-color: transparent;
}

button:not(:disabled) {
  transition:
    scale 0.12s cubic-bezier(0.22, 1, 0.36, 1),
    transform 0.12s cubic-bezier(0.22, 1, 0.36, 1),
    background-color 0.16s ease,
    border-color 0.16s ease,
    color 0.16s ease,
    box-shadow 0.16s ease,
    opacity 0.16s ease;
}

button:active:not(:disabled) {
  scale: 0.96;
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
  justify-content: space-between;
  gap: 8px;
  font-size: 12px;
  color: var(--text-secondary);
  padding: 0 2px;
  min-height: 22px;
}

.status-line-text {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.room-code-badge {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 22px;
  padding: 0 9px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-input);
  color: var(--text-primary);
  font-size: 11.5px;
  line-height: 1;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 0.14s ease, border-color 0.14s ease;
}

.room-code-badge:hover {
  background: var(--bg-hover);
  border-color: var(--border-strong);
}

.room-code-badge-label {
  color: var(--text-secondary);
  font-size: 11px;
}

.room-code-badge-num {
  font-weight: 400;
  letter-spacing: 0.08em;
  font-variant-numeric: tabular-nums;
}

.board-frame {
  position: relative;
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

@media (max-width: 780px) {
  .update-bar {
    flex-wrap: wrap;
    gap: 6px 10px;
    padding: 6px 10px;
    text-align: center;
  }
  .stage-wrap {
    padding: 8px 8px 74px 8px;
    align-items: flex-start;
  }
  .stage-play-area {
    width: 100%;
    flex-direction: column;
    gap: 8px;
  }
  .board-column {
    width: min(560px, calc(100vw - 16px));
    gap: 6px;
  }
  .side-drawer {
    top: 52px;
    left: 50%;
    right: auto;
    bottom: 62px;
    transform: translateX(-50%);
    width: min(94vw, 380px);
    z-index: 40;
  }
}

@media (max-height: 700px) and (min-width: 781px) {
  .board-column {
    width: min(630px, calc((100vh - 180px) * 0.9), calc(100vw - 170px));
  }
}

/* Full-bleed battle room wallpaper layer & transparent frosted navbar */
.app-root.has-battle-wallpaper {
  position: relative;
}

.battle-wallpaper-stack {
  position: fixed;
  inset: 0;
  z-index: 0;
  pointer-events: none;
}

.battle-wallpaper-layer {
  position: absolute;
  inset: 0;
  background-size: cover;
  background-position: center;
  background-repeat: no-repeat;
}

.battle-wallpaper-foreground {
  transition: opacity 0.35s ease;
}

.wallpaper-loading-pill {
  position: fixed;
  right: 18px;
  bottom: 18px;
  z-index: 115;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 7px 13px;
  border-radius: 999px;
  background: rgba(20, 22, 27, 0.82);
  backdrop-filter: blur(12px);
  -webkit-backdrop-filter: blur(12px);
  border: 1px solid rgba(255, 255, 255, 0.14);
  color: #eef0f4;
  font-size: 12px;
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.32);
  pointer-events: none;
}

.wallpaper-loading-spinner {
  width: 12px;
  height: 12px;
  border-radius: 50%;
  border: 2px solid rgba(255, 255, 255, 0.25);
  border-top-color: #eef0f4;
  animation: wp-spin 0.75s linear infinite;
}

@keyframes wp-spin {
  to {
    transform: rotate(360deg);
  }
}

.leave-confirm-backdrop {
  position: fixed;
  inset: 0;
  z-index: 135;
  background: rgba(8, 10, 14, 0.56);
  backdrop-filter: blur(4px);
  -webkit-backdrop-filter: blur(4px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
}

.leave-confirm-dialog {
  width: min(440px, 92vw);
  padding: 20px 22px;
  border-radius: 14px;
  background: var(--bg-drawer);
  border: 1px solid var(--border-strong);
  box-shadow: 0 20px 50px rgba(0, 0, 0, 0.44);
  color: var(--text-primary);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.leave-confirm-title {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
}

.leave-confirm-text {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.6;
  color: var(--text-secondary);
}

.leave-confirm-actions {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  margin-top: 4px;
}

.leave-confirm-actions .ghost-btn,
.leave-confirm-actions .solid-btn {
  font-family: 'XiangqiZhuokai', 'STKaiti', 'KaiTi', 'Kaiti SC', serif;
  font-size: 15px;
  letter-spacing: 0.1em;
  text-indent: 0.1em;
}

.kick-modal-backdrop {
  position: fixed;
  inset: 0;
  z-index: 150;
  background: rgba(8, 10, 14, 0.62);
  backdrop-filter: blur(14px);
  -webkit-backdrop-filter: blur(14px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
}

.kick-modal-dialog {
  width: min(360px, 92vw);
  padding: 26px 24px 22px;
  border-radius: 16px;
  background: rgba(16, 18, 24, 0.92);
  backdrop-filter: blur(20px) saturate(130%);
  -webkit-backdrop-filter: blur(20px) saturate(130%);
  border: 1px solid rgba(255, 255, 255, 0.12);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.08),
    0 24px 56px rgba(0, 0, 0, 0.56);
  color: #f3f1ec;
  display: flex;
  flex-direction: column;
  gap: 18px;
  text-align: center;
}

.kick-modal-title {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  letter-spacing: 0.04em;
  color: #f3f1ec;
}

.kick-modal-actions {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}

.kick-modal-btn {
  height: 38px;
  padding: 0 14px;
  border-radius: 9px;
  font-family: 'XiangqiZhuokai', 'STKaiti', 'KaiTi', 'Kaiti SC', serif;
  font-size: 16px;
  font-weight: 500;
  letter-spacing: 0.12em;
  text-indent: 0.12em;
  cursor: pointer;
  transition:
    background-color 0.15s ease,
    border-color 0.15s ease,
    color 0.15s ease,
    opacity 0.15s ease;
}

.kick-modal-btn.secondary {
  border: 1px solid rgba(255, 255, 255, 0.14);
  background: rgba(255, 255, 255, 0.05);
  color: #dcdfe6;
}

.kick-modal-btn.secondary:hover {
  background: rgba(255, 255, 255, 0.1);
  border-color: rgba(255, 255, 255, 0.24);
  color: #ffffff;
}

.kick-modal-btn.primary {
  border: 1px solid rgba(255, 255, 255, 0.2);
  background: #f2efe9;
  color: #14161b;
  font-weight: 600;
}

.kick-modal-btn.primary:hover {
  background: #ffffff;
}

.hud-time-dialog {
  width: min(360px, 92vw);
  padding: 20px 22px 22px;
  border-radius: 16px;
  background: rgba(16, 18, 24, 0.92);
  backdrop-filter: blur(20px) saturate(130%);
  -webkit-backdrop-filter: blur(20px) saturate(130%);
  border: 1px solid rgba(255, 255, 255, 0.11);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.08),
    0 22px 52px rgba(0, 0, 0, 0.52);
  color: #f3f1ec;
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.hud-time-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.hud-time-title {
  margin: 0;
  font-size: 14.5px;
  font-weight: 500;
  letter-spacing: 0.1em;
  color: #f3f1ec;
}

.hud-time-close {
  width: 26px;
  height: 26px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: #9a9ea8;
  font-size: 18px;
  line-height: 1;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  transition: background-color 0.14s ease, color 0.14s ease;
}

.hud-time-close:hover {
  background: rgba(255, 255, 255, 0.08);
  color: #f3f1ec;
}

.hud-time-grid {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.hud-time-option {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 14px;
  border-radius: 10px;
  border: 1px solid rgba(255, 255, 255, 0.09);
  background: rgba(255, 255, 255, 0.04);
  color: #e4e5e7;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, color 0.15s ease;
}

.hud-time-option:hover {
  background: rgba(255, 255, 255, 0.09);
  border-color: rgba(214, 184, 128, 0.4);
}

.hud-time-option.active {
  background: rgba(214, 184, 128, 0.16);
  border-color: rgba(214, 184, 128, 0.64);
  color: #f7e6c4;
}

.hud-time-option-label {
  font-size: 13.5px;
  font-weight: 500;
  letter-spacing: 0.06em;
}

.hud-time-option-desc {
  font-size: 12.5px;
  font-variant-numeric: tabular-nums;
  color: #9a9ea8;
}

.hud-time-option.active .hud-time-option-desc {
  color: #e2c896;
}

.battle-wallpaper-scrim {
  position: absolute;
  inset: 0;
  background: radial-gradient(
    ellipse at center,
    rgba(10, 12, 16, 0.24) 0%,
    rgba(10, 12, 16, 0.52) 100%
  );
}

.app-root.has-battle-wallpaper .stage-wrap {
  position: relative;
  z-index: 1;
}

.app-root.has-battle-wallpaper .status-line {
  text-shadow: 0 1px 3px rgba(0, 0, 0, 0.78), 0 0 8px rgba(0, 0, 0, 0.45);
}

.app-root.has-battle-wallpaper .room-code-badge {
  background: rgba(16, 18, 24, 0.62);
  border-color: rgba(255, 255, 255, 0.18);
  color: #f3f1ec;
  backdrop-filter: blur(8px);
  -webkit-backdrop-filter: blur(8px);
  text-shadow: none;
}

.app-root.has-battle-wallpaper .room-code-badge:hover {
  background: rgba(24, 28, 36, 0.78);
  border-color: rgba(255, 255, 255, 0.34);
}

.app-root.has-battle-wallpaper .room-code-badge-label {
  color: rgba(243, 241, 236, 0.74);
}

.ctx-fade-enter-active,
.ctx-fade-leave-active {
  transition: opacity 0.12s ease, transform 0.12s ease;
}

.ctx-fade-enter-from,
.ctx-fade-leave-to {
  opacity: 0;
  transform: scale(0.96);
}

.modal-fade-enter-active,
.modal-fade-leave-active {
  transition: opacity 0.16s ease;
}

.modal-fade-enter-from,
.modal-fade-leave-to {
  opacity: 0;
}
</style>
