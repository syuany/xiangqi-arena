<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import {
  AI_AVATAR_URL,
  type PreloadProgress,
  isAssetsPreloaded,
  preloadAllGameAssets,
} from './game/assetPreloader';
import {
  AuthApiError,
  type AuthResponse,
  fetchAuthCaptcha,
  loginAccount,
  registerAccount,
  upgradeGuestAccount,
} from './game/authApi';
import {
  BoardRenderer,
  PIECE_SKINS,
  type UndoMoveItem,
  type UndoReviveItem,
  getPieceAssetUrl,
  getSkinPreviewImageUrl,
} from './game/boardRenderer';
import { getIdenticonDataUrl } from './game/identicon';
import {
  getJieqiLegalTargets,
  isPositionInTargets,
} from './game/jieqiRules';
import {
  MAX_REPLAY_IMPORT_BYTES,
  type ReplayFrame,
  type SavedReplay,
  type StepAnalysis,
  deleteUserReplay,
  formatMoveCoord,
  getCustomAvatarUrl,
  loadUserReplays,
  parseImportedReplayJson,
  saveUserReplay,
  updateReplayStepAnalysis,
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
  pieceLabel,
} from './game/types';
import { type ConnectionStatus, WsClient } from './net/wsClient';
import {
  SOLID_WALLPAPERS,
  WALLHAVEN_CATEGORIES,
  WALLHAVEN_MAX_PAGE,
  WALLHAVEN_MIN_PAGE,
  WALLHAVEN_SORTS,
  WALLPAPER_LOW_WATERMARK,
  WallpaperSlidingWindow,
  type WallhavenCategory,
  type WallhavenSort,
  type WallpaperItem,
  type WallpaperSource,
  buildWallpaperDownloadUrl,
  buildWallpaperImageUrl,
  clearSavedWallpaper,
  decodeWallpaperImage,
  fetchRemoteWallpapers,
  formatProxiedCssImageUrl,
  isWallpaperFavorited,
  loadFavoriteWallpapers,
  loadSavedWallpaper,
  pickRandomWallpaper,
  saveWallpaper,
  toggleFavoriteWallpaper,
} from './game/wallpapers';

type DrawerTab =
  | 'create'
  | 'join'
  | 'rank'
  | 'shop'
  | 'backpack'
  | 'replay';
type WallpaperGalleryTab = WallpaperSource | 'favorites';
type AccountSubPanel = null | 'ai-stats' | 'pvp-stats' | 'rename';
type AppView = 'home' | 'xiangqi' | 'jieqi' | 'banqi' | 'game' | 'auth';
type AuthViewMode = 'login' | 'register' | 'upgrade';
type PveReadyStage = 'none' | 'waiting' | 'stamped';
type LobbyFriendMode = 'create' | 'join';

const GUEST_NICKNAME_PREFIX = '游客';
const MIN_RENAME_RUNES = 2;
const MAX_RENAME_RUNES = 16;
const WEEKLY_FREE_RENAMES = 1;
const MIN_USERNAME_LEN = 3;
const MAX_USERNAME_LEN = 20;
const MIN_PASSWORD_LEN = 8;
const MAX_PASSWORD_LEN = 64;
const MAX_PASSWORD_BYTES = 72;
const CAPTCHA_CODE_LEN = 4;

function isValidRegistrationUsername(username: string): boolean {
  if (username.length < MIN_USERNAME_LEN || username.length > MAX_USERNAME_LEN) {
    return false;
  }
  if (!/^[A-Za-z][A-Za-z0-9_-]*[A-Za-z0-9]$/.test(username)) {
    return false;
  }
  return !/[_-]{2}/.test(username);
}

function validateRegistrationPassword(
  password: string,
  username: string,
): string | null {
  const passLen = Array.from(password).length;
  if (passLen < MIN_PASSWORD_LEN || passLen > MAX_PASSWORD_LEN) {
    return `密码长度需为 ${MIN_PASSWORD_LEN}~${MAX_PASSWORD_LEN} 位`;
  }
  if (new TextEncoder().encode(password).length > MAX_PASSWORD_BYTES) {
    return `密码编码长度不能超过 ${MAX_PASSWORD_BYTES} 字节，请缩短密码`;
  }
  if (/[\s\u0000-\u001F\u007F]/.test(password)) {
    return '密码不能包含空格或控制字符';
  }
  if (username && password.toLowerCase() === username.toLowerCase()) {
    return '密码不能与用户名相同';
  }
  let categories = 0;
  if (/[A-Za-z]/.test(password)) categories += 1;
  if (/[0-9]/.test(password)) categories += 1;
  if (/[^A-Za-z0-9]/.test(password)) categories += 1;
  if (categories < 2) {
    return '密码需至少包含字母、数字、符号中的两种';
  }
  return null;
}

const STORAGE_JWT_KEY = 'xiangqi_jwt_token';
const STORAGE_NICKNAME_KEY = 'xiangqi_nickname';
const STORAGE_AI_PIECE_SKIN_KEY = 'xiangqi_ai_piece_skin_id';
const STORAGE_PVE_SIDE_KEY = 'xiangqi_pve_preferred_side';
const STORAGE_BOARD_OPACITY_KEY = 'xiangqi_board_opacity';

const MIN_BOARD_OPACITY = 45;
const MAX_BOARD_OPACITY = 100;
const DEFAULT_BOARD_OPACITY = 100;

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
let unmounted = false;

const currentView = ref<AppView>('home');
const pveReadyStage = ref<PveReadyStage>('none');
const lobbyFriendMode = ref<LobbyFriendMode>('create');
const tabTakenOver = ref(false);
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
const sidebarVisible = ref(true);
const activeDrawer = ref<DrawerTab | null>(null);
const isFullscreen = ref(false);
const isMuted = ref(soundEngine.isMuted());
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
const authUsername = ref('');
const authNickname = ref('');
const authPassword = ref('');
const authConfirmPassword = ref('');
const authCaptchaCode = ref('');
const authCaptchaId = ref('');
const authCaptchaImage = ref('');
const authShowPassword = ref(false);
const authShowConfirmPassword = ref(false);
const authSubmitting = ref(false);
const authLoadingCaptcha = ref(false);
const authError = ref('');
const remainingRenames = ref<number>(WEEKLY_FREE_RENAMES);
const isUpdatingProfile = ref(false);
const isUsingItem = ref(false);
const accountWrapRef = ref<HTMLElement | null>(null);
const avatarFileInputRef = ref<HTMLInputElement | null>(null);
const accountPopoverOpen = ref(false);
const accountSubPanel = ref<AccountSubPanel>(null);
const isPickingAvatarFile = ref(false);
let accountHoverCloseTimer: number | null = null;
const MAX_AVATAR_UPLOAD_BYTES = 2 * 1024 * 1024;
const MAX_AVATAR_DATA_URL_BYTES = 80 * 1024;
const AVATAR_CROP_SIZE = 200;

const myCustomAvatarUrl = computed<string | null>(() =>
  getCustomAvatarUrl(myAvatarId.value),
);
const myAvatarSrc = computed<string>(() => {
  if (myCustomAvatarUrl.value) return myCustomAvatarUrl.value;
  return getIdenticonDataUrl(myUid.value || myNickname.value || 'guest');
});

function clearAccountHoverTimer(): void {
  if (accountHoverCloseTimer !== null) {
    window.clearTimeout(accountHoverCloseTimer);
    accountHoverCloseTimer = null;
  }
}

function handleAccountMouseEnter(): void {
  if (
    typeof window !== 'undefined' &&
    window.matchMedia('(hover: none)').matches
  ) {
    return;
  }
  clearAccountHoverTimer();
  accountPopoverOpen.value = true;
}

function handleAccountMouseLeave(): void {
  if (
    typeof window !== 'undefined' &&
    window.matchMedia('(hover: none)').matches
  ) {
    return;
  }
  if (isPickingAvatarFile.value || accountSubPanel.value !== null) {
    return;
  }
  const activeEl = document.activeElement;
  if (
    activeEl &&
    accountWrapRef.value?.contains(activeEl) &&
    (activeEl.tagName === 'INPUT' || activeEl.tagName === 'TEXTAREA')
  ) {
    return;
  }
  clearAccountHoverTimer();
  accountHoverCloseTimer = window.setTimeout(() => {
    accountPopoverOpen.value = false;
    accountSubPanel.value = null;
    accountHoverCloseTimer = null;
  }, 160);
}

function handleAccountAvatarClick(): void {
  clearAccountHoverTimer();
  accountPopoverOpen.value = !accountPopoverOpen.value;
  if (!accountPopoverOpen.value) {
    accountSubPanel.value = null;
  }
}

function openAccountPopover(panel: AccountSubPanel = null): void {
  clearAccountHoverTimer();
  accountPopoverOpen.value = true;
  accountSubPanel.value = panel;
}

function closeAccountPopover(): void {
  clearAccountHoverTimer();
  accountPopoverOpen.value = false;
  accountSubPanel.value = null;
}

function toggleAccountSubPanel(panel: Exclude<AccountSubPanel, null>): void {
  accountSubPanel.value = accountSubPanel.value === panel ? null : panel;
}
const myToken = ref<string>('');
const myElo = ref<number>(DEFAULT_ELO);
const myWins = ref<number>(0);
const myLosses = ref<number>(0);
const myDraws = ref<number>(0);
const myPvEStats = ref<PvEStats>(emptyPvEStats());
const myPvPStats = ref<DifficultyRecord>({ wins: 0, losses: 0, draws: 0 });
const aiTotalStats = computed<DifficultyRecord>(() => ({
  wins:
    myPvEStats.value.easy.wins +
    myPvEStats.value.medium.wins +
    myPvEStats.value.master.wins,
  losses:
    myPvEStats.value.easy.losses +
    myPvEStats.value.medium.losses +
    myPvEStats.value.master.losses,
  draws:
    myPvEStats.value.easy.draws +
    myPvEStats.value.medium.draws +
    myPvEStats.value.master.draws,
}));
const pvpWinRate = computed<string>(() => {
  const total =
    myPvPStats.value.wins + myPvPStats.value.losses + myPvPStats.value.draws;
  if (total <= 0) return '--';
  return `${Math.round((myPvPStats.value.wins / total) * 100)}%`;
});
const myPoints = ref<number>(DEFAULT_INITIAL_POINTS);
const mySkins = ref<SkinLoadout>({
  board_skin_id: DEFAULT_BOARD_SKIN_ID,
  piece_skin_id: DEFAULT_PIECE_SKIN_ID,
});

const selectedAiDifficulty = ref<AiDifficultyValue>(AiDifficulty.MEDIUM);
const preferredPvESide = ref<SideValue>(Side.RED);
const pendingUndoRequest = ref(false);
const showAiSkinPicker = ref(false);
const aiSkinPickerRef = ref<HTMLElement | null>(null);
const replayFileInputRef = ref<HTMLInputElement | null>(null);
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
const isOfferingDraw = ref(false);
const isRequestingUndo = ref(false);
const pvpUndoUsedThisTurn = ref(false);
const pvpDrawUsedThisTurn = ref(false);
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

function clearPvPRequestStates(resetTurnUsage = false): void {
  isOfferingDraw.value = false;
  isRequestingUndo.value = false;
  incomingDrawOffer.value = null;
  incomingUndoOffer.value = null;
  stopUndoOfferCountdown();
  if (resetTurnUsage) {
    pvpUndoUsedThisTurn.value = false;
    pvpDrawUsedThisTurn.value = false;
  }
}
const updateAvailable = ref(false);
const updateBannerDismissed = ref(false);
let versionCheckTimer: number | null = null;

// Replay state (auto-saved recent 10 games per user + AI step-by-step analysis)
const savedReplays = ref<SavedReplay[]>([]);
const activeGameFrames = ref<ReplayFrame[]>([]);
const activeReplay = ref<SavedReplay | null>(null);
const replayStepIndex = ref(0);
const isAnalyzingStep = ref(false);
const isBatchAnalyzing = ref(false);
const analyzingStepIndex = ref<number | null>(null);
let batchAnalyzeCancelled = false;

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
const showPostgameTimePicker = ref(false);
const roomDialogMode = ref<'create' | 'join' | null>(null);
const LOW_TIME_WARN_SEC = 10;
const LOW_TIME_URGENT_SEC = 5;
let lastCountdownTickKey = '';
let lastClockTickAtMs = 0;
let pendingAnalyzeWaiter: {
  requestId: string;
  resolve: (res: StepAnalysis | null) => void;
} | null = null;
const isCheck = ref(false);
const manualFlip = ref(false);
const lastSettlement = ref<GameOverNotify | null>(null);

const chatInput = ref('');
const chatInputRef = ref<HTMLInputElement | null>(null);
const chatFeedRef = ref<HTMLElement | null>(null);
const chatPopoverOpen = ref(false);
const chatPopoverWrapRef = ref<HTMLElement | null>(null);
const unreadChatCount = ref(0);
const roomMessages = ref<ChatBroadcast[]>([]);

const MAX_CHAT_BADGE_COUNT = 99;
const WALLPAPER_INFINITE_SCROLL_THRESHOLD_PX = 160;

type EmojiPickerTab = 'emoji' | 'phrases';
const MAX_CHAT_INPUT_LENGTH = 200;
const CHAT_EMOJIS: readonly string[] = [
  '😊', '😂', '🤣', '😅', '😉', '😎', '🤔',
  '😮', '😱', '😭', '😤', '🥳', '🤝', '👏',
  '👍', '🙏', '💪', '🔥', '⚔️', '🏆', '🎯',
  '🍵', '☕', '🎉', '💯', '❤️', '✨', '👀',
];
const CHAT_QUICK_PHRASES: readonly string[] = [
  '好棋！👏',
  '手滑了 😅',
  '请多指教 🙏',
  '喝杯茶冷静一下 🍵',
  '将军！⚔️',
  '承让承让 🤝',
  '思考中… 🤔',
  '绝妙一手 🔥',
  '再来一局！🏆',
  '棋逢对手 😎',
];

const emojiPickerOpen = ref(false);
const emojiPickerTab = ref<EmojiPickerTab>('emoji');
const emojiPickerWrapRef = ref<HTMLElement | null>(null);

const WALLPAPER_MENU_WIDTH_PX = 196;
const WALLPAPER_MENU_HEIGHT_PX = 196;
const WALLPAPER_MENU_PADDING_PX = 12;
const WALLPAPER_SKELETON_COUNT = 8;
const WALLPAPER_FADE_MS = 380;
const RELOAD_AFTER_LEAVE_TIMEOUT_MS = 600;

function clampBoardOpacity(value: number): number {
  if (!Number.isFinite(value)) return DEFAULT_BOARD_OPACITY;
  return Math.min(MAX_BOARD_OPACITY, Math.max(MIN_BOARD_OPACITY, Math.round(value)));
}

function loadSavedBoardOpacity(): number {
  try {
    const raw = window.localStorage.getItem(STORAGE_BOARD_OPACITY_KEY);
    if (raw === null || raw === '') return DEFAULT_BOARD_OPACITY;
    return clampBoardOpacity(Number(raw));
  } catch {
    return DEFAULT_BOARD_OPACITY;
  }
}

const boardOpacity = ref<number>(loadSavedBoardOpacity());

function updateBoardOpacity(value: number): void {
  const next = clampBoardOpacity(value);
  boardOpacity.value = next;
  try {
    window.localStorage.setItem(STORAGE_BOARD_OPACITY_KEY, String(next));
  } catch {
    // Ignore storage quota or private-mode errors.
  }
}

function handleBoardOpacityInput(ev: Event): void {
  const input = ev.target as HTMLInputElement | null;
  if (!input) return;
  updateBoardOpacity(Number(input.value));
}

const activeWallpaper = ref<WallpaperItem | null>(loadSavedWallpaper());
const displayedWallpaper = ref<WallpaperItem | null>(null);
const previousWallpaper = ref<WallpaperItem | null>(null);
const wallpaperLayerOpacity = ref(1);
const isWallpaperImageLoading = ref(false);
const wallpaperGalleryOpen = ref(false);
const wallpaperTab = ref<WallpaperGalleryTab>('wallhaven');
const wallhavenCategory = ref<WallhavenCategory>('all');
const wallhavenSort = ref<WallhavenSort>('toplist');
const wallhavenPage = ref<number>(WALLHAVEN_MIN_PAGE);
const wallhavenItems = ref<WallpaperItem[]>([]);
const bingItems = ref<WallpaperItem[]>([]);
const favoriteWallpapers = ref<WallpaperItem[]>(loadFavoriteWallpapers());
const wallpaperLoading = ref(false);
const wallpaperLoadingMore = ref(false);
const wallhavenHasMore = ref(true);
const wallpaperError = ref('');
const wpGridScrollRef = ref<HTMLElement | null>(null);
const isSwitchingRandomWallpaper = ref(false);
const leaveRoomConfirmOpen = ref(false);
const wallpaperContextMenu = ref<{ open: boolean; x: number; y: number }>({
  open: false,
  x: 0,
  y: 0,
});
const wallpaperContextMenuRef = ref<HTMLElement | null>(null);
const wallpaperWindow = new WallpaperSlidingWindow();
let activeDecodedWallpaperImg: HTMLImageElement | null = null;
let wallpaperFetchController: AbortController | null = null;
let wallpaperAppendController: AbortController | null = null;
let wallpaperBgFetchController: AbortController | null = null;
let wallpaperNextPageController: AbortController | null = null;
let wallpaperPrefetchPage = WALLHAVEN_MIN_PAGE;
let wallpaperLoadSeq = 0;
let wallpaperFadeCleanupTimer: number | null = null;
let pendingReloadAfterLeave = false;
let reloadAfterLeaveTimer: number | null = null;

function clearWallpaperFadeTimer(): void {
  if (wallpaperFadeCleanupTimer !== null) {
    window.clearTimeout(wallpaperFadeCleanupTimer);
    wallpaperFadeCleanupTimer = null;
  }
}

function clearReloadAfterLeaveTimer(): void {
  if (reloadAfterLeaveTimer !== null) {
    window.clearTimeout(reloadAfterLeaveTimer);
    reloadAfterLeaveTimer = null;
  }
}

function buildWallpaperCssStyle(wp: WallpaperItem | null): Record<string, string> {
  const style: Record<string, string> = {};
  if (!wp) return style;
  if (wp.fullUrl) {
    const proxiedCssUrl = formatProxiedCssImageUrl(wp.fullUrl);
    if (proxiedCssUrl) {
      style.backgroundImage = proxiedCssUrl;
    }
  } else if (wp.cssBackground) {
    style.background = wp.cssBackground;
  }
  return style;
}

const isBattleView = computed(
  () => currentView.value === 'game' || isFullscreen.value,
);
const showBattleWallpaper = computed(
  () =>
    isBattleView.value &&
    (displayedWallpaper.value !== null || previousWallpaper.value !== null),
);
const battleWallpaperStyle = computed<Record<string, string>>(() => ({
  ...buildWallpaperCssStyle(displayedWallpaper.value),
  opacity: String(wallpaperLayerOpacity.value),
}));
const previousWallpaperStyle = computed<Record<string, string>>(() =>
  buildWallpaperCssStyle(previousWallpaper.value),
);
const activeWallpaperDownloadUrl = computed(() =>
  buildWallpaperDownloadUrl(activeWallpaper.value),
);
const isActiveWallpaperFavorited = computed(() =>
  isWallpaperFavorited(activeWallpaper.value?.id, favoriteWallpapers.value),
);
const galleryItems = computed<readonly WallpaperItem[]>(() => {
  if (wallpaperTab.value === 'wallhaven') return wallhavenItems.value;
  if (wallpaperTab.value === 'bing') return bingItems.value;
  if (wallpaperTab.value === 'favorites') return favoriteWallpapers.value;
  return SOLID_WALLPAPERS;
});

function handleToggleFavoriteWallpaper(item: WallpaperItem | null): void {
  if (!item) {
    showToast('当前为默认背景，暂不支持收藏');
    return;
  }
  const result = toggleFavoriteWallpaper(item, favoriteWallpapers.value);
  favoriteWallpapers.value = result.items;
  showToast(result.favorited ? '已收藏壁纸' : '已取消收藏');
}

function resetWallpaperGridScroll(): void {
  if (wpGridScrollRef.value) {
    wpGridScrollRef.value.scrollTop = 0;
  }
}

function swapDisplayedWallpaper(item: WallpaperItem | null): void {
  clearWallpaperFadeTimer();
  previousWallpaper.value = displayedWallpaper.value;
  displayedWallpaper.value = item;
  wallpaperLayerOpacity.value = 0;
  window.requestAnimationFrame(() => {
    window.requestAnimationFrame(() => {
      if (unmounted) return;
      wallpaperLayerOpacity.value = 1;
    });
  });
  wallpaperFadeCleanupTimer = window.setTimeout(() => {
    previousWallpaper.value = null;
    wallpaperFadeCleanupTimer = null;
  }, WALLPAPER_FADE_MS);
}

function getCombinedWallpaperPool(): WallpaperItem[] {
  return [...wallhavenItems.value, ...bingItems.value];
}

function syncWallpaperWindowPool(): void {
  const pool = getCombinedWallpaperPool();
  if (pool.length > 0) {
    wallpaperWindow.setPool(pool, activeWallpaper.value?.id ?? null);
  }
}

function stopBattleWallpaperWindow(): void {
  if (wallpaperBgFetchController) {
    wallpaperBgFetchController.abort();
    wallpaperBgFetchController = null;
  }
  if (wallpaperNextPageController) {
    wallpaperNextPageController.abort();
    wallpaperNextPageController = null;
  }
  wallpaperWindow.stop();
}

async function maybePrefetchNextWallhavenPage(): Promise<void> {
  if (!isBattleView.value || unmounted || wallpaperNextPageController) {
    return;
  }
  if (wallpaperWindow.getRemainingUnshownCount() >= WALLPAPER_LOW_WATERMARK) {
    return;
  }
  const nextPage =
    wallpaperPrefetchPage >= WALLHAVEN_MAX_PAGE
      ? WALLHAVEN_MIN_PAGE
      : wallpaperPrefetchPage + 1;
  const controller = new AbortController();
  wallpaperNextPageController = controller;
  try {
    const items = await fetchRemoteWallpapers(
      'wallhaven',
      {
        category: wallhavenCategory.value,
        sort: wallhavenSort.value,
        page: nextPage,
      },
      controller.signal,
    );
    if (controller.signal.aborted || unmounted || !isBattleView.value) {
      return;
    }
    wallpaperPrefetchPage = nextPage;
    if (items.length > 0) {
      wallpaperWindow.appendPool(items);
    }
  } catch {
    // Silent background pagination failure; existing pool will recycle cleanly.
  } finally {
    if (wallpaperNextPageController === controller) {
      wallpaperNextPageController = null;
    }
  }
}

async function startBattleWallpaperWindow(): Promise<void> {
  if (!isBattleView.value || unmounted) return;
  const existingPool = getCombinedWallpaperPool();
  if (existingPool.length >= 2) {
    wallpaperWindow.start(existingPool, activeWallpaper.value?.id ?? null);
    return;
  }
  if (wallpaperBgFetchController) {
    return;
  }
  const controller = new AbortController();
  wallpaperBgFetchController = controller;
  try {
    const items = await fetchRemoteWallpapers(
      'wallhaven',
      {
        category: wallhavenCategory.value,
        sort: wallhavenSort.value,
        page: wallhavenPage.value,
      },
      controller.signal,
    );
    if (controller.signal.aborted || unmounted || !isBattleView.value) {
      return;
    }
    if (wallhavenItems.value.length === 0 && items.length > 0) {
      wallhavenItems.value = items;
    }
    const pool = getCombinedWallpaperPool();
    wallpaperWindow.start(
      pool.length > 0 ? pool : items,
      activeWallpaper.value?.id ?? null,
    );
  } catch {
    // Silent background preload failure; manual switch will retry on demand.
  } finally {
    if (wallpaperBgFetchController === controller) {
      wallpaperBgFetchController = null;
    }
  }
}

async function applyWallpaper(
  item: WallpaperItem,
  persist = true,
): Promise<void> {
  const seq = ++wallpaperLoadSeq;

  if (!item.fullUrl) {
    isWallpaperImageLoading.value = false;
    activeDecodedWallpaperImg = null;
    activeWallpaper.value = item;
    wallpaperWindow.setActiveId(item.id);
    if (persist) {
      saveWallpaper(item);
    }
    swapDisplayedWallpaper(item);
    return;
  }

  const proxiedUrl = buildWallpaperImageUrl(item.fullUrl);
  if (!proxiedUrl) {
    showToast('壁纸地址无效');
    return;
  }

  isWallpaperImageLoading.value = true;
  try {
    const decodedImg = await decodeWallpaperImage(proxiedUrl);
    if (seq !== wallpaperLoadSeq || unmounted) {
      return;
    }
    activeDecodedWallpaperImg = decodedImg;
    activeWallpaper.value = item;
    wallpaperWindow.setActiveId(item.id);
    if (persist) {
      saveWallpaper(item);
    }
    swapDisplayedWallpaper(item);
  } catch {
    if (seq === wallpaperLoadSeq && !unmounted) {
      showToast('壁纸加载失败，已保留当前背景');
    }
  } finally {
    if (seq === wallpaperLoadSeq) {
      isWallpaperImageLoading.value = false;
    }
  }
}

function resetBattleWallpaper(): void {
  wallpaperLoadSeq += 1;
  isWallpaperImageLoading.value = false;
  clearWallpaperFadeTimer();
  activeDecodedWallpaperImg = null;
  activeWallpaper.value = null;
  displayedWallpaper.value = null;
  previousWallpaper.value = null;
  wallpaperLayerOpacity.value = 1;
  wallpaperWindow.setActiveId(null);
  clearSavedWallpaper();
  wallpaperContextMenu.value.open = false;
  showToast('已恢复默认背景');
}

interface WallpaperLoadResult {
  readonly items: readonly WallpaperItem[];
  readonly aborted: boolean;
}

async function loadWallpaperSource(
  source: 'wallhaven' | 'bing',
  forceRefresh = false,
): Promise<WallpaperLoadResult> {
  if (!forceRefresh) {
    if (source === 'bing' && bingItems.value.length > 0) {
      return { items: bingItems.value, aborted: false };
    }
    if (source === 'wallhaven' && wallhavenItems.value.length > 0) {
      return { items: wallhavenItems.value, aborted: false };
    }
  }
  if (wallpaperFetchController) {
    wallpaperFetchController.abort();
  }
  if (source === 'wallhaven' && wallpaperAppendController) {
    wallpaperAppendController.abort();
    wallpaperAppendController = null;
    wallpaperLoadingMore.value = false;
  }
  const controller = new AbortController();
  wallpaperFetchController = controller;
  wallpaperLoading.value = true;
  wallpaperError.value = '';
  try {
    const items = await fetchRemoteWallpapers(
      source,
      source === 'wallhaven'
        ? {
            category: wallhavenCategory.value,
            sort: wallhavenSort.value,
            page: wallhavenPage.value,
          }
        : {},
      controller.signal,
    );
    if (source === 'wallhaven') {
      wallhavenItems.value = items;
      wallhavenHasMore.value =
        items.length > 0 && wallhavenPage.value < WALLHAVEN_MAX_PAGE;
    } else {
      bingItems.value = items;
    }
    syncWallpaperWindowPool();
    if (items.length === 0) {
      wallpaperError.value = '暂无可用壁纸，请稍后重试或切换分类';
    }
    return { items, aborted: false };
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') {
      return { items: [], aborted: true };
    }
    wallpaperError.value =
      err instanceof Error ? err.message : '加载壁纸失败，请稍后重试';
    return { items: [], aborted: false };
  } finally {
    if (wallpaperFetchController === controller) {
      wallpaperFetchController = null;
      wallpaperLoading.value = false;
    }
  }
}

async function loadNextWallhavenPage(): Promise<void> {
  if (
    wallpaperTab.value !== 'wallhaven' ||
    wallpaperLoading.value ||
    wallpaperLoadingMore.value ||
    !wallhavenHasMore.value ||
    wallhavenPage.value >= WALLHAVEN_MAX_PAGE
  ) {
    return;
  }
  const nextPage = wallhavenPage.value + 1;
  if (wallpaperAppendController) {
    wallpaperAppendController.abort();
  }
  const controller = new AbortController();
  wallpaperAppendController = controller;
  wallpaperLoadingMore.value = true;
  try {
    const items = await fetchRemoteWallpapers(
      'wallhaven',
      {
        category: wallhavenCategory.value,
        sort: wallhavenSort.value,
        page: nextPage,
      },
      controller.signal,
    );
    if (controller.signal.aborted || unmounted) {
      return;
    }
    wallhavenPage.value = nextPage;
    wallpaperPrefetchPage = Math.max(wallpaperPrefetchPage, nextPage);
    if (items.length === 0) {
      wallhavenHasMore.value = false;
      return;
    }
    const existingIds = new Set(wallhavenItems.value.map((item) => item.id));
    const uniqueNew = items.filter((item) => !existingIds.has(item.id));
    if (uniqueNew.length > 0) {
      wallhavenItems.value = [...wallhavenItems.value, ...uniqueNew];
      wallpaperWindow.appendPool(uniqueNew);
    }
    if (nextPage >= WALLHAVEN_MAX_PAGE) {
      wallhavenHasMore.value = false;
    }
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') {
      return;
    }
    showToast('加载更多壁纸失败，请稍后重试');
  } finally {
    if (wallpaperAppendController === controller) {
      wallpaperAppendController = null;
      wallpaperLoadingMore.value = false;
    }
  }
}

function handleWallpaperGridScroll(ev: Event): void {
  if (wallpaperTab.value !== 'wallhaven') return;
  const el = ev.target as HTMLElement | null;
  if (!el) return;
  if (
    el.scrollTop + el.clientHeight >=
    el.scrollHeight - WALLPAPER_INFINITE_SCROLL_THRESHOLD_PX
  ) {
    void loadNextWallhavenPage();
  }
}

function openWallpaperGallery(): void {
  wallpaperContextMenu.value.open = false;
  wallpaperGalleryOpen.value = true;
  if (wallpaperTab.value === 'wallhaven' && wallhavenItems.value.length === 0) {
    void loadWallpaperSource('wallhaven');
  } else if (wallpaperTab.value === 'bing' && bingItems.value.length === 0) {
    void loadWallpaperSource('bing');
  }
}

function closeWallpaperGallery(): void {
  if (wallpaperAppendController) {
    wallpaperAppendController.abort();
    wallpaperAppendController = null;
    wallpaperLoadingMore.value = false;
  }
  wallpaperGalleryOpen.value = false;
}

function selectWallpaperTab(tab: WallpaperGalleryTab): void {
  if (tab !== 'wallhaven' && wallpaperAppendController) {
    wallpaperAppendController.abort();
    wallpaperAppendController = null;
    wallpaperLoadingMore.value = false;
  }
  wallpaperTab.value = tab;
  wallpaperError.value = '';
  resetWallpaperGridScroll();
  if (tab === 'wallhaven' && wallhavenItems.value.length === 0) {
    void loadWallpaperSource('wallhaven');
  } else if (tab === 'bing' && bingItems.value.length === 0) {
    void loadWallpaperSource('bing');
  }
}

function selectWallhavenCategory(category: WallhavenCategory): void {
  if (wallhavenCategory.value === category && wallhavenItems.value.length > 0) {
    return;
  }
  if (wallpaperNextPageController) {
    wallpaperNextPageController.abort();
    wallpaperNextPageController = null;
  }
  wallhavenCategory.value = category;
  wallhavenPage.value = WALLHAVEN_MIN_PAGE;
  wallhavenHasMore.value = true;
  wallpaperPrefetchPage = WALLHAVEN_MIN_PAGE;
  resetWallpaperGridScroll();
  void loadWallpaperSource('wallhaven', true);
}

function selectWallhavenSort(sort: WallhavenSort): void {
  if (wallhavenSort.value === sort && wallhavenItems.value.length > 0) {
    return;
  }
  if (wallpaperNextPageController) {
    wallpaperNextPageController.abort();
    wallpaperNextPageController = null;
  }
  wallhavenSort.value = sort;
  wallhavenPage.value = WALLHAVEN_MIN_PAGE;
  wallhavenHasMore.value = true;
  wallpaperPrefetchPage = WALLHAVEN_MIN_PAGE;
  resetWallpaperGridScroll();
  void loadWallpaperSource('wallhaven', true);
}

function handleWallhavenNextBatch(): void {
  wallhavenPage.value =
    wallhavenPage.value >= WALLHAVEN_MAX_PAGE
      ? WALLHAVEN_MIN_PAGE
      : wallhavenPage.value + 1;
  wallhavenHasMore.value = wallhavenPage.value < WALLHAVEN_MAX_PAGE;
  resetWallpaperGridScroll();
  void loadWallpaperSource('wallhaven', true);
}

async function handleRandomSwitchWallpaper(): Promise<void> {
  wallpaperContextMenu.value.open = false;

  // Fast path: pop already-decoded wallpaper from the sliding window for 0ms swap
  const preloaded = wallpaperWindow.popNext(activeWallpaper.value?.id ?? null);
  if (preloaded) {
    wallpaperLoadSeq += 1;
    isWallpaperImageLoading.value = false;
    activeDecodedWallpaperImg = preloaded.image;
    activeWallpaper.value = preloaded.item;
    saveWallpaper(preloaded.item);
    swapDisplayedWallpaper(preloaded.item);
    void maybePrefetchNextWallhavenPage();
    return;
  }

  // Coalesced fallback path: wait for single active preload instead of bursting requests
  if (isSwitchingRandomWallpaper.value) return;
  isSwitchingRandomWallpaper.value = true;
  try {
    let pool: WallpaperItem[] = getCombinedWallpaperPool();
    if (pool.length < 2) {
      const result = await loadWallpaperSource('wallhaven', pool.length === 0);
      if (result.aborted || unmounted || !isBattleView.value) {
        return;
      }
      pool = [...result.items, ...bingItems.value];
      if (pool.length > 0 && isBattleView.value) {
        wallpaperWindow.start(pool, activeWallpaper.value?.id ?? null);
      }
    } else if (isBattleView.value && !wallpaperWindow.isRunning()) {
      wallpaperWindow.start(pool, activeWallpaper.value?.id ?? null);
    }

    const nextEntry = await wallpaperWindow.waitForNext(
      activeWallpaper.value?.id ?? null,
    );
    if (unmounted || !isBattleView.value) {
      return;
    }
    if (nextEntry) {
      wallpaperLoadSeq += 1;
      isWallpaperImageLoading.value = false;
      activeDecodedWallpaperImg = nextEntry.image;
      activeWallpaper.value = nextEntry.item;
      saveWallpaper(nextEntry.item);
      swapDisplayedWallpaper(nextEntry.item);
      void maybePrefetchNextWallhavenPage();
      return;
    }

    // Entire remote pool is unreachable: silently fall back to a solid preset
    const fallback = pickRandomWallpaper(
      SOLID_WALLPAPERS,
      activeWallpaper.value?.id ?? null,
    );
    if (fallback) {
      await applyWallpaper(fallback);
      showToast('在线壁纸暂不可用，已切换至纯色背景');
    }
  } finally {
    isSwitchingRandomWallpaper.value = false;
  }
}

function triggerWallpaperDownload(item: WallpaperItem | null): void {
  const url = buildWallpaperDownloadUrl(item);
  if (!url || !item) {
    showToast('当前背景为纯色渐变，暂不支持下载');
    return;
  }
  wallpaperContextMenu.value.open = false;
  const link = document.createElement('a');
  link.href = url;
  link.download = `${item.id}.jpg`;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
}

function handleStageContextMenu(ev: MouseEvent): void {
  if (!isBattleView.value) return;
  const target = ev.target as HTMLElement | null;
  if (
    target &&
    target.closest(
      'canvas, button, input, textarea, select, a, .side-drawer, .wallpaper-modal-backdrop, .wallpaper-context-menu, .emoji-popover, .account-popover, .ai-skin-picker, .chat-popover',
    )
  ) {
    return;
  }
  ev.preventDefault();
  const maxX = Math.max(
    WALLPAPER_MENU_PADDING_PX,
    window.innerWidth - WALLPAPER_MENU_WIDTH_PX - WALLPAPER_MENU_PADDING_PX,
  );
  const maxY = Math.max(
    WALLPAPER_MENU_PADDING_PX,
    window.innerHeight - WALLPAPER_MENU_HEIGHT_PX - WALLPAPER_MENU_PADDING_PX,
  );
  wallpaperContextMenu.value = {
    open: true,
    x: Math.min(Math.max(WALLPAPER_MENU_PADDING_PX, ev.clientX), maxX),
    y: Math.min(Math.max(WALLPAPER_MENU_PADDING_PX, ev.clientY), maxY),
  };
}

function toggleEmojiPicker(): void {
  if (!loggedIn.value || !hasActiveRoom.value) return;
  emojiPickerOpen.value = !emojiPickerOpen.value;
}

function insertChatEmoji(token: string, closeAfter: boolean): void {
  if (!loggedIn.value || !hasActiveRoom.value) return;
  const nextValue = `${chatInput.value}${token}`;
  if (nextValue.length > MAX_CHAT_INPUT_LENGTH) {
    showToast(`消息长度不能超过 ${MAX_CHAT_INPUT_LENGTH} 字`);
    return;
  }
  chatInput.value = nextValue;
  if (closeAfter) {
    emojiPickerOpen.value = false;
  }
  void nextTick(() => {
    chatInputRef.value?.focus();
  });
}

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

function toggleSound(): void {
  isMuted.value = soundEngine.toggleMuted();
  showToast(isMuted.value ? '已静音' : '音效已开启');
}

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
    if (wallpaperContextMenu.value.open) {
      wallpaperContextMenu.value.open = false;
    }
    if (wallpaperGalleryOpen.value) {
      closeWallpaperGallery();
    }
    if (emojiPickerOpen.value) {
      emojiPickerOpen.value = false;
    }
    if (accountPopoverOpen.value) {
      closeAccountPopover();
    }
    if (showAiSkinPicker.value) {
      showAiSkinPicker.value = false;
    }
    if (chatPopoverOpen.value) {
      chatPopoverOpen.value = false;
      emojiPickerOpen.value = false;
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
    if (
      !wallpaperContextMenuRef.value ||
      !target ||
      !wallpaperContextMenuRef.value.contains(target)
    ) {
      wallpaperContextMenu.value.open = false;
    }
  }
  if (emojiPickerOpen.value) {
    if (
      !emojiPickerWrapRef.value ||
      !target ||
      !emojiPickerWrapRef.value.contains(target)
    ) {
      emojiPickerOpen.value = false;
    }
  }
  if (accountPopoverOpen.value) {
    if (
      !accountWrapRef.value ||
      !target ||
      !accountWrapRef.value.contains(target)
    ) {
      closeAccountPopover();
    }
  }
  if (showAiSkinPicker.value) {
    if (
      !aiSkinPickerRef.value ||
      !target ||
      !aiSkinPickerRef.value.contains(target)
    ) {
      showAiSkinPicker.value = false;
    }
  }
  if (chatPopoverOpen.value) {
    if (
      !chatPopoverWrapRef.value ||
      !target ||
      !chatPopoverWrapRef.value.contains(target)
    ) {
      chatPopoverOpen.value = false;
      emojiPickerOpen.value = false;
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

function formatTimeControlLabel(totalMs: number, stepMs: number): string {
  const totalMin = Math.max(1, Math.round(totalMs / 60_000));
  const stepSec = Math.max(1, Math.round(stepMs / 1000));
  return `局时 ${totalMin} 分钟 · 步时 ${stepSec} 秒`;
}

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
      mySide.value === Side.NONE ||
      snapshot.value.current_turn !== mySide.value
    ) {
      return false;
    }
    return snapshot.value.move_count >= 2;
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

interface SeatBarData {
  side: SideValue;
  sideLabel: string;
  nickname: string;
  isBot: boolean;
  isReady: boolean;
  avatarUrl: string | null;
  avatarFallback: string;
  online: boolean;
  seated: boolean;
  isTurn: boolean;
  stepLeftMs: number;
  totalLeftMs: number;
  lowTimeSec: number | null;
  isUrgentLowTime: boolean;
  capturedItems: CapturedItem[];
  capturedSide: SideValue;
  capturedSkinId: number;
}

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
    emojiPickerOpen.value = false;
  }
  if (showAiSkinPicker.value && loggedIn.value && shopItems.value.length === 0) {
    requestShopList();
  }
}

function scrollChatFeedToBottom(): void {
  void nextTick(() => {
    const el = chatFeedRef.value;
    if (el) {
      el.scrollTop = el.scrollHeight;
    }
  });
}

function toggleChatPopover(): void {
  chatPopoverOpen.value = !chatPopoverOpen.value;
  if (chatPopoverOpen.value) {
    unreadChatCount.value = 0;
    showAiSkinPicker.value = false;
    scrollChatFeedToBottom();
  } else {
    emojiPickerOpen.value = false;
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
  const undoPart = over.undo_penalty ? '（含悔棋积分减半）' : '';
  const rewardPart =
    myReward > 0 ? ` · 积分 +${myReward}${undoPart}` : undoPart;
  return `${winText} · 棋力 ${formatSignedDelta(myDelta)}${rewardPart}`;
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
  const date = new Date(tsMs);
  if (Number.isNaN(date.getTime())) {
    return '--:--';
  }
  const hours = String(date.getHours()).padStart(2, '0');
  const minutes = String(date.getMinutes()).padStart(2, '0');
  return `${hours}:${minutes}`;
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

const currentReplayFrame = computed<ReplayFrame | null>(() => {
  if (!activeReplay.value) return null;
  const idx = Math.max(
    0,
    Math.min(replayStepIndex.value, activeReplay.value.frames.length - 1),
  );
  return activeReplay.value.frames[idx] ?? null;
});

const currentReplayNextMove = computed<Move | null>(() => {
  if (!activeReplay.value) return null;
  return activeReplay.value.frames[replayStepIndex.value + 1]?.move ?? null;
});

const currentReplayAnalysis = computed<StepAnalysis | null>(() => {
  if (!activeReplay.value) return null;
  return activeReplay.value.analysis?.[replayStepIndex.value] ?? null;
});

const replayTotalAnalyzableSteps = computed<number>(() => {
  if (!activeReplay.value) return 0;
  return Math.max(0, activeReplay.value.frames.length - 1);
});

const replayAnalyzedCount = computed<number>(() => {
  const replay = activeReplay.value;
  if (!replay || !replay.analysis) return 0;
  const total = Math.max(0, replay.frames.length - 1);
  let count = 0;
  for (let i = 0; i < total; i++) {
    if (replay.analysis[i]) {
      count += 1;
    }
  }
  return count;
});

const replayAnalysisPercent = computed<number>(() => {
  const total = replayTotalAnalyzableSteps.value;
  if (total <= 0) return 0;
  return Math.min(100, Math.round((replayAnalyzedCount.value / total) * 100));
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
        sessionStorage.removeItem(STORAGE_JWT_KEY);
        loggedIn.value = false;
        isGuest.value = false;
      }
      settlePendingAuthLogin(false);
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
      isAnalyzingStep.value = false;
      if (pendingAnalyzeWaiter) {
        const waiter = pendingAnalyzeWaiter;
        pendingAnalyzeWaiter = null;
        waiter.resolve(null);
      }
    }
    const isMoveRejection =
      env.cmd === CmdId.MOVE_BROADCAST ||
      env.cmd === CmdId.MOVE_REQ ||
      env.code === ErrorCode.ILLEGAL_MOVE ||
      env.code === ErrorCode.NOT_YOUR_TURN;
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
      return;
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
      savedReplays.value = loadUserReplays(data.uid);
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
      sessionStorage.setItem(STORAGE_JWT_KEY, data.token);
      sessionStorage.setItem(STORAGE_NICKNAME_KEY, data.nickname);
      requestLeaderboard();
      requestShopList();
      redrawBoard();
      if (data.room_id) {
        joinRoomIdInput.value = data.room_id;
        void restoreActiveRoomOnLogin(data.room_id);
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
      sessionStorage.setItem(STORAGE_NICKNAME_KEY, resp.nickname);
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
          } else if (msg.sender_uid !== myUid.value) {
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
        clearPvPRequestStates(true);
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
          showToast('已悔棋（本局结算积分将减半）');
        }
      }
      if (snap.state !== RoomState.PLAYING) {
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
          steps: notify.steps || 2,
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
      const resp = env.payload as AnalyzeResp;
      const analysis: StepAnalysis = {
        from: { ...resp.from },
        to: { ...resp.to },
        winrateEstimate: resp.winrate_estimate,
      };
      if (
        pendingAnalyzeWaiter &&
        (!resp.request_id || resp.request_id === pendingAnalyzeWaiter.requestId)
      ) {
        const waiter = pendingAnalyzeWaiter;
        pendingAnalyzeWaiter = null;
        waiter.resolve(analysis);
      }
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
      pendingOptimisticMove.value = null;
      hintMove.value = null;
      isRequestingHint.value = false;
      pendingHintContext.value = null;
      isOfferingDraw.value = false;
      isRequestingUndo.value = false;
      pvpUndoUsedThisTurn.value = false;
      pvpDrawUsedThisTurn.value = false;
      incomingDrawOffer.value = null;
      incomingUndoOffer.value = null;
      stopUndoOfferCountdown();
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
        savedReplays.value = saveUserReplay(saved);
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
        showPostgameTimePicker.value = false;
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
      pvpLobbyState.value = notify;
      if (notify.phase === 'playing') {
        showPostgameTimePicker.value = false;
        lastSettlement.value = null;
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
      showPostgameTimePicker.value = false;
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
  showPostgameTimePicker.value = false;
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
  clearPvPRequestStates(true);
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

function resetAuthFormFields(): void {
  authUsername.value = '';
  authNickname.value = '';
  authPassword.value = '';
  authConfirmPassword.value = '';
  authCaptchaCode.value = '';
  authShowPassword.value = false;
  authShowConfirmPassword.value = false;
  authError.value = '';
}

async function refreshAuthCaptcha(): Promise<void> {
  if (authLoadingCaptcha.value) return;
  authLoadingCaptcha.value = true;
  try {
    const resp = await fetchAuthCaptcha();
    authCaptchaId.value = resp.captcha_id;
    authCaptchaImage.value = resp.image;
    authCaptchaCode.value = '';
  } catch (err) {
    authError.value =
      err instanceof Error && err.message ? err.message : '图形验证码加载失败，请点击重试';
  } finally {
    authLoadingCaptcha.value = false;
  }
}

function openAuthView(mode: AuthViewMode): void {
  closeAccountPopover();
  clearPveReadyTimer();
  pveReadyStage.value = 'none';
  if (isFullscreen.value) {
    exitFullscreen();
  }
  if (currentView.value !== 'auth' && currentView.value !== 'game') {
    authReturnView.value = currentView.value;
  }
  const effectiveMode: AuthViewMode =
    mode === 'upgrade' && !(loggedIn.value && isGuest.value) ? 'register' : mode;
  authMode.value = effectiveMode;
  resetAuthFormFields();
  currentView.value = 'auth';
  void refreshAuthCaptcha();
}

function switchAuthMode(mode: 'login' | 'register'): void {
  if (authMode.value === mode) return;
  authMode.value = mode;
  authError.value = '';
  authPassword.value = '';
  authConfirmPassword.value = '';
  authCaptchaCode.value = '';
  void refreshAuthCaptcha();
}

function applyHttpAuthSuccess(resp: AuthResponse, successToast: string): void {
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
  sessionStorage.setItem(STORAGE_JWT_KEY, resp.token);
  sessionStorage.setItem(STORAGE_NICKNAME_KEY, resp.nickname);

  if (!wsClient.isOpen()) {
    wsClient.connect(defaultWsUrl);
  } else {
    wsClient.send(CmdId.LOGIN_REQ, { token: resp.token });
  }
  resetAuthFormFields();
  currentView.value = authReturnView.value;
  showToast(successToast);
}

watch(currentView, (next, prev) => {
  if (prev === 'auth' && next !== 'auth') {
    resetAuthFormFields();
  }
});

async function handleAuthSubmit(): Promise<void> {
  if (authSubmitting.value) return;
  authError.value = '';

  const mode = authMode.value;
  const username = authUsername.value.trim();
  const nickname = authNickname.value.trim();
  const password = authPassword.value;
  const confirmPassword = authConfirmPassword.value;
  const captchaCode = authCaptchaCode.value.trim();

  if (mode === 'upgrade' && isInPlayingMatch.value) {
    authError.value = '对局进行中暂不支持升级正式账号';
    return;
  }

  if (mode === 'login') {
    if (!username) {
      authError.value = '请输入用户名';
      return;
    }
    if (!password) {
      authError.value = '请输入密码';
      return;
    }
  } else {
    if (!isValidRegistrationUsername(username)) {
      authError.value = `用户名需为 ${MIN_USERNAME_LEN}~${MAX_USERNAME_LEN} 位字母、数字、下划线或连字符，以字母开头，不可用 _/- 结尾或连续重复`;
      return;
    }
    if (nickname) {
      const nickLen = Array.from(nickname).length;
      if (nickLen < MIN_RENAME_RUNES || nickLen > MAX_RENAME_RUNES) {
        authError.value = `昵称长度需在 ${MIN_RENAME_RUNES}~${MAX_RENAME_RUNES} 个字符之间`;
        return;
      }
    }
    const passErr = validateRegistrationPassword(password, username);
    if (passErr) {
      authError.value = passErr;
      return;
    }
    if (password !== confirmPassword) {
      authError.value = '两次输入的密码不一致';
      return;
    }
  }

  if (!authCaptchaId.value) {
    authError.value = '验证码尚未就绪，正在刷新…';
    void refreshAuthCaptcha();
    return;
  }
  if (captchaCode.length !== CAPTCHA_CODE_LEN) {
    authError.value = `请输入 ${CAPTCHA_CODE_LEN} 位图形验证码`;
    return;
  }

  authSubmitting.value = true;
  try {
    if (mode === 'login') {
      const resp = await loginAccount({
        username,
        password,
        captcha_id: authCaptchaId.value,
        captcha_code: captchaCode,
      });
      applyHttpAuthSuccess(resp, `欢迎回来，${resp.nickname}`);
    } else if (mode === 'register') {
      const resp = await registerAccount({
        username,
        nickname: nickname || undefined,
        password,
        captcha_id: authCaptchaId.value,
        captcha_code: captchaCode,
      });
      applyHttpAuthSuccess(resp, '注册成功，欢迎来到象棋竞技场');
    } else {
      if (!myToken.value) {
        authError.value = '游客登录凭证无效，请先重新以游客身份进入';
        void refreshAuthCaptcha();
        return;
      }
      const resp = await upgradeGuestAccount(myToken.value, {
        username,
        nickname: nickname || undefined,
        password,
        captcha_id: authCaptchaId.value,
        captcha_code: captchaCode,
      });
      applyHttpAuthSuccess(resp, '正式账号注册成功，战绩与积分已保留');
    }
  } catch (err) {
    if (err instanceof AuthApiError) {
      authError.value = err.message;
    } else if (err instanceof Error && err.message) {
      authError.value = err.message;
    } else {
      authError.value = '网络异常，请稍后重试';
    }
    void refreshAuthCaptcha();
  } finally {
    authSubmitting.value = false;
  }
}

async function handleQuickGuestExperience(): Promise<void> {
  closeAccountPopover();
  if (loggedIn.value && isGuest.value) {
    currentView.value = authReturnView.value;
    showToast(`当前已是游客身份（${myNickname.value}）`);
    return;
  }
  if (loggedIn.value && !isGuest.value) {
    handleLogout();
  }
  const ok = await ensureAuthenticatedSession();
  if (ok) {
    currentView.value = authReturnView.value;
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
  savedReplays.value = [];
  shopItems.value = [];
  aiPieceSkinId.value = 0;
  mySkins.value = {
    board_skin_id: DEFAULT_BOARD_SKIN_ID,
    piece_skin_id: DEFAULT_PIECE_SKIN_ID,
  };
  resetBoardAndMatchState();
  closeAccountPopover();
  sessionStorage.removeItem(STORAGE_JWT_KEY);
  sessionStorage.removeItem(STORAGE_NICKNAME_KEY);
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
    sessionStorage.removeItem(STORAGE_JWT_KEY);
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
  const parsed = parseHashToRoute(window.location.hash);
  isHandlingPopState = true;
  try {
    if (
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
  syncHistoryRoute(true);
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
  clearPveReadyTimer();
  pveReadyStage.value = 'none';
  chatPopoverOpen.value = false;
  emojiPickerOpen.value = false;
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
  if (!wsClient.isOpen()) {
    wsClient.connect(defaultWsUrl);
  } else if (myToken.value) {
    wsClient.send(CmdId.LOGIN_REQ, { token: myToken.value });
  } else if (
    myNickname.value &&
    myNickname.value.startsWith(GUEST_NICKNAME_PREFIX)
  ) {
    wsClient.send(CmdId.LOGIN_REQ, {
      nickname: myNickname.value,
      is_guest: true,
    });
  } else {
    openAuthView('login');
  }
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
  soundEngine.playMove();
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
    if (isPvERoom.value) {
      leaveRoomConfirmOpen.value = true;
      return;
    }
    showToast('在线对战进行中，请先认输或等待对局结束');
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

function getChatSenderAvatar(msg: ChatBroadcast): string {
  const snap = snapshot.value;
  if (snap) {
    if (msg.sender_uid === snap.red_player.uid) {
      const custom = getCustomAvatarUrl(
        snap.red_player.avatar_id || pvpLobbyState.value?.red_avatar || '',
      );
      if (custom) return custom;
    } else if (msg.sender_uid === snap.black_player.uid) {
      const custom = getCustomAvatarUrl(
        snap.black_player.avatar_id || pvpLobbyState.value?.black_avatar || '',
      );
      if (custom) return custom;
    }
  }
  return getIdenticonDataUrl(msg.sender_uid || msg.sender_nickname);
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

function isBotChatSender(msg: ChatBroadcast): boolean {
  return (
    msg.sender_uid < 0 || (isPvERoom.value && msg.sender_uid !== myUid.value)
  );
}

function triggerAvatarUpload(): void {
  if (!loggedIn.value || isUpdatingProfile.value) return;
  if (isGuest.value) {
    showToast('游客账号不支持修改昵称和头像，请先注册正式账号');
    return;
  }
  isPickingAvatarFile.value = true;
  clearAccountHoverTimer();
  window.addEventListener(
    'focus',
    () => {
      window.setTimeout(() => {
        isPickingAvatarFile.value = false;
      }, 300);
    },
    { once: true },
  );
  avatarFileInputRef.value?.click();
}

function encodeCroppedAvatar(canvas: HTMLCanvasElement): string | null {
  const qualities = [0.82, 0.68, 0.55];
  for (const q of qualities) {
    let url = canvas.toDataURL('image/webp', q);
    if (!url.startsWith('data:image/webp;base64,')) {
      url = canvas.toDataURL('image/jpeg', q);
    }
    if (url.length <= MAX_AVATAR_DATA_URL_BYTES) {
      return url;
    }
  }
  const fallbackJpeg = canvas.toDataURL('image/jpeg', 0.45);
  return fallbackJpeg.length <= MAX_AVATAR_DATA_URL_BYTES ? fallbackJpeg : null;
}

function handleAvatarFileChange(ev: Event): void {
  isPickingAvatarFile.value = false;
  const input = ev.target as HTMLInputElement | null;
  const file = input?.files?.[0];
  if (input) {
    input.value = '';
  }
  if (!file || !loggedIn.value || isUpdatingProfile.value) return;

  const allowedTypes = new Set(['image/png', 'image/jpeg', 'image/webp']);
  if (!allowedTypes.has(file.type)) {
    showToast('仅支持 PNG、JPG、WebP 格式图片');
    return;
  }
  if (file.size > MAX_AVATAR_UPLOAD_BYTES) {
    showToast('头像图片大小不能超过 2MB');
    return;
  }

  const objectUrl = URL.createObjectURL(file);
  const img = new Image();
  img.onload = () => {
    URL.revokeObjectURL(objectUrl);
    try {
      const w = img.naturalWidth || img.width;
      const h = img.naturalHeight || img.height;
      if (w <= 0 || h <= 0) {
        showToast('图片尺寸无效，请重新选择');
        return;
      }
      const side = Math.min(w, h);
      const sx = Math.floor((w - side) / 2);
      const sy = Math.floor((h - side) / 2);
      const canvas = document.createElement('canvas');
      canvas.width = AVATAR_CROP_SIZE;
      canvas.height = AVATAR_CROP_SIZE;
      const ctx = canvas.getContext('2d');
      if (!ctx) {
        showToast('浏览器不支持图片裁剪');
        return;
      }
      ctx.imageSmoothingEnabled = true;
      ctx.imageSmoothingQuality = 'high';
      ctx.drawImage(
        img,
        sx,
        sy,
        side,
        side,
        0,
        0,
        AVATAR_CROP_SIZE,
        AVATAR_CROP_SIZE,
      );
      const dataUrl = encodeCroppedAvatar(canvas);
      if (!dataUrl) {
        showToast('压缩后图片仍然过大，请换一张图片');
        return;
      }
      isUpdatingProfile.value = true;
      wsClient.send(CmdId.UPDATE_PROFILE_REQ, { avatar_id: dataUrl });
    } catch {
      showToast('处理头像图片失败，请重试');
    }
  };
  img.onerror = () => {
    URL.revokeObjectURL(objectUrl);
    showToast('无法读取所选图片，请重新选择');
  };
  img.src = objectUrl;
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

async function enterReplay(replay: SavedReplay): Promise<void> {
  if (isInPlayingMatch.value) {
    showToast('对局进行中，请先结束当前对局再复盘');
    return;
  }
  const assetsOk = await ensureAssetsPreloaded(undefined, () =>
    enterReplay(replay),
  );
  if (unmounted || !assetsOk) return;
  if (isInPlayingMatch.value) {
    showToast('对局进行中，请先结束当前对局再复盘');
    return;
  }
  const activeRoomId =
    snapshot.value?.room_id || pvpLobbyState.value?.room_id || '';
  if (activeRoomId && wsClient.isOpen()) {
    wsClient.send(CmdId.LEAVE_ROOM_REQ, { room_id: activeRoomId });
  }
  if (activeRoomId || snapshot.value || pvpLobbyState.value) {
    resetBoardAndMatchState();
  }
  clearPveReadyTimer();
  pveReadyStage.value = 'none';
  stopBatchAnalysis();
  showAiSkinPicker.value = false;
  activeReplay.value = {
    ...replay,
    analysis: { ...(replay.analysis || {}) },
  };
  replayStepIndex.value = 0;
  enterGameLobby();
  renderer?.cancelAnimations();
  redrawBoard();
}

function clearReplayState(): void {
  if (!activeReplay.value) return;
  stopBatchAnalysis();
  activeReplay.value = null;
  replayStepIndex.value = 0;
  renderer?.cancelAnimations();
}

function exitReplay(): void {
  if (!activeReplay.value) return;
  clearReplayState();
  redrawBoard();
  if (!hasActiveRoom.value && !snapshot.value && currentView.value === 'game') {
    goJieqiLobby();
  }
}

function setReplayStep(step: number, animate = true): void {
  if (!activeReplay.value) return;
  const frames = activeReplay.value.frames;
  const maxStep = Math.max(0, frames.length - 1);
  const prevStep = replayStepIndex.value;
  const nextStep = Math.max(0, Math.min(step, maxStep));
  if (nextStep === prevStep) return;

  const delta = nextStep - prevStep;
  const prevFrame = frames[prevStep];
  const nextFrame = frames[nextStep];
  replayStepIndex.value = nextStep;

  if (animate && renderer && prevFrame && nextFrame && delta === 1 && nextFrame.move) {
    const move = nextFrame.move;
    const movedPiece = nextFrame.pieces.find(
      (p) => p.row === move.to.row && p.col === move.to.col,
    );
    const prevPieceAtFrom = prevFrame.pieces.find(
      (p) => p.row === move.from.row && p.col === move.from.col,
    );
    const capturedPiece =
      prevFrame.pieces.find(
        (p) => p.row === move.to.row && p.col === move.to.col,
      ) ?? null;
    if (movedPiece) {
      const revealed = Boolean(
        nextFrame.revealed ??
          (prevPieceAtFrom?.is_hidden && !movedPiece.is_hidden),
      );
      const captured = Boolean(nextFrame.captured ?? capturedPiece !== null);
      if (captured) {
        soundEngine.playCapture();
      } else if (revealed) {
        soundEngine.playFlip();
      } else {
        soundEngine.playMove();
      }
      renderer.cancelAnimations();
      renderer.animateMove({
        from: move.from,
        to: move.to,
        side: movedPiece.side,
        finalType: movedPiece.type,
        revealed,
        finalIsHidden: movedPiece.is_hidden,
        captured,
        capturedPiece,
      });
    } else {
      soundEngine.playMove();
      renderer.cancelAnimations();
    }
  } else if (
    animate &&
    renderer &&
    prevFrame &&
    nextFrame &&
    delta === -1 &&
    prevFrame.move
  ) {
    soundEngine.playMove();
    const undoneMove = prevFrame.move;
    const pieceBeforeUndo = prevFrame.pieces.find(
      (p) => p.row === undoneMove.to.row && p.col === undoneMove.to.col,
    );
    const pieceAfterUndo = nextFrame.pieces.find(
      (p) => p.row === undoneMove.from.row && p.col === undoneMove.from.col,
    );
    const revivedPiece = nextFrame.pieces.find(
      (p) => p.row === undoneMove.to.row && p.col === undoneMove.to.col,
    );
    const undoMoves: UndoMoveItem[] = [];
    const undoRevived: UndoReviveItem[] = [];
    if (pieceBeforeUndo && pieceAfterUndo) {
      undoMoves.push({
        from: undoneMove.to,
        to: undoneMove.from,
        side: pieceAfterUndo.side,
        beforeType: pieceBeforeUndo.type,
        beforeIsHidden: pieceBeforeUndo.is_hidden,
        afterType: pieceAfterUndo.type,
        afterIsHidden: pieceAfterUndo.is_hidden,
        rehide: !pieceBeforeUndo.is_hidden && pieceAfterUndo.is_hidden,
      });
    }
    if (revivedPiece) {
      undoRevived.push({ piece: { ...revivedPiece } });
    }
    if (undoMoves.length > 0 || undoRevived.length > 0) {
      renderer.animateUndo({ moves: undoMoves, revived: undoRevived });
    } else {
      renderer.cancelAnimations();
    }
  } else {
    renderer?.cancelAnimations();
  }

  redrawBoard();
}

function triggerReplayImport(): void {
  replayFileInputRef.value?.click();
}

async function handleReplayFileChange(ev: Event): Promise<void> {
  const input = ev.target as HTMLInputElement | null;
  const file = input?.files?.[0];
  if (input) {
    input.value = '';
  }
  if (!file) return;
  if (file.size > MAX_REPLAY_IMPORT_BYTES) {
    showToast('棋谱文件过大（最大支持 2MB）');
    return;
  }
  if (isInPlayingMatch.value) {
    showToast('对局进行中，请先结束当前对局再导入复盘');
    return;
  }
  try {
    const rawText = await file.text();
    if (unmounted) return;
    if (isInPlayingMatch.value) {
      showToast('对局进行中，请先结束当前对局再导入复盘');
      return;
    }
    const result = parseImportedReplayJson(rawText, myUid.value, file.name);
    if (!result.ok) {
      showToast(result.error);
      return;
    }
    if (myUid.value > 0) {
      savedReplays.value = saveUserReplay(result.replay);
    }
    await enterReplay(result.replay);
    if (!unmounted && activeReplay.value?.id === result.replay.id) {
      showToast('棋谱导入成功');
    }
  } catch {
    if (!unmounted) {
      showToast('读取棋谱文件失败，请重试');
    }
  }
}

function handleDeleteReplay(replayId: string): void {
  if (myUid.value <= 0) return;
  if (activeReplay.value?.id === replayId) {
    exitReplay();
  }
  savedReplays.value = deleteUserReplay(myUid.value, replayId);
  showToast('已删除该条复盘记录');
}

function requestStepAnalysis(
  replay: SavedReplay,
  stepIdx: number,
): Promise<StepAnalysis | null> {
  const frame = replay.frames[stepIdx];
  if (!frame || !wsClient.isOpen() || !loggedIn.value) {
    return Promise.resolve(null);
  }
  const requestId = `ana-${replay.id}-${stepIdx}-${Date.now()}`;
  return new Promise((resolve) => {
    let settled = false;
    const finish = (res: StepAnalysis | null): void => {
      if (settled) return;
      settled = true;
      window.clearTimeout(timer);
      if (pendingAnalyzeWaiter?.requestId === requestId) {
        pendingAnalyzeWaiter = null;
      }
      isAnalyzingStep.value = false;
      resolve(res);
    };
    const timer = window.setTimeout(() => finish(null), 6_000);
    pendingAnalyzeWaiter = { requestId, resolve: finish };
    isAnalyzingStep.value = true;
    wsClient.send(CmdId.ANALYZE_REQ, {
      request_id: requestId,
      mode: GameMode.JIEQI,
      current_turn: frame.turn,
      pieces: frame.pieces,
    });
  });
}

async function analyzeWholeReplay(): Promise<void> {
  if (!activeReplay.value || isBatchAnalyzing.value) return;
  if (!ensureLoggedIn()) return;
  const replay = activeReplay.value;
  const totalStepsToAnalyze = Math.max(0, replay.frames.length - 1);
  if (totalStepsToAnalyze === 0) {
    showToast('暂无可分析的走法');
    return;
  }
  isBatchAnalyzing.value = true;
  batchAnalyzeCancelled = false;
  const attemptedFailed = new Set<number>();
  let pausedByDisconnect = false;

  const pickNextStepIndex = (): number | null => {
    const curReplay = activeReplay.value;
    if (!curReplay || curReplay.id !== replay.id) return null;
    const analysisMap = curReplay.analysis ?? {};
    // Prioritize the ply currently viewed by the user so they get instant feedback while browsing.
    const viewedIdx = replayStepIndex.value;
    if (
      viewedIdx >= 0 &&
      viewedIdx < totalStepsToAnalyze &&
      !analysisMap[viewedIdx] &&
      !attemptedFailed.has(viewedIdx)
    ) {
      return viewedIdx;
    }
    for (let idx = 0; idx < totalStepsToAnalyze; idx++) {
      if (!analysisMap[idx] && !attemptedFailed.has(idx)) {
        return idx;
      }
    }
    return null;
  };

  try {
    while (!batchAnalyzeCancelled && !unmounted) {
      if (!wsClient.isOpen() || !loggedIn.value) {
        pausedByDisconnect = true;
        break;
      }
      const nextIdx = pickNextStepIndex();
      if (nextIdx === null || !activeReplay.value || activeReplay.value.id !== replay.id) {
        break;
      }
      analyzingStepIndex.value = nextIdx;
      const res = await requestStepAnalysis(activeReplay.value, nextIdx);
      if (
        batchAnalyzeCancelled ||
        unmounted ||
        !activeReplay.value ||
        activeReplay.value.id !== replay.id
      ) {
        break;
      }
      if (!res && (!wsClient.isOpen() || !loggedIn.value)) {
        pausedByDisconnect = true;
        break;
      }
      if (res) {
        activeReplay.value = {
          ...activeReplay.value,
          analysis: {
            ...(activeReplay.value.analysis || {}),
            [nextIdx]: res,
          },
        };
        savedReplays.value = updateReplayStepAnalysis(
          myUid.value,
          replay.id,
          nextIdx,
          res,
        );
        if (replayStepIndex.value === nextIdx) {
          redrawBoard();
        }
      } else {
        attemptedFailed.add(nextIdx);
      }
    }
    if (!batchAnalyzeCancelled && !unmounted && activeReplay.value?.id === replay.id) {
      if (pausedByDisconnect) {
        showToast('连接已断开，分析已暂停');
      } else if (attemptedFailed.size > 0) {
        showToast('部分局面分析失败，可点击继续分析重试');
      } else {
        showToast('整局 AI 逐手分析完成');
      }
    }
  } finally {
    isBatchAnalyzing.value = false;
    analyzingStepIndex.value = null;
  }
}

function stopBatchAnalysis(): void {
  const hadInflight = isBatchAnalyzing.value || isAnalyzingStep.value || pendingAnalyzeWaiter !== null;
  const inflightReqId = pendingAnalyzeWaiter?.requestId ?? '';
  batchAnalyzeCancelled = true;
  isBatchAnalyzing.value = false;
  isAnalyzingStep.value = false;
  analyzingStepIndex.value = null;
  if (pendingAnalyzeWaiter) {
    const waiter = pendingAnalyzeWaiter;
    pendingAnalyzeWaiter = null;
    waiter.resolve(null);
  }
  if (hadInflight && wsClient.isOpen() && loggedIn.value) {
    wsClient.send(CmdId.ANALYZE_CANCEL_REQ, {
      request_id: inflightReqId,
    });
  }
}

function replayResultLabel(r: SavedReplay): string {
  if (r.winner === Side.NONE) return '和棋';
  return r.winner === r.mySide ? '胜' : '负';
}

function replayDifficultyLabel(diff?: AiDifficultyValue): string {
  if (diff === AiDifficulty.EASY) return '入门';
  if (diff === AiDifficulty.MASTER) return '大师';
  if (diff === AiDifficulty.MEDIUM) return '进阶';
  return '排位';
}

function formatReplayDate(tsMs: number): string {
  const d = new Date(tsMs);
  const mm = String(d.getMonth() + 1).padStart(2, '0');
  const dd = String(d.getDate()).padStart(2, '0');
  const hh = String(d.getHours()).padStart(2, '0');
  const mi = String(d.getMinutes()).padStart(2, '0');
  return `${mm}-${dd} ${hh}:${mi}`;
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

watch(isInPlayingMatch, (playing, wasPlaying) => {
  if (wasPlaying && !playing && updateAvailable.value) {
    // Match just ended: re-surface the update banner as ready to apply.
    updateBannerDismissed.value = false;
  }
});

watch(isBattleView, (inBattle) => {
  if (inBattle) {
    void startBattleWallpaperWindow();
  } else {
    stopBattleWallpaperWindow();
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

  if (activeWallpaper.value) {
    if (activeWallpaper.value.fullUrl) {
      void applyWallpaper(activeWallpaper.value, false);
    } else {
      displayedWallpaper.value = activeWallpaper.value;
    }
  }
  if (isBattleView.value) {
    void startBattleWallpaperWindow();
  }

  const savedToken = sessionStorage.getItem(STORAGE_JWT_KEY) || '';
  const savedNick = sessionStorage.getItem(STORAGE_NICKNAME_KEY) || '';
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
  document.addEventListener('fullscreenchange', handleFullscreenChange);
  document.addEventListener('pointerdown', handleDocumentPointerDown);
  document.addEventListener('visibilitychange', handleVisibilityChange);
  window.addEventListener('keydown', handleWindowKeyDown);
  window.addEventListener('popstate', handlePopState);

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
      return;
    }
    if (snapshot.value.current_turn === Side.RED) {
      if (redStepLeftMs.value <= 0 || redTotalLeftMs.value <= 0) {
        lastCountdownTickKey = '';
        return;
      }
      redStepLeftMs.value = Math.max(0, redStepLeftMs.value - elapsedMs);
      redTotalLeftMs.value = Math.max(0, redTotalLeftMs.value - elapsedMs);
    } else if (snapshot.value.current_turn === Side.BLACK) {
      if (blackStepLeftMs.value <= 0 || blackTotalLeftMs.value <= 0) {
        lastCountdownTickKey = '';
        return;
      }
      blackStepLeftMs.value = Math.max(0, blackStepLeftMs.value - elapsedMs);
      blackTotalLeftMs.value = Math.max(0, blackTotalLeftMs.value - elapsedMs);
    }
    triggerLowTimeCountdownTick();
  }, CLOCK_POLL_MS);
});

onBeforeUnmount(() => {
  unmounted = true;
  clearAccountHoverTimer();
  clearPreloadOverlayTimer();
  clearPveReadyTimer();
  clearWallpaperFadeTimer();
  clearReloadAfterLeaveTimer();
  stopBattleWallpaperWindow();
  activeDecodedWallpaperImg = null;
  if (wallpaperFetchController) {
    wallpaperFetchController.abort();
    wallpaperFetchController = null;
  }
  if (wallpaperAppendController) {
    wallpaperAppendController.abort();
    wallpaperAppendController = null;
  }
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
    <header
      v-if="!isFullscreen"
      class="nav-bar"
      :class="{ 'is-battle-nav': currentView === 'game' }"
    >
      <div class="nav-left">
        <button
          class="brand brand-btn"
          type="button"
          title="返回首页"
          @click="goHome"
        >
          Xiangqi Arena
        </button>

        <nav class="mode-nav" aria-label="玩法导航">
          <button
            class="nav-btn"
            :class="{ active: currentView === 'xiangqi' }"
            type="button"
            @click="goXiangqiLobby"
          >
            象棋
          </button>
          <button
            class="nav-btn"
            :class="{ active: currentView === 'jieqi' || currentView === 'game' }"
            type="button"
            @click="goJieqiLobby"
          >
            揭棋
          </button>
          <button
            class="nav-btn"
            :class="{ active: currentView === 'banqi' }"
            type="button"
            @click="goBanqiLobby"
          >
            翻翻棋
          </button>
        </nav>
      </div>

      <div class="nav-right">
        <button
          v-if="isMatching"
          class="nav-btn active"
          type="button"
          @click="handleCancelMatch"
        >
          取消匹配 {{ matchElapsedSec }}s
        </button>
        <span v-if="isMatching" class="nav-hint">
          预计 {{ matchEstimatedSec }}s
        </span>

        <!-- Circular user avatar + hover-zoom popover card (to the left of theme toggle) -->
        <div
          ref="accountWrapRef"
          class="nav-account-wrap"
          :class="{ open: accountPopoverOpen }"
          @mouseenter="handleAccountMouseEnter"
          @mouseleave="handleAccountMouseLeave"
        >
          <button
            class="nav-avatar-btn"
            type="button"
            :class="{
              open: accountPopoverOpen,
              'is-guest': !loggedIn,
              'has-img': loggedIn,
            }"
            :title="loggedIn ? myNickname : '登录账号'"
            :aria-label="loggedIn ? `个人账号：${myNickname}` : '登录账号'"
            :aria-expanded="accountPopoverOpen"
            @click="handleAccountAvatarClick"
          >
            <img
              v-if="loggedIn"
              :src="myAvatarSrc"
              :alt="myNickname"
              class="nav-avatar-img"
            />
            <span v-else class="nav-avatar-guest">登录</span>
          </button>

          <input
            ref="avatarFileInputRef"
            type="file"
            accept="image/png,image/jpeg,image/webp"
            class="sr-only-input"
            @change="handleAvatarFileChange"
          />

          <Transition name="account-pop">
            <div
              v-if="accountPopoverOpen"
              class="account-popover"
              role="dialog"
              aria-label="个人账号卡片"
            >
              <template v-if="loggedIn">
                <div class="account-header">
                  <div class="account-nickname">
                    <span>{{ myNickname }}</span>
                    <span v-if="isGuest" class="account-guest-badge">游客</span>
                  </div>
                  <div v-if="!isGuest && myUsername" class="account-username">
                    @{{ myUsername }}
                  </div>
                  <div class="account-meta-line">
                    <span>棋力：<strong>{{ myElo }}</strong></span>
                    <span class="meta-sep">·</span>
                    <span>积分：<strong>{{ myPoints }}</strong></span>
                  </div>
                </div>

                <div class="account-menu">
                  <button
                    class="account-menu-row"
                    type="button"
                    :class="{ expanded: accountSubPanel === 'ai-stats' }"
                    @click="toggleAccountSubPanel('ai-stats')"
                  >
                    <span class="account-menu-left">
                      <svg
                        viewBox="0 0 24 24"
                        fill="none"
                        stroke="currentColor"
                        stroke-width="1.7"
                        stroke-linecap="round"
                        stroke-linejoin="round"
                      >
                        <rect x="4" y="6" width="16" height="12" rx="3" />
                        <line x1="12" y1="2" x2="12" y2="6" />
                        <circle cx="9.5" cy="12" r="1.2" />
                        <circle cx="14.5" cy="12" r="1.2" />
                      </svg>
                      <span>AI 战绩</span>
                    </span>
                    <span class="account-menu-chevron" aria-hidden="true">›</span>
                  </button>

                  <div
                    v-if="accountSubPanel === 'ai-stats'"
                    class="account-sub-panel"
                  >
                    <div class="account-stats-grid">
                      <div class="account-stats-cell">
                        <strong>{{ aiTotalStats.wins }}</strong>
                        <span>总胜</span>
                      </div>
                      <div class="account-stats-cell">
                        <strong>{{ aiTotalStats.losses }}</strong>
                        <span>总负</span>
                      </div>
                      <div class="account-stats-cell">
                        <strong>{{ aiTotalStats.draws }}</strong>
                        <span>总和</span>
                      </div>
                    </div>
                    <div class="account-stats-tiers">
                      <div class="account-tier-row">
                        <span class="account-tier-name">入门</span>
                        <span class="account-tier-val">
                          {{ myPvEStats.easy.wins }} 胜 · {{ myPvEStats.easy.losses }} 负 · {{ myPvEStats.easy.draws }} 和
                        </span>
                      </div>
                      <div class="account-tier-row">
                        <span class="account-tier-name">进阶</span>
                        <span class="account-tier-val">
                          {{ myPvEStats.medium.wins }} 胜 · {{ myPvEStats.medium.losses }} 负 · {{ myPvEStats.medium.draws }} 和
                        </span>
                      </div>
                      <div class="account-tier-row">
                        <span class="account-tier-name">大师</span>
                        <span class="account-tier-val">
                          {{ myPvEStats.master.wins }} 胜 · {{ myPvEStats.master.losses }} 负 · {{ myPvEStats.master.draws }} 和
                        </span>
                      </div>
                    </div>
                  </div>

                  <button
                    class="account-menu-row"
                    type="button"
                    :class="{ expanded: accountSubPanel === 'pvp-stats' }"
                    @click="toggleAccountSubPanel('pvp-stats')"
                  >
                    <span class="account-menu-left">
                      <svg
                        viewBox="0 0 24 24"
                        fill="none"
                        stroke="currentColor"
                        stroke-width="1.7"
                        stroke-linecap="round"
                        stroke-linejoin="round"
                      >
                        <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
                        <circle cx="9" cy="7" r="4" />
                        <path d="M22 21v-2a4 4 0 0 0-3-3.87" />
                        <path d="M16 3.13a4 4 0 0 1 0 7.75" />
                      </svg>
                      <span>对战战绩</span>
                    </span>
                    <span class="account-menu-chevron" aria-hidden="true">›</span>
                  </button>

                  <div
                    v-if="accountSubPanel === 'pvp-stats'"
                    class="account-sub-panel"
                  >
                    <div class="account-stats-grid four-col">
                      <div class="account-stats-cell">
                        <strong>{{ myPvPStats.wins }}</strong>
                        <span>胜</span>
                      </div>
                      <div class="account-stats-cell">
                        <strong>{{ myPvPStats.losses }}</strong>
                        <span>负</span>
                      </div>
                      <div class="account-stats-cell">
                        <strong>{{ myPvPStats.draws }}</strong>
                        <span>和</span>
                      </div>
                      <div class="account-stats-cell">
                        <strong>{{ pvpWinRate }}</strong>
                        <span>胜率</span>
                      </div>
                    </div>
                  </div>

                  <template v-if="isGuest">
                    <button
                      class="account-menu-row account-upgrade-cta"
                      type="button"
                      @click="openAuthView('upgrade')"
                    >
                      <span class="account-menu-left">
                        <svg
                          viewBox="0 0 24 24"
                          fill="none"
                          stroke="currentColor"
                          stroke-width="1.7"
                          stroke-linecap="round"
                          stroke-linejoin="round"
                        >
                          <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
                          <circle cx="9" cy="7" r="4" />
                          <line x1="19" y1="8" x2="19" y2="14" />
                          <line x1="22" y1="11" x2="16" y2="11" />
                        </svg>
                        <span>注册正式账号（保留战绩与积分）</span>
                      </span>
                      <span class="account-menu-chevron" aria-hidden="true">›</span>
                    </button>
                  </template>

                  <template v-else>
                    <button
                      class="account-menu-row"
                      type="button"
                      :disabled="isUpdatingProfile"
                      @click="triggerAvatarUpload"
                    >
                      <span class="account-menu-left">
                        <svg
                          viewBox="0 0 24 24"
                          fill="none"
                          stroke="currentColor"
                          stroke-width="1.7"
                          stroke-linecap="round"
                          stroke-linejoin="round"
                        >
                          <rect x="3" y="3" width="18" height="18" rx="3" />
                          <circle cx="8.5" cy="8.5" r="1.5" />
                          <path d="M21 15l-5-5L5 21" />
                        </svg>
                        <span>修改头像</span>
                      </span>
                      <span class="account-menu-chevron" aria-hidden="true">›</span>
                    </button>

                    <button
                      class="account-menu-row"
                      type="button"
                      :class="{ expanded: accountSubPanel === 'rename' }"
                      @click="toggleAccountSubPanel('rename')"
                    >
                      <span class="account-menu-left">
                        <svg
                          viewBox="0 0 24 24"
                          fill="none"
                          stroke="currentColor"
                          stroke-width="1.7"
                          stroke-linecap="round"
                          stroke-linejoin="round"
                        >
                          <path d="M12 20h9" />
                          <path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z" />
                        </svg>
                        <span>修改昵称</span>
                      </span>
                      <span class="account-menu-right">
                        <span class="account-menu-hint">
                          {{
                            isInPlayingMatch
                              ? '对局中不可改'
                              : `剩余 ${remainingRenames} 次`
                          }}
                        </span>
                        <span class="account-menu-chevron" aria-hidden="true">›</span>
                      </span>
                    </button>

                    <div
                      v-if="accountSubPanel === 'rename'"
                      class="account-sub-panel"
                    >
                      <div class="rename-row">
                        <input
                          v-model="renameInput"
                          class="field-input"
                          maxlength="32"
                          placeholder="2~16 个字符"
                          :disabled="isUpdatingProfile"
                          @keyup.enter="handleRename"
                        />
                        <button
                          class="ghost-btn"
                          type="button"
                          :disabled="isUpdatingProfile"
                          @click="handleRename"
                        >
                          保存
                        </button>
                      </div>
                      <p class="account-rename-info">
                        剩余改名次数：{{ remainingRenames }} 次
                      </p>
                      <p v-if="isInPlayingMatch" class="account-rename-lock">
                        对局进行中暂不可改名
                      </p>
                    </div>
                  </template>

                  <div class="account-menu-divider" />

                  <button
                    class="account-menu-row"
                    type="button"
                    @click="openAuthView('login')"
                  >
                    <span class="account-menu-left">
                      <svg
                        viewBox="0 0 24 24"
                        fill="none"
                        stroke="currentColor"
                        stroke-width="1.7"
                        stroke-linecap="round"
                        stroke-linejoin="round"
                      >
                        <path d="M16 3h5v5" />
                        <path d="M4 20 21 3" />
                        <path d="M21 16v5h-5" />
                        <path d="M15 15l6 6" />
                        <path d="M4 4l5 5" />
                      </svg>
                      <span>切换账号</span>
                    </span>
                    <span class="account-menu-chevron" aria-hidden="true">›</span>
                  </button>

                  <button
                    class="account-menu-row"
                    type="button"
                    @click="handleLogout"
                  >
                    <span class="account-menu-left">
                      <svg
                        viewBox="0 0 24 24"
                        fill="none"
                        stroke="currentColor"
                        stroke-width="1.7"
                        stroke-linecap="round"
                        stroke-linejoin="round"
                      >
                        <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
                        <polyline points="16 17 21 12 16 7" />
                        <line x1="21" y1="12" x2="9" y2="12" />
                      </svg>
                      <span>退出登录</span>
                    </span>
                    <span class="account-menu-chevron" aria-hidden="true">›</span>
                  </button>
                </div>
              </template>

              <template v-else>
                <div class="account-header">
                  <div class="account-nickname">棋友未登录</div>
                  <div class="account-guest-sub">登录后同步棋力、战绩与自定义头像</div>
                </div>
                <div class="account-guest-form">
                  <button
                    class="solid-btn"
                    type="button"
                    @click="openAuthView('login')"
                  >
                    登录 / 注册
                  </button>
                  <button
                    class="ghost-btn"
                    type="button"
                    @click="handleQuickGuestExperience"
                  >
                    以游客身份快速体验
                  </button>
                </div>
              </template>
            </div>
          </Transition>
        </div>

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

    <!-- Multi-tab takeover gentle banner -->
    <div v-if="tabTakenOver && !isFullscreen" class="notice-bar">
      <span>当前账号已在另一个标签页中接管</span>
      <button class="notice-action" type="button" @click="handleReconnectFromTakeover">
        重新连接
      </button>
    </div>

    <!-- Gentle banner only when actually disconnected or kicked -->
    <div v-else-if="showConnectionBanner && !isFullscreen" class="notice-bar">
      <span>{{ connNotice }}</span>
      <button
        v-if="connStatus === 'kicked'"
        class="notice-action"
        @click="openAuthView('login')"
      >
        重新登录
      </button>
    </div>

    <div v-if="toastText" class="toast-pill">{{ toastText }}</div>

    <!-- Standalone Login / Register / Guest-Upgrade page -->
    <section
      v-if="currentView === 'auth' && !isFullscreen"
      class="auth-stage"
      @click.self="activeDrawer = null"
    >
      <div class="home-aurora-ribs" aria-hidden="true" />
      <div class="auth-card">
        <div v-if="authMode === 'upgrade'" class="auth-upgrade-banner">
          <div class="auth-upgrade-banner-title">
            当前游客：<strong>{{ myNickname }}</strong>
            <button
              class="auth-inline-link"
              type="button"
              @click="switchAuthMode('login')"
            >
              已有账号？去登录
            </button>
          </div>
        </div>

        <div v-else class="auth-mode-tabs" role="tablist">
          <button
            class="auth-mode-tab"
            type="button"
            role="tab"
            :aria-selected="authMode === 'login'"
            :class="{ active: authMode === 'login' }"
            @click="switchAuthMode('login')"
          >
            登录
          </button>
          <button
            class="auth-mode-tab"
            type="button"
            role="tab"
            :aria-selected="authMode === 'register'"
            :class="{ active: authMode === 'register' }"
            @click="switchAuthMode('register')"
          >
            注册
          </button>
        </div>

        <form class="auth-form" @submit.prevent="handleAuthSubmit">
          <div class="auth-field">
            <label class="auth-label" for="auth-username-input">用户名</label>
            <input
              id="auth-username-input"
              v-model="authUsername"
              class="field-input auth-input"
              type="text"
              autocomplete="username"
              :maxlength="MAX_USERNAME_LEN"
              :placeholder="
                authMode === 'login'
                  ? '请输入用户名'
                  : '3~20 位，字母开头，支持数字/_/-'
              "
              :disabled="authSubmitting || (authMode === 'upgrade' && isInPlayingMatch)"
            />
          </div>

          <div v-if="authMode !== 'login'" class="auth-field">
            <label class="auth-label" for="auth-nickname-input">
              昵称 <span class="auth-label-opt">（选填）</span>
            </label>
            <input
              id="auth-nickname-input"
              v-model="authNickname"
              class="field-input auth-input"
              type="text"
              :maxlength="MAX_RENAME_RUNES"
              placeholder="2~16 个字符"
              :disabled="authSubmitting || (authMode === 'upgrade' && isInPlayingMatch)"
            />
          </div>

          <div class="auth-field">
            <label class="auth-label" for="auth-password-input">密码</label>
            <div class="auth-password-wrap">
              <input
                id="auth-password-input"
                v-model="authPassword"
                class="field-input auth-input auth-password-input"
                :type="authShowPassword ? 'text' : 'password'"
                :autocomplete="authMode === 'login' ? 'current-password' : 'new-password'"
                :maxlength="MAX_PASSWORD_LEN"
                :placeholder="
                  authMode === 'login'
                    ? '请输入密码'
                    : '8~64 位，至少含字母/数字/符号中两种'
                "
                :disabled="authSubmitting || (authMode === 'upgrade' && isInPlayingMatch)"
              />
              <button
                class="auth-eye-btn"
                type="button"
                tabindex="-1"
                :aria-label="authShowPassword ? '隐藏密码' : '显示密码'"
                :title="authShowPassword ? '隐藏密码' : '显示密码'"
                @click="authShowPassword = !authShowPassword"
              >
                <svg
                  v-if="authShowPassword"
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.7"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94" />
                  <path d="M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19" />
                  <line x1="1" y1="1" x2="23" y2="23" />
                </svg>
                <svg
                  v-else
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.7"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z" />
                  <circle cx="12" cy="12" r="3" />
                </svg>
              </button>
            </div>
          </div>

          <div v-if="authMode !== 'login'" class="auth-field">
            <label class="auth-label" for="auth-confirm-input">确认密码</label>
            <div class="auth-password-wrap">
              <input
                id="auth-confirm-input"
                v-model="authConfirmPassword"
                class="field-input auth-input auth-password-input"
                :type="authShowConfirmPassword ? 'text' : 'password'"
                autocomplete="new-password"
                :maxlength="MAX_PASSWORD_LEN"
                placeholder="请再次输入密码"
                :disabled="authSubmitting || (authMode === 'upgrade' && isInPlayingMatch)"
              />
              <button
                class="auth-eye-btn"
                type="button"
                tabindex="-1"
                :aria-label="authShowConfirmPassword ? '隐藏确认密码' : '显示确认密码'"
                :title="authShowConfirmPassword ? '隐藏确认密码' : '显示确认密码'"
                @click="authShowConfirmPassword = !authShowConfirmPassword"
              >
                <svg
                  v-if="authShowConfirmPassword"
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.7"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94" />
                  <path d="M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19" />
                  <line x1="1" y1="1" x2="23" y2="23" />
                </svg>
                <svg
                  v-else
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.7"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z" />
                  <circle cx="12" cy="12" r="3" />
                </svg>
              </button>
            </div>
          </div>

          <div class="auth-field">
            <label class="auth-label" for="auth-captcha-input">验证码</label>
            <div class="auth-captcha-row">
              <input
                id="auth-captcha-input"
                v-model="authCaptchaCode"
                class="field-input auth-input auth-captcha-input"
                type="text"
                inputmode="text"
                autocomplete="off"
                :maxlength="CAPTCHA_CODE_LEN"
                placeholder="输入 4 位验证码"
                :disabled="authSubmitting || (authMode === 'upgrade' && isInPlayingMatch)"
              />
              <button
                class="auth-captcha-box"
                type="button"
                title="点击刷新验证码"
                :disabled="authLoadingCaptcha"
                @click="refreshAuthCaptcha"
              >
                <img
                  v-if="authCaptchaImage"
                  :src="authCaptchaImage"
                  alt="图形验证码，点击刷新"
                  class="auth-captcha-img"
                />
                <span v-else class="auth-captcha-loading">
                  {{ authLoadingCaptcha ? '加载中…' : '点击获取' }}
                </span>
              </button>
            </div>
          </div>

          <p
            v-if="authMode === 'upgrade' && isInPlayingMatch"
            class="auth-error-msg"
            role="alert"
          >
            对局进行中暂不支持升级正式账号
          </p>
          <p v-else-if="authError" class="auth-error-msg" role="alert">
            {{ authError }}
          </p>

          <button
            class="solid-btn auth-submit-btn"
            type="submit"
            :disabled="authSubmitting || (authMode === 'upgrade' && isInPlayingMatch)"
          >
            {{
              authSubmitting
                ? '提交中…'
                : authMode === 'upgrade'
                  ? '升级账号'
                  : authMode === 'register'
                    ? '注册'
                    : '登录'
            }}
          </button>
        </form>
      </div>
    </section>

    <!-- Flagship minimalist homepage displaying all 3 game modes -->
    <section
      v-else-if="currentView === 'home' && !isFullscreen"
      class="home-stage"
      @click.self="activeDrawer = null"
    >
      <div class="home-aurora-ribs" aria-hidden="true" />
      <div class="home-flagship">
        <div class="home-center-hero">
          <h1 class="home-flagship-title">Xiangqi Arena</h1>
          <p class="home-flagship-slogan">多棋类在线对弈平台</p>

          <div class="home-modes-grid">
            <!-- 象棋（敬请期待） -->
            <button
              type="button"
              class="home-mode-card is-soon"
              @click="goXiangqiLobby"
            >
              <div class="home-mode-head">
                <span class="home-mode-name">象棋</span>
                <span class="home-mode-badge soon">敬请期待</span>
              </div>
              <p class="home-mode-desc">经典楚河汉界，明子对弈</p>
              <span class="home-mode-action">即将上线</span>
            </button>

            <!-- 揭棋 -->
            <button
              type="button"
              class="home-mode-card is-active"
              @click="goJieqiLobby"
            >
              <div class="home-mode-head">
                <span class="home-mode-name">揭棋</span>
              </div>
              <p class="home-mode-desc">暗子藏锋，落子见真章</p>
              <span class="home-mode-action primary">进入揭棋 ›</span>
            </button>

            <!-- 翻翻棋（敬请期待） -->
            <button
              type="button"
              class="home-mode-card is-soon"
              @click="goBanqiLobby"
            >
              <div class="home-mode-head">
                <span class="home-mode-name">翻翻棋</span>
                <span class="home-mode-badge soon">敬请期待</span>
              </div>
              <p class="home-mode-desc">半盘翻子，轻快节奏对局</p>
              <span class="home-mode-action">即将上线</span>
            </button>
          </div>

          <div class="home-sub-meta">
            <button
              class="home-quick-link"
              type="button"
              :disabled="isPreloadingAssets"
              @click="handleEnterPvEReadyRoom"
            >
              快速揭棋人机对弈 ›
            </button>
          </div>
        </div>

        <footer class="home-bottom-strip">
          <div class="home-pillars">
            <span class="home-pillar">人机切磋</span>
            <span class="home-pillar-sep">·</span>
            <span class="home-pillar">实时匹配</span>
            <span class="home-pillar-sep">·</span>
            <span class="home-pillar">好友约战</span>
            <span class="home-pillar-sep">·</span>
            <span class="home-pillar">复盘分析</span>
          </div>
          <div class="home-footnote">传统棋艺 · 在线对弈</div>
        </footer>
      </div>
    </section>

    <!-- Coming-soon mode intermediate lobby (象棋 / 翻翻棋) -->
    <section
      v-if="(currentView === 'xiangqi' || currentView === 'banqi') && !isFullscreen"
      class="jieqi-lobby-stage"
      @click.self="activeDrawer = null"
    >
      <div class="coming-soon-lobby">
        <span class="coming-soon-pill">敬请期待</span>
        <h1 class="jieqi-lobby-title">
          {{ currentView === 'xiangqi' ? '中国象棋' : '翻翻棋' }}
        </h1>
        <p class="coming-soon-desc">
          {{
            currentView === 'xiangqi'
              ? '传统明子象棋玩法正在打磨中，将支持在线排位、人机对弈与复盘分析。'
              : '轻快翻翻棋玩法正在开发中，敬请期待后续版本开放。'
          }}
        </p>
        <div class="coming-soon-actions">
          <button
            class="jieqi-card-cta primary"
            type="button"
            @click="goJieqiLobby"
          >
            前往揭棋大厅
          </button>
          <button
            class="jieqi-card-cta"
            type="button"
            @click="goHome"
          >
            返回首页
          </button>
        </div>
      </div>
    </section>

    <!-- Jieqi intermediate lobby view (home -> jieqi -> game) -->
    <section
      v-if="currentView === 'jieqi' && !isFullscreen"
      class="jieqi-lobby-stage"
      @click.self="activeDrawer = null"
    >
      <div class="jieqi-lobby-inner">
        <header class="jieqi-lobby-header">
          <h1 class="jieqi-lobby-title">揭棋大厅</h1>
          <p class="jieqi-lobby-sub">暗子藏锋，落子见真章</p>
        </header>

        <div class="jieqi-mode-grid">
          <!-- Mode Card 1: PvE AI -->
          <article class="jieqi-mode-card">
            <div class="jieqi-card-top">
              <div class="jieqi-card-icon">
                <svg
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.6"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <rect x="4" y="6" width="16" height="12" rx="3" />
                  <line x1="12" y1="2" x2="12" y2="6" />
                  <circle cx="9.5" cy="12" r="1.2" />
                  <circle cx="14.5" cy="12" r="1.2" />
                </svg>
              </div>
              <div>
                <h2 class="jieqi-card-title">人机对弈</h2>
                <p class="jieqi-card-desc">三档揭棋引擎，随时开局切磋</p>
              </div>
            </div>

            <div class="jieqi-option-group">
              <div class="jieqi-option-label">难度选择</div>
              <div class="jieqi-pill-row">
                <button
                  type="button"
                  class="jieqi-pill-btn"
                  :class="{ active: selectedAiDifficulty === AiDifficulty.EASY }"
                  @click="selectedAiDifficulty = AiDifficulty.EASY"
                >
                  入门
                </button>
                <button
                  type="button"
                  class="jieqi-pill-btn"
                  :class="{ active: selectedAiDifficulty === AiDifficulty.MEDIUM }"
                  @click="selectedAiDifficulty = AiDifficulty.MEDIUM"
                >
                  进阶
                </button>
                <button
                  type="button"
                  class="jieqi-pill-btn"
                  :class="{ active: selectedAiDifficulty === AiDifficulty.MASTER }"
                  @click="selectedAiDifficulty = AiDifficulty.MASTER"
                >
                  大师
                </button>
              </div>
            </div>

            <div class="jieqi-option-group">
              <div class="jieqi-option-label">执子先后</div>
              <div class="jieqi-pill-row two-col">
                <button
                  type="button"
                  class="jieqi-pill-btn"
                  :class="{ active: preferredPvESide === Side.RED }"
                  @click="selectPreferredSide(Side.RED)"
                >
                  执红
                </button>
                <button
                  type="button"
                  class="jieqi-pill-btn"
                  :class="{ active: preferredPvESide === Side.BLACK }"
                  @click="selectPreferredSide(Side.BLACK)"
                >
                  执黑
                </button>
              </div>
            </div>

            <button
              class="jieqi-card-cta primary"
              type="button"
              :disabled="isMatching || isPreloadingAssets"
              @click="handleEnterPvEReadyRoom"
            >
              <span>{{ hasActiveRoom && isPvERoom ? '回到对局' : '进入房间' }}</span>
            </button>
          </article>

          <!-- Mode Card 2: Ranked Online Match (Coming Soon) -->
          <article class="jieqi-mode-card is-soon">
            <div class="jieqi-card-top">
              <div class="jieqi-card-icon">
                <svg
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.6"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
                  <circle cx="9" cy="7" r="4" />
                  <path d="M22 21v-2a4 4 0 0 0-3-3.87" />
                  <path d="M16 3.13a4 4 0 0 1 0 7.75" />
                </svg>
              </div>
              <div class="jieqi-card-heading">
                <div class="jieqi-card-title-row">
                  <h2 class="jieqi-card-title">在线匹配</h2>
                  <span class="home-mode-badge soon">敬请期待</span>
                </div>
                <p class="jieqi-card-desc">实时棋力排位撮合，实力相当</p>
              </div>
            </div>

            <div class="jieqi-elo-box">
              <span class="jieqi-elo-label">当前棋力</span>
              <strong class="jieqi-elo-value">{{ myElo }}</strong>
            </div>

            <p class="jieqi-match-note">
              在线排位匹配功能正在打磨中，敬请期待后续版本开放；目前可体验人机对弈或好友房约战。
            </p>

            <button
              class="jieqi-card-cta is-coming-soon"
              type="button"
              @click="handleStartMatch"
            >
              <span>敬请期待</span>
            </button>
          </article>

          <!-- Mode Card 3: Friend Room -->
          <article class="jieqi-mode-card">
            <div class="jieqi-card-top">
              <div class="jieqi-card-icon">
                <svg
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.6"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <path d="M3 9.5 12 4l9 5.5" />
                  <path d="M5 10.5V19a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-8.5" />
                  <path d="M9.5 20v-5.5h5V20" />
                </svg>
              </div>
              <div>
                <h2 class="jieqi-card-title">好友房约战</h2>
                <p class="jieqi-card-desc">一键开房或凭房号入座切磋</p>
              </div>
            </div>

            <div class="jieqi-option-group">
              <div class="jieqi-option-label">约战方式</div>
              <div class="jieqi-pill-row two-col">
                <button
                  type="button"
                  class="jieqi-pill-btn"
                  :class="{ active: lobbyFriendMode === 'create' }"
                  @click="toggleLobbyFriendMode('create')"
                >
                  创建房间
                </button>
                <button
                  type="button"
                  class="jieqi-pill-btn"
                  :class="{ active: lobbyFriendMode === 'join' }"
                  @click="toggleLobbyFriendMode('join')"
                >
                  加入房间
                </button>
              </div>
            </div>

            <div v-if="lobbyFriendMode === 'create'" class="jieqi-option-group">
              <div class="jieqi-option-label">局时预设</div>
              <div class="jieqi-pill-row">
                <button
                  v-for="preset in PVP_TIME_PRESETS"
                  :key="`lobby-${preset.id}`"
                  type="button"
                  class="jieqi-pill-btn"
                  :class="{ active: selectedPvpPresetId === preset.id }"
                  @click="selectedPvpPresetId = preset.id"
                >
                  {{ preset.label }}
                </button>
              </div>
            </div>

            <div v-else class="jieqi-option-group">
              <div class="jieqi-option-label">房间号</div>
              <input
                v-model="joinRoomIdInput"
                class="field-input jieqi-room-input"
                inputmode="numeric"
                maxlength="6"
                placeholder="输入 6 位数字房间号"
                @keyup.enter="handleJoinRoom"
              />
            </div>

            <button
              v-if="lobbyFriendMode === 'create'"
              class="jieqi-card-cta primary"
              type="button"
              :disabled="isMatching || isPreloadingAssets"
              @click="handleCreateRoom"
            >
              <span>创建房间</span>
            </button>
            <button
              v-else
              class="jieqi-card-cta primary"
              type="button"
              :disabled="isMatching || isPreloadingAssets"
              @click="handleJoinRoom"
            >
              <span>加入房间</span>
            </button>
          </article>
        </div>
      </div>
    </section>

    <!-- Centered main play stage: enlarged board + close-by right action toolbar -->
    <main
      v-show="currentView === 'game' || isFullscreen"
      class="stage-wrap"
      @click.self="activeDrawer = null"
      @contextmenu="handleStageContextMenu"
    >
      <div class="stage-play-area">
        <div class="board-column">
          <!-- Post-game settlement summary line only -->
          <div class="status-line">
            <span v-if="boardStatusText">{{ boardStatusText }}</span>
          </div>

          <!-- Top player bar + compact mini captured pieces (ref/3.jpg) -->
          <div
            class="player-bar"
            :class="{
              active: topSeat.isTurn,
              'is-low-time': topSeat.lowTimeSec !== null,
              'is-urgent-time': topSeat.isUrgentLowTime,
            }"
          >
            <div class="player-left">
              <div
                class="avatar-wrap"
                :class="{
                  'is-low-time': topSeat.lowTimeSec !== null,
                  'is-urgent-time': topSeat.isUrgentLowTime,
                }"
              >
                <div
                  class="avatar-circle"
                  :class="{
                    'has-img': Boolean(topSeat.avatarUrl),
                  }"
                  :data-side="topSeat.side"
                >
                  <img
                    v-if="topSeat.avatarUrl"
                    :src="topSeat.avatarUrl"
                    :alt="topSeat.nickname"
                    class="avatar-img"
                  />
                  <template v-else>{{ topSeat.avatarFallback }}</template>
                </div>
                <span
                  v-if="topSeat.lowTimeSec !== null"
                  :key="`top-cd-${topSeat.lowTimeSec}`"
                  class="avatar-countdown-badge"
                  :class="{ urgent: topSeat.isUrgentLowTime }"
                  aria-live="polite"
                >
                  {{ topSeat.lowTimeSec }}
                </span>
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
              :class="{
                'is-low-time': topSeat.lowTimeSec !== null,
                'is-urgent-time': topSeat.isUrgentLowTime,
              }"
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
              :style="{ opacity: boardOpacity / 100 }"
              @click="handleBoardClick"
            />

            <!-- Classical rice-paper ready panel + cinnabar "已准备" stamp (ref/4.jpg) -->
            <Transition name="ready-fade">
              <div
                v-if="pveReadyStage !== 'none' && !snapshot && !activeReplay"
                class="pve-ready-overlay"
                role="dialog"
                aria-label="对局准备"
              >
                <div class="pve-ready-stamp-slot pve-ready-stamp-slot-top">
                  <div class="pve-ready-stamp" aria-label="AI 已准备">
                    <span>已准备</span>
                  </div>
                </div>

                <div class="pve-ready-card">
                  <div class="pve-ready-title-wrap">
                    <span class="pve-ready-title-diamond" aria-hidden="true" />
                    <span class="pve-ready-title">揭棋</span>
                    <span class="pve-ready-title-diamond" aria-hidden="true" />
                  </div>
                  <div class="pve-ready-info">
                    <div class="pve-ready-line">
                      模式：人机对弈 · {{ aiDifficultyLabel }}
                    </div>
                    <div class="pve-ready-line">
                      执子：{{
                        preferredPvESide === Side.RED ? '执红先手' : '执黑后手'
                      }}
                    </div>
                    <div class="pve-ready-line">局时：不限 · 步时：不限</div>
                  </div>
                </div>

                <div class="pve-ready-actions">
                  <button
                    class="pve-ready-btn start"
                    type="button"
                    :disabled="pveReadyStage === 'stamped'"
                    @click="handleConfirmPvEReady"
                  >
                    开始
                  </button>
                  <button
                    class="pve-ready-btn back"
                    type="button"
                    :disabled="pveReadyStage === 'stamped'"
                    @click="handleCancelPvEReady"
                  >
                    返回大厅
                  </button>
                </div>

                <div class="pve-ready-stamp-slot">
                  <Transition name="stamp-slam">
                    <div
                      v-if="pveReadyStage === 'stamped'"
                      class="pve-ready-stamp"
                      aria-live="polite"
                    >
                      <span>已准备</span>
                    </div>
                  </Transition>
                </div>
              </div>
            </Transition>

            <!-- Tiantian-Xiangqi style PVP Pre-Game Ready Overlay -->
            <Transition name="ready-fade">
              <div
                v-if="pvpLobbyState && pvpLobbyState.phase === 'pregame' && !activeReplay"
                class="pve-ready-overlay pvp-ready-overlay"
                role="dialog"
                aria-label="好友对战准备"
              >
                <div class="pve-ready-stamp-slot pve-ready-stamp-slot-top">
                  <Transition name="stamp-slam">
                    <div
                      v-if="opponentPvpReady"
                      class="pve-ready-stamp"
                      aria-label="对手已准备"
                    >
                      <span>已准备</span>
                    </div>
                  </Transition>
                </div>

                <div class="pve-ready-card pvp-ready-card">
                  <h3 class="pvp-ready-title">好友对战</h3>

                  <div class="pvp-room-code-row">
                    <span class="pvp-room-code-label">房间号</span>
                    <strong class="pvp-room-code-value">{{ pvpLobbyState.room_id }}</strong>
                    <button
                      class="pvp-copy-btn"
                      type="button"
                      @click="handleCopyRoomId(pvpLobbyState.room_id)"
                    >
                      复制
                    </button>
                  </div>

                  <div class="pvp-time-summary">
                    {{
                      formatTimeControlLabel(
                        pvpLobbyState.total_timeout_ms,
                        pvpLobbyState.step_timeout_ms,
                      )
                    }}
                  </div>

                  <div
                    v-if="isPvpHost"
                    class="pvp-preset-grid"
                    role="group"
                    aria-label="局时步时预设"
                  >
                    <button
                      v-for="preset in PVP_TIME_PRESETS"
                      :key="preset.id"
                      type="button"
                      class="pvp-preset-chip"
                      :class="{
                        active:
                          pvpLobbyState.total_timeout_ms === preset.totalMs &&
                          pvpLobbyState.step_timeout_ms === preset.stepMs,
                      }"
                      @click="handleSelectPvpTimePreset(preset)"
                    >
                      <span>{{ preset.label }}</span>
                      <small>{{ preset.desc }}</small>
                    </button>
                  </div>
                  <div v-else class="pvp-guest-hint">
                    由房主调整局时与步时
                  </div>

                  <div v-if="!opponentPvpSeated" class="pvp-wait-hint">
                    等待好友输入房间号加入…
                  </div>
                </div>

                <div class="pve-ready-actions">
                  <button
                    class="pve-ready-btn start"
                    type="button"
                    @click="handleTogglePvpReady"
                  >
                    {{ myPvpReady ? '取消准备' : '开始' }}
                  </button>
                  <button
                    class="pve-ready-btn back"
                    type="button"
                    @click="handleLeaveRoomClick"
                  >
                    退出房间
                  </button>
                </div>

                <div class="pve-ready-stamp-slot">
                  <Transition name="stamp-slam">
                    <div
                      v-if="myPvpReady"
                      class="pve-ready-stamp"
                      aria-live="polite"
                    >
                      <span>已准备</span>
                    </div>
                  </Transition>
                </div>
              </div>
            </Transition>

            <!-- Non-blocking in-board cinnabar "已准备" stamps for PVP post-game rematch -->
            <div
              v-if="
                pvpLobbyState &&
                pvpLobbyState.phase === 'postgame' &&
                !activeReplay &&
                (topSeat.isReady || bottomSeat.isReady)
              "
              class="pvp-postgame-stamp-layer"
              aria-live="polite"
            >
              <div class="pve-ready-stamp-slot pve-ready-stamp-slot-top">
                <Transition name="stamp-slam">
                  <div
                    v-if="topSeat.isReady"
                    class="pve-ready-stamp"
                    aria-label="上方已准备"
                  >
                    <span>已准备</span>
                  </div>
                </Transition>
              </div>
              <div class="pve-ready-stamp-slot">
                <Transition name="stamp-slam">
                  <div
                    v-if="bottomSeat.isReady"
                    class="pve-ready-stamp"
                    aria-label="下方已准备"
                  >
                    <span>已准备</span>
                  </div>
                </Transition>
              </div>
            </div>

            <!-- Non-blocking PVP draw/undo interactive prompt pill -->
            <Transition name="overlay-fade">
              <div
                v-if="incomingDrawOffer || incomingUndoOffer"
                class="pvp-request-stack"
                role="alert"
                aria-live="polite"
              >
                <div v-if="incomingDrawOffer" class="pvp-request-pill">
                  <span class="pvp-request-text">对手请求和棋</span>
                  <div class="pvp-request-actions">
                    <button
                      type="button"
                      class="pvp-req-btn accept"
                      @click="handleReplyDrawOffer(true)"
                    >
                      同意
                    </button>
                    <button
                      type="button"
                      class="pvp-req-btn decline"
                      @click="handleReplyDrawOffer(false)"
                    >
                      拒绝
                    </button>
                  </div>
                </div>
                <div v-if="incomingUndoOffer" class="pvp-request-pill">
                  <span class="pvp-request-text">
                    对手请求悔棋<template v-if="undoCountdownSec > 0"> ({{ undoCountdownSec }}s)</template>
                  </span>
                  <div class="pvp-request-actions">
                    <button
                      type="button"
                      class="pvp-req-btn accept"
                      @click="handleReplyUndoOffer(true)"
                    >
                      同意
                    </button>
                    <button
                      type="button"
                      class="pvp-req-btn decline"
                      @click="handleReplyUndoOffer(false)"
                    >
                      拒绝
                    </button>
                  </div>
                </div>
              </div>
            </Transition>
          </div>

          <!-- Bottom player bar + compact mini captured pieces (ref/3.jpg) -->
          <div
            class="player-bar"
            :class="{
              active: bottomSeat.isTurn,
              'is-low-time': bottomSeat.lowTimeSec !== null,
              'is-urgent-time': bottomSeat.isUrgentLowTime,
            }"
          >
            <div class="player-left">
              <div
                class="avatar-wrap"
                :class="{
                  'is-low-time': bottomSeat.lowTimeSec !== null,
                  'is-urgent-time': bottomSeat.isUrgentLowTime,
                }"
              >
                <div
                  class="avatar-circle"
                  :class="{
                    'has-img': Boolean(bottomSeat.avatarUrl),
                  }"
                  :data-side="bottomSeat.side"
                >
                  <img
                    v-if="bottomSeat.avatarUrl"
                    :src="bottomSeat.avatarUrl"
                    :alt="bottomSeat.nickname"
                    class="avatar-img"
                  />
                  <template v-else>{{ bottomSeat.avatarFallback }}</template>
                </div>
                <span
                  v-if="bottomSeat.lowTimeSec !== null"
                  :key="`bot-cd-${bottomSeat.lowTimeSec}`"
                  class="avatar-countdown-badge"
                  :class="{ urgent: bottomSeat.isUrgentLowTime }"
                  aria-live="polite"
                >
                  {{ bottomSeat.lowTimeSec }}
                </span>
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
              :class="{
                'is-low-time': bottomSeat.lowTimeSec !== null,
                'is-urgent-time': bottomSeat.isUrgentLowTime,
              }"
            >
              <span class="clock-text">
                {{ formatMs(bottomSeat.stepLeftMs) }} ·
                {{ formatMs(bottomSeat.totalLeftMs) }}
              </span>
            </div>
          </div>

          <!-- Non-blocking PVP Post-Game Rematch Bar (keeps final checkmate board visible) -->
          <div
            v-if="pvpLobbyState && pvpLobbyState.phase === 'postgame' && !activeReplay"
            class="pvp-postgame-bar"
            role="region"
            aria-label="对局结束操作栏"
          >
            <div class="pvp-postgame-top">
              <div class="pvp-postgame-status">
                <span class="pvp-postgame-badge">{{ boardStatusText || '对局结束' }}</span>
                <span class="pvp-postgame-meta">
                  房号 {{ pvpLobbyState.room_id }} ·
                  {{
                    formatTimeControlLabel(
                      pvpLobbyState.total_timeout_ms,
                      pvpLobbyState.step_timeout_ms,
                    )
                  }}
                </span>
              </div>
              <div class="pvp-postgame-actions">
                <button
                  class="solid-btn compact"
                  type="button"
                  @click="handleTogglePvpReady"
                >
                  {{ myPvpReady ? '取消准备' : '再来一局' }}
                </button>
                <button
                  v-if="isPvpHost"
                  class="ghost-btn"
                  type="button"
                  @click="showPostgameTimePicker = !showPostgameTimePicker"
                >
                  调时设置
                </button>
                <button
                  class="ghost-btn"
                  type="button"
                  @click="handleLeaveRoomClick"
                >
                  退出房间
                </button>
              </div>
            </div>
            <div
              v-if="isPvpHost && showPostgameTimePicker"
              class="pvp-postgame-presets"
            >
              <button
                v-for="preset in PVP_TIME_PRESETS"
                :key="`pg-${preset.id}`"
                type="button"
                class="pvp-preset-chip compact"
                :class="{
                  active:
                    pvpLobbyState.total_timeout_ms === preset.totalMs &&
                    pvpLobbyState.step_timeout_ms === preset.stepMs,
                }"
                @click="handleSelectPvpTimePreset(preset)"
              >
                <span>{{ preset.label }}</span>
                <small>{{ preset.desc }}</small>
              </button>
            </div>
          </div>

          <!-- Compact replay playback bar when reviewing a saved match -->
          <div v-if="activeReplay" class="replay-bar">
            <div class="replay-bar-top">
              <span class="replay-bar-title">
                复盘 · vs {{ activeReplay.opponentName }}（{{
                  replayResultLabel(activeReplay)
                }}）
              </span>
              <span class="replay-step-badge">
                第 {{ replayStepIndex }} / {{ Math.max(0, activeReplay.frames.length - 1) }} 步
              </span>
              <button
                class="ghost-btn compact-exit"
                type="button"
                @click="exitReplay"
              >
                退出复盘
              </button>
            </div>
            <div class="replay-bar-controls">
              <button
                class="ghost-btn"
                type="button"
                :disabled="replayStepIndex <= 0"
                @click="setReplayStep(0, false)"
              >
                首步
              </button>
              <button
                class="ghost-btn"
                type="button"
                :disabled="replayStepIndex <= 0"
                @click="setReplayStep(replayStepIndex - 1, true)"
              >
                上一步
              </button>
              <input
                type="range"
                class="replay-slider"
                :min="0"
                :max="Math.max(0, activeReplay.frames.length - 1)"
                :value="replayStepIndex"
                @input="
                  setReplayStep(
                    Number(($event.target as HTMLInputElement).value),
                    false,
                  )
                "
              />
              <button
                class="ghost-btn"
                type="button"
                :disabled="replayStepIndex >= activeReplay.frames.length - 1"
                @click="setReplayStep(replayStepIndex + 1, true)"
              >
                下一步
              </button>
              <button
                class="ghost-btn"
                type="button"
                :disabled="replayStepIndex >= activeReplay.frames.length - 1"
                @click="setReplayStep(activeReplay.frames.length - 1, false)"
              >
                末步
              </button>
            </div>
            <div class="replay-bar-analysis">
              <div class="replay-analysis-info">
                <template v-if="currentReplayAnalysis">
                  <span>
                    AI 最优：<strong>{{ formatMoveCoord(currentReplayAnalysis) }}</strong>
                  </span>
                  <span>
                    实际：<strong>{{ formatMoveCoord(currentReplayNextMove) }}</strong>
                  </span>
                  <span>
                    胜率：<strong>{{ Math.round(currentReplayAnalysis.winrateEstimate * 100) }}%</strong>
                  </span>
                </template>
                <span
                  v-else-if="isBatchAnalyzing && replayStepIndex < replayTotalAnalyzableSteps"
                  class="replay-analyzing-hint"
                >
                  {{
                    analyzingStepIndex === replayStepIndex
                      ? '当前步分析中…'
                      : '等待分析当前步…'
                  }}
                </span>
              </div>
              <div class="replay-analysis-btns">
                <button
                  v-if="!isBatchAnalyzing"
                  class="solid-btn compact"
                  type="button"
                  :disabled="
                    isAnalyzingStep ||
                    (replayTotalAnalyzableSteps > 0 &&
                      replayAnalyzedCount >= replayTotalAnalyzableSteps)
                  "
                  @click="analyzeWholeReplay"
                >
                  {{
                    replayTotalAnalyzableSteps > 0 &&
                    replayAnalyzedCount >= replayTotalAnalyzableSteps
                      ? '已分析全盘'
                      : replayAnalyzedCount > 0
                        ? `继续分析 (${replayAnalyzedCount}/${replayTotalAnalyzableSteps})`
                        : '分析全局'
                  }}
                </button>
                <button
                  v-else
                  class="ghost-btn"
                  type="button"
                  @click="stopBatchAnalysis"
                >
                  停止分析
                </button>
              </div>
            </div>
            <div v-if="isBatchAnalyzing" class="replay-analysis-progress">
              <div class="replay-analysis-progress-meta">
                <span>后台分析中 {{ replayAnalyzedCount }}/{{ replayTotalAnalyzableSteps }} 步（可自由浏览）</span>
                <span>{{ replayAnalysisPercent }}%</span>
              </div>
              <div
                class="replay-analysis-progress-track"
                role="progressbar"
                :aria-valuenow="replayAnalysisPercent"
                aria-valuemin="0"
                aria-valuemax="100"
              >
                <div
                  class="replay-analysis-progress-fill"
                  :style="{ width: `${replayAnalysisPercent}%` }"
                />
              </div>
            </div>
          </div>
        </div>

        <!-- Dedicated minimalist action column flush to the right of the board -->
        <aside class="board-toolbar" aria-label="对局功能栏">
          <template v-if="!isPvPRoom">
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

            <div class="difficulty-group" role="group" aria-label="执子选择">
              <span class="toolbar-group-label">执子</span>
              <button
                class="diff-pill"
                :class="{ active: preferredPvESide === Side.RED }"
                type="button"
                title="下次新对局执红先手"
                @click="selectPreferredSide(Side.RED)"
              >
                执红
              </button>
              <button
                class="diff-pill"
                :class="{ active: preferredPvESide === Side.BLACK }"
                type="button"
                title="下次新对局执黑后手"
                @click="selectPreferredSide(Side.BLACK)"
              >
                执黑
              </button>
            </div>

            <div class="toolbar-divider" />

            <button
              class="tool-btn"
              :disabled="isMatching"
              title="按当前难度与执子设置开始新的人机对局"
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
          </template>

          <button
            class="tool-btn"
            :class="{ active: isRequestingUndo }"
            :disabled="!canUndo"
            :title="
              isPvERoom && !isUndoSupportedForRoom
                ? '进阶与大师难度不支持悔棋'
                : isPvPRoom
                  ? '向对手请求悔棋'
                  : '悔棋'
            "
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
            <span>{{ isRequestingUndo ? '等待中' : '悔棋' }}</span>
          </button>

          <div v-if="!isPvPRoom" ref="aiSkinPickerRef" class="ai-skin-wrap">
            <button
              class="tool-btn"
              :class="{ active: showAiSkinPicker }"
              :disabled="Boolean(activeReplay)"
              :title="
                activeReplay
                  ? '复盘模式不支持切换对手皮肤'
                  : '切换 AI 棋子皮肤（已拥有）'
              "
              @click="toggleAiSkinPicker"
            >
              <svg
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.6"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <circle cx="13.5" cy="6.5" r="0.8" fill="currentColor" />
                <circle cx="17.5" cy="10.5" r="0.8" fill="currentColor" />
                <circle cx="8.5" cy="7.5" r="0.8" fill="currentColor" />
                <circle cx="6.5" cy="12.5" r="0.8" fill="currentColor" />
                <path
                  d="M12 2C6.5 2 2 6.5 2 12s4.5 10 10 10c1 0 1.8-.8 1.8-1.8 0-.5-.2-.9-.5-1.2-.3-.3-.5-.7-.5-1.2 0-1 .8-1.8 1.8-1.8h2.1c3 0 5.3-2.4 5.3-5.3C22 5.9 17.5 2 12 2z"
                />
              </svg>
              <span>皮肤</span>
            </button>

            <div v-if="showAiSkinPicker" class="ai-skin-popover" role="dialog" aria-label="选择 AI 棋子皮肤">
              <div class="ai-skin-header">
                <span>AI 棋子皮肤</span>
                <button
                  class="ai-skin-close"
                  type="button"
                  aria-label="关闭"
                  @click="showAiSkinPicker = false"
                >
                  ×
                </button>
              </div>
              <div class="ai-skin-list">
                <button
                  v-for="item in ownedPieceSkins"
                  :key="item.skin_id"
                  type="button"
                  class="ai-skin-option"
                  :class="{ active: effectiveAiPieceSkinId === item.skin_id }"
                  @click="selectAiPieceSkin(item.skin_id, item.name)"
                >
                  <img
                    :src="getSkinPreviewImageUrl(item.skin_id)"
                    :alt="item.name"
                    class="ai-skin-thumb"
                  />
                  <span class="ai-skin-name">{{ item.name }}</span>
                  <span
                    v-if="effectiveAiPieceSkinId === item.skin_id"
                    class="ai-skin-check"
                    aria-hidden="true"
                  >
                    ✓
                  </span>
                </button>
              </div>
            </div>
          </div>

          <button
            class="tool-btn"
            :class="{ active: isOfferingDraw }"
            :disabled="!canOfferDraw"
            :title="isPvERoom ? '向 AI 请求和棋' : '向对手请求和棋'"
            @click="handleOfferDraw"
          >
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.6"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <path d="M12 3v18" />
              <path d="M5 7h14" />
              <path d="M5 7l-2.5 5.5a3 3 0 0 0 5 0L5 7z" />
              <path d="M19 7l-2.5 5.5a3 3 0 0 0 5 0L19 7z" />
            </svg>
            <span>{{ isOfferingDraw ? (isPvPRoom ? '等待中' : '评估中') : '和棋' }}</span>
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
            title="保存棋谱"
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

          <div ref="chatPopoverWrapRef" class="chat-popover-wrap">
            <button
              class="tool-btn chat-tool-btn"
              :class="{ active: chatPopoverOpen }"
              type="button"
              title="房间聊天"
              :aria-expanded="chatPopoverOpen"
              @click="toggleChatPopover"
            >
              <span class="chat-btn-icon-wrap">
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
                <span
                  v-if="unreadChatCount > 0"
                  class="chat-unread-badge"
                  :aria-label="`${unreadChatCount} 条未读消息`"
                >
                  {{
                    unreadChatCount > MAX_CHAT_BADGE_COUNT
                      ? `${MAX_CHAT_BADGE_COUNT}+`
                      : unreadChatCount
                  }}
                </span>
              </span>
              <span>聊天</span>
            </button>

            <Transition name="chat-pop">
              <div
                v-if="chatPopoverOpen"
                class="chat-popover"
                role="dialog"
                aria-label="房间聊天"
              >
                <div class="chat-popover-header">
                  <span>房间聊天</span>
                  <button
                    class="ai-skin-close"
                    type="button"
                    aria-label="关闭聊天"
                    @click="toggleChatPopover"
                  >
                    ×
                  </button>
                </div>

                <div class="chat-popover-body">
                  <div v-if="!hasActiveRoom" class="chat-empty-state">
                    进入对局房间后即可与对手聊天
                  </div>
                  <ul v-else ref="chatFeedRef" class="chat-feed">
                    <li v-if="!roomMessages.length" class="empty-cell">
                      暂无房间消息，打个招呼吧
                    </li>
                    <li
                      v-for="(msg, idx) in roomMessages"
                      :key="`${msg.sent_at_ms}-${idx}`"
                      class="chat-msg-row"
                      :class="{ 'is-self': msg.sender_uid === myUid }"
                    >
                      <div class="chat-avatar">
                        <img
                          v-if="isBotChatSender(msg)"
                          :src="AI_AVATAR_URL"
                          :alt="msg.sender_nickname"
                          class="chat-avatar-img"
                        />
                        <img
                          v-else-if="msg.sender_uid === myUid"
                          :src="myAvatarSrc"
                          :alt="msg.sender_nickname"
                          class="chat-avatar-img"
                        />
                        <img
                          v-else
                          :src="getChatSenderAvatar(msg)"
                          :alt="msg.sender_nickname"
                          class="chat-avatar-img"
                        />
                      </div>
                      <div class="chat-bubble-col">
                        <div class="chat-sender-meta">
                          <span class="chat-sender-name">{{ msg.sender_nickname }}</span>
                          <span class="chat-meta">{{ formatTimeMs(msg.sent_at_ms) }}</span>
                        </div>
                        <div class="chat-bubble">{{ msg.content }}</div>
                      </div>
                    </li>
                  </ul>

                  <div ref="emojiPickerWrapRef" class="chat-compose">
                    <Transition name="emoji-pop">
                      <div
                        v-if="emojiPickerOpen"
                        class="emoji-popover"
                        role="dialog"
                        aria-label="聊天表情与快捷短语"
                      >
                        <div class="emoji-tabs" role="tablist">
                          <button
                            class="emoji-tab-btn"
                            :class="{ active: emojiPickerTab === 'emoji' }"
                            type="button"
                            role="tab"
                            :aria-selected="emojiPickerTab === 'emoji'"
                            @click="emojiPickerTab = 'emoji'"
                          >
                            常用表情
                          </button>
                          <button
                            class="emoji-tab-btn"
                            :class="{ active: emojiPickerTab === 'phrases' }"
                            type="button"
                            role="tab"
                            :aria-selected="emojiPickerTab === 'phrases'"
                            @click="emojiPickerTab = 'phrases'"
                          >
                            棋局快捷
                          </button>
                        </div>
                        <div v-if="emojiPickerTab === 'emoji'" class="emoji-grid">
                          <button
                            v-for="emoji in CHAT_EMOJIS"
                            :key="emoji"
                            class="emoji-cell-btn"
                            type="button"
                            @click="insertChatEmoji(emoji, false)"
                          >
                            {{ emoji }}
                          </button>
                        </div>
                        <div v-else class="emoji-phrase-list">
                          <button
                            v-for="phrase in CHAT_QUICK_PHRASES"
                            :key="phrase"
                            class="emoji-phrase-btn"
                            type="button"
                            @click="insertChatEmoji(phrase, true)"
                          >
                            {{ phrase }}
                          </button>
                        </div>
                      </div>
                    </Transition>

                    <button
                      class="emoji-trigger-btn"
                      :class="{ active: emojiPickerOpen }"
                      type="button"
                      title="表情与快捷短语"
                      aria-label="打开表情与快捷短语"
                      :aria-expanded="emojiPickerOpen"
                      :disabled="!loggedIn || !hasActiveRoom"
                      @click="toggleEmojiPicker"
                    >
                      😊
                    </button>
                    <input
                      ref="chatInputRef"
                      v-model="chatInput"
                      class="field-input"
                      :maxlength="MAX_CHAT_INPUT_LENGTH"
                      :disabled="!loggedIn || !hasActiveRoom"
                      :placeholder="hasActiveRoom ? '输入消息...' : '进入房间后可发送消息'"
                      @keyup.enter="handleSendChat"
                    />
                    <button
                      class="solid-btn compact send-btn"
                      :disabled="!loggedIn || !hasActiveRoom"
                      @click="handleSendChat"
                    >
                      发送
                    </button>
                  </div>
                </div>
              </div>
            </Transition>
          </div>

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

          <button
            class="tool-btn"
            title="退出房间并返回揭棋大厅"
            @click="handleLeaveRoomClick"
          >
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.6"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
              <polyline points="16 17 21 12 16 7" />
              <line x1="21" y1="12" x2="9" y2="12" />
            </svg>
            <span>退出房间</span>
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
        :class="{ active: roomDialogMode === 'create' }"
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
        :class="{ active: roomDialogMode === 'join' }"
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
        :class="{ active: activeDrawer === 'replay' || Boolean(activeReplay) }"
        @click="toggleDrawer('replay')"
      >
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.6"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path d="M3 12a9 9 0 1 0 3-6.7L3 8" />
          <path d="M3 3v5h5" />
          <polyline points="12 7 12 12 15.5 14" />
        </svg>
        <span>复盘</span>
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

      <button
        class="rail-item"
        :class="{ active: activeDrawer === 'backpack' }"
        @click="toggleDrawer('backpack')"
      >
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.6"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path d="M9 6V5a3 3 0 0 1 6 0v1" />
          <rect x="4" y="6" width="16" height="15" rx="3" />
          <path d="M4 12h16" />
          <path d="M9 12v3a1 1 0 0 0 1 1h4a1 1 0 0 0 1-1v-3" />
        </svg>
        <span>背包</span>
      </button>
    </nav>

    <!-- Compact centered floating dialogs ("小方框") for Create / Join Room -->
    <Transition name="modal-fade">
      <div
        v-if="roomDialogMode && !isFullscreen"
        class="room-dialog-backdrop"
        role="dialog"
        aria-modal="true"
        :aria-label="roomDialogMode === 'create' ? '创建好友房间' : '加入好友房间'"
        @click.self="roomDialogMode = null"
      >
        <div class="room-dialog-card">
          <div class="room-dialog-header">
            <span class="room-dialog-title">
              {{ roomDialogMode === 'create' ? '创建好友房间' : '加入好友房间' }}
            </span>
            <button
              class="drawer-close"
              type="button"
              aria-label="关闭弹窗"
              @click="roomDialogMode = null"
            >
              ×
            </button>
          </div>

          <div v-if="roomDialogMode === 'create'" class="room-dialog-body">
            <div class="room-dialog-presets" role="group" aria-label="局时步时预设">
              <button
                v-for="preset in PVP_TIME_PRESETS"
                :key="`dlg-${preset.id}`"
                type="button"
                class="room-dialog-preset-btn"
                :class="{ active: selectedPvpPresetId === preset.id }"
                @click="selectedPvpPresetId = preset.id"
              >
                <span>{{ preset.label }}</span>
                <small>{{ preset.desc }}</small>
              </button>
            </div>
            <div class="room-dialog-actions">
              <button
                class="ghost-btn"
                type="button"
                @click="roomDialogMode = null"
              >
                取消
              </button>
              <button
                class="solid-btn"
                type="button"
                :disabled="isMatching || isPreloadingAssets"
                @click="handleCreateRoom"
              >
                创建房间
              </button>
            </div>
          </div>

          <div v-else class="room-dialog-body">
            <p class="room-dialog-desc">
              输入好友分享的 6 位数字房间号即可进入对局房间。
            </p>
            <input
              v-model="joinRoomIdInput"
              class="field-input room-code-input"
              inputmode="numeric"
              maxlength="6"
              placeholder="输入 6 位房间号"
              @keyup.enter="handleJoinRoom"
            />
            <div class="room-dialog-actions">
              <button
                class="ghost-btn"
                type="button"
                @click="roomDialogMode = null"
              >
                取消
              </button>
              <button
                class="solid-btn"
                type="button"
                :disabled="isMatching || isPreloadingAssets"
                @click="handleJoinRoom"
              >
                加入房间
              </button>
            </div>
          </div>
        </div>
      </div>
    </Transition>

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
      <div v-if="activeDrawer === 'rank'" class="drawer-body">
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
              <th>棋力</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!leaderboardEntries.length">
              <td colspan="3" class="empty-cell">暂无数据</td>
            </tr>
            <tr
              v-for="entry in leaderboardEntries"
              :key="entry.uid"
              :class="{ self: entry.uid === myUid }"
            >
              <td>{{ entry.rank }}</td>
              <td>{{ entry.nickname }}</td>
              <td><strong>{{ entry.elo }}</strong></td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- Replay analysis drawer -->
      <div v-else-if="activeDrawer === 'replay'" class="drawer-body">
        <div class="drawer-toolbar">
          <span class="muted-text">支持回放与导入本地棋谱</span>
          <button
            class="ghost-btn"
            type="button"
            :disabled="isInPlayingMatch"
            @click="triggerReplayImport"
          >
            导入棋谱
          </button>
          <input
            ref="replayFileInputRef"
            type="file"
            accept=".json,application/json"
            class="sr-only-input"
            @change="handleReplayFileChange"
          />
        </div>
        <p class="drawer-desc">
          系统自动保存您最近 10 局对局记录，点击任意对局或导入本地棋谱即可在棋盘回放并调用 AI 分析全局。
        </p>
        <div v-if="!savedReplays.length" class="empty-cell">
          暂无已保存的对局，完成一局后将自动归档
        </div>
        <div v-else class="replay-list">
          <div
            v-for="item in savedReplays"
            :key="item.id"
            class="replay-card"
            :class="{ active: activeReplay?.id === item.id }"
          >
            <div class="replay-card-main" @click="enterReplay(item)">
              <div class="replay-card-top">
                <span
                  class="replay-result-tag"
                  :class="{
                    win: item.winner === item.mySide,
                    loss: item.winner !== Side.NONE && item.winner !== item.mySide,
                  }"
                >
                  {{ replayResultLabel(item) }}
                </span>
                <strong class="replay-opp">vs {{ item.opponentName }}</strong>
                <span class="replay-tier">
                  {{ item.isPvE ? replayDifficultyLabel(item.aiDifficulty) : '排位' }}
                </span>
              </div>
              <div class="replay-card-meta">
                <span>共 {{ item.totalMoves }} 步</span>
                <span>{{ formatReplayDate(item.finishedAtMs) }}</span>
              </div>
            </div>
            <button
              class="replay-del-btn"
              type="button"
              title="删除该条记录"
              @click.stop="handleDeleteReplay(item.id)"
            >
              ×
            </button>
          </div>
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
            :class="{ active: shopCategory === SkinCategory.PIECE }"
            @click="shopCategory = SkinCategory.PIECE"
          >
            棋子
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
            :class="{ active: shopCategory === SkinCategory.ITEM }"
            @click="shopCategory = SkinCategory.ITEM"
          >
            道具
          </button>
        </div>

        <div v-if="visibleShopItems.length === 0" class="drawer-empty-state">
          空
        </div>

        <div v-else class="shop-list">
          <div
            v-for="item in visibleShopItems"
            :key="item.skin_id"
            class="shop-row"
          >
            <div
              v-if="item.category === SkinCategory.ITEM"
              class="shop-thumb item-thumb"
              aria-hidden="true"
            >
              <svg
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.6"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <rect x="3" y="5" width="18" height="14" rx="2.5" />
                <path d="M7 10h6" />
                <path d="M7 14h4" />
                <path d="M15.5 13.5l2-2 1.5 1.5-2 2-2 .5.5-2z" />
              </svg>
            </div>
            <img
              v-else
              :src="getSkinPreviewImageUrl(item.skin_id)"
              :alt="item.name"
              class="shop-thumb"
              :class="{ round: item.category === SkinCategory.PIECE }"
            />
            <div class="shop-info">
              <div class="shop-name-row">
                <span class="shop-name">{{ item.name }}</span>
              </div>
              <div class="shop-price">
                {{ item.price_points === 0 ? '免费' : `${item.price_points} 积分` }}
              </div>
              <div v-if="item.description" class="shop-desc">
                {{ item.description }}
              </div>
            </div>
            <div class="shop-action">
              <span
                v-if="!item.consumable && item.owned"
                class="owned-status-text"
              >
                已拥有
              </span>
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

      <!-- Backpack drawer -->
      <div v-else-if="activeDrawer === 'backpack'" class="drawer-body">
        <div class="drawer-toolbar">
          <span class="muted-text">
            已拥有：<strong>{{ visibleBackpackItems.length }}</strong>
          </span>
          <button class="ghost-btn" :disabled="!loggedIn" @click="requestShopList">
            刷新
          </button>
        </div>

        <div class="segmented">
          <button
            class="seg-btn"
            :class="{ active: backpackCategory === SkinCategory.PIECE }"
            @click="backpackCategory = SkinCategory.PIECE"
          >
            棋子
          </button>
          <button
            class="seg-btn"
            :class="{ active: backpackCategory === SkinCategory.BOARD }"
            @click="backpackCategory = SkinCategory.BOARD"
          >
            棋盘
          </button>
          <button
            class="seg-btn"
            :class="{ active: backpackCategory === SkinCategory.ITEM }"
            @click="backpackCategory = SkinCategory.ITEM"
          >
            道具
          </button>
        </div>

        <div v-if="visibleBackpackItems.length === 0" class="drawer-empty-state">
          空
        </div>

        <div v-else class="shop-list">
          <div
            v-for="item in visibleBackpackItems"
            :key="item.skin_id"
            class="shop-row"
            :class="{ equipped: !item.consumable && item.equipped }"
          >
            <div
              v-if="item.category === SkinCategory.ITEM"
              class="shop-thumb item-thumb"
              aria-hidden="true"
            >
              <svg
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.6"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <rect x="3" y="5" width="18" height="14" rx="2.5" />
                <path d="M7 10h6" />
                <path d="M7 14h4" />
                <path d="M15.5 13.5l2-2 1.5 1.5-2 2-2 .5.5-2z" />
              </svg>
            </div>
            <img
              v-else
              :src="getSkinPreviewImageUrl(item.skin_id)"
              :alt="item.name"
              class="shop-thumb"
              :class="{ round: item.category === SkinCategory.PIECE }"
            />
            <div class="shop-info">
              <div class="shop-name-row">
                <span class="shop-name">{{ item.name }}</span>
                <span v-if="item.consumable" class="shop-owned-badge">
                  ×{{ item.owned_count }}
                </span>
              </div>
              <div v-if="item.description" class="shop-desc">
                {{ item.description }}
              </div>
            </div>
            <div class="shop-action">
              <button
                v-if="item.consumable"
                class="ghost-btn"
                :disabled="isUsingItem"
                @click="handleUseItem(item.skin_id)"
              >
                使用
              </button>
              <span v-else-if="item.equipped" class="equipped-text">使用中</span>
              <button
                v-else
                class="ghost-btn"
                @click="handleEquipSkin(item.skin_id)"
              >
                使用
              </button>
            </div>
          </div>
        </div>
      </div>
    </aside>

    <!-- iTab-style battle room right-click context menu -->
    <Transition name="ctx-fade">
      <div
        v-if="wallpaperContextMenu.open && isBattleView"
        ref="wallpaperContextMenuRef"
        class="wallpaper-context-menu"
        :style="{
          left: `${wallpaperContextMenu.x}px`,
          top: `${wallpaperContextMenu.y}px`,
        }"
        role="menu"
        aria-label="对局背景菜单"
        @contextmenu.prevent
      >
        <div
          class="wp-ctx-row wp-ctx-row-split"
          role="menuitem"
          tabindex="0"
          @click="handleRandomSwitchWallpaper"
          @keydown.enter.prevent="handleRandomSwitchWallpaper"
        >
          <span class="wp-ctx-label">
            {{ isSwitchingRandomWallpaper ? '切换中…' : '换壁纸' }}
          </span>
          <span class="wp-ctx-inline-actions">
            <button
              class="wp-ctx-icon-btn"
              type="button"
              title="下载当前壁纸"
              aria-label="下载当前壁纸"
              :disabled="!activeWallpaperDownloadUrl"
              @click.stop="triggerWallpaperDownload(activeWallpaper)"
            >
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                <path d="M12 3v12" stroke-linecap="round" />
                <path d="M7 11l5 5 5-5" stroke-linecap="round" stroke-linejoin="round" />
                <path d="M4 19h16" stroke-linecap="round" />
              </svg>
            </button>
            <button
              class="wp-ctx-icon-btn"
              :class="{ favorited: isActiveWallpaperFavorited }"
              type="button"
              :title="isActiveWallpaperFavorited ? '取消收藏当前壁纸' : '收藏当前壁纸'"
              :aria-label="isActiveWallpaperFavorited ? '取消收藏当前壁纸' : '收藏当前壁纸'"
              :disabled="!activeWallpaper"
              @click.stop="handleToggleFavoriteWallpaper(activeWallpaper)"
            >
              <svg
                viewBox="0 0 24 24"
                :fill="isActiveWallpaperFavorited ? 'currentColor' : 'none'"
                stroke="currentColor"
                stroke-width="2"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <path
                  d="M20.84 4.61a5.5 5.5 0 0 0-7.78 0L12 5.67l-1.06-1.06a5.5 5.5 0 0 0-7.78 7.78l1.06 1.06L12 21.23l7.78-7.78 1.06-1.06a5.5 5.5 0 0 0 0-7.78z"
                />
              </svg>
            </button>
          </span>
        </div>

        <button
          class="wp-ctx-row"
          type="button"
          role="menuitem"
          @click="openWallpaperGallery"
        >
          <span class="wp-ctx-label">壁纸库</span>
          <span class="wp-ctx-kbd">Ctrl+G</span>
        </button>

        <button
          class="wp-ctx-row"
          type="button"
          role="menuitem"
          :disabled="!activeWallpaper"
          @click="resetBattleWallpaper"
        >
          <span class="wp-ctx-label">恢复默认背景</span>
          <svg class="wp-ctx-trailing-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M3 12a9 9 0 1 0 3-6.7L3 8" stroke-linecap="round" stroke-linejoin="round" />
            <path d="M3 3v5h5" stroke-linecap="round" stroke-linejoin="round" />
          </svg>
        </button>

        <div class="wp-ctx-divider" aria-hidden="true" />

        <div
          class="wp-ctx-slider-row"
          @click.stop
          @pointerdown.stop
        >
          <div class="wp-ctx-slider-head">
            <span class="wp-ctx-label">棋盘不透明度</span>
            <span class="wp-ctx-slider-val">{{ boardOpacity }}%</span>
          </div>
          <input
            class="wp-opacity-slider"
            type="range"
            :min="MIN_BOARD_OPACITY"
            :max="MAX_BOARD_OPACITY"
            :value="boardOpacity"
            aria-label="棋盘不透明度"
            @input="handleBoardOpacityInput"
            @click.stop
            @pointerdown.stop
          />
        </div>
      </div>
    </Transition>

    <!-- iTab-style Wallpaper Gallery modal -->
    <Transition name="modal-fade">
      <div
        v-if="wallpaperGalleryOpen"
        class="wallpaper-modal-backdrop"
        role="dialog"
        aria-modal="true"
        aria-label="壁纸库"
        @click.self="closeWallpaperGallery"
        @contextmenu.prevent
      >
        <div class="wallpaper-modal">
          <aside class="wp-sidebar">
            <div class="wp-sidebar-title">壁纸库</div>
            <nav class="wp-tab-list" aria-label="壁纸来源分类">
              <button
                class="wp-tab-btn"
                :class="{ active: wallpaperTab === 'wallhaven' }"
                type="button"
                @click="selectWallpaperTab('wallhaven')"
              >
                <span class="wp-tab-icon wp-tab-letter">W</span>
                <span>Wallhaven</span>
              </button>
              <button
                class="wp-tab-btn"
                :class="{ active: wallpaperTab === 'bing' }"
                type="button"
                @click="selectWallpaperTab('bing')"
              >
                <svg class="wp-tab-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9">
                  <path d="M6 3v14l5.5 3.2L18 16.5v-4.2l-6.2-2.2 1.8 4.4-3.6 2V5.3L6 3z" stroke-linejoin="round" />
                </svg>
                <span>必应壁纸</span>
              </button>
              <button
                class="wp-tab-btn"
                :class="{ active: wallpaperTab === 'solid' }"
                type="button"
                @click="selectWallpaperTab('solid')"
              >
                <svg class="wp-tab-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9">
                  <circle cx="12" cy="12" r="9" />
                  <circle cx="9.5" cy="9.5" r="1.2" fill="currentColor" stroke="none" />
                  <circle cx="14.5" cy="9.5" r="1.2" fill="currentColor" stroke="none" />
                  <circle cx="15.5" cy="14" r="1.2" fill="currentColor" stroke="none" />
                </svg>
                <span>纯色</span>
              </button>
              <button
                class="wp-tab-btn"
                :class="{ active: wallpaperTab === 'favorites' }"
                type="button"
                @click="selectWallpaperTab('favorites')"
              >
                <svg class="wp-tab-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round">
                  <path d="M20.84 4.61a5.5 5.5 0 0 0-7.78 0L12 5.67l-1.06-1.06a5.5 5.5 0 0 0-7.78 7.78l1.06 1.06L12 21.23l7.78-7.78 1.06-1.06a5.5 5.5 0 0 0 0-7.78z" />
                </svg>
                <span>我的收藏</span>
              </button>
            </nav>

            <div class="wp-sidebar-settings">
              <div class="wp-sidebar-settings-title">外观设置</div>
              <div class="wp-sidebar-slider-head">
                <span>棋盘不透明度</span>
                <span class="wp-sidebar-slider-val">{{ boardOpacity }}%</span>
              </div>
              <input
                class="wp-opacity-slider"
                type="range"
                :min="MIN_BOARD_OPACITY"
                :max="MAX_BOARD_OPACITY"
                :value="boardOpacity"
                aria-label="棋盘不透明度"
                @input="handleBoardOpacityInput"
              />
            </div>

            <div class="wp-sidebar-footer">
              <button
                class="wp-reset-btn"
                type="button"
                :disabled="!activeWallpaper"
                @click="resetBattleWallpaper"
              >
                恢复默认背景
              </button>
            </div>
          </aside>

          <section class="wp-content">
            <div class="wp-topbar">
              <div v-if="wallpaperTab === 'wallhaven'" class="wp-filters">
                <div class="wp-pill-group">
                  <button
                    v-for="cat in WALLHAVEN_CATEGORIES"
                    :key="cat.value"
                    class="wp-pill-btn"
                    :class="{ active: wallhavenCategory === cat.value }"
                    type="button"
                    @click="selectWallhavenCategory(cat.value)"
                  >
                    {{ cat.label }}
                  </button>
                </div>

                <div class="wp-sort-group">
                  <button
                    v-for="opt in WALLHAVEN_SORTS"
                    :key="opt.value"
                    class="wp-sort-btn"
                    :class="{ active: wallhavenSort === opt.value }"
                    type="button"
                    @click="selectWallhavenSort(opt.value)"
                  >
                    {{ opt.label }}
                  </button>
                  <button
                    class="wp-sort-btn wp-batch-btn"
                    type="button"
                    :disabled="wallpaperLoading"
                    @click="handleWallhavenNextBatch"
                  >
                    换一批
                  </button>
                </div>
              </div>

              <div v-else class="wp-topbar-hint">
                {{
                  wallpaperTab === 'bing'
                    ? '必应每日高清精选壁纸'
                    : wallpaperTab === 'favorites'
                      ? '我的收藏壁纸'
                      : '低饱和度宣纸与墨韵纯色渐变，专注对弈体验'
                }}
              </div>

              <button
                class="wp-close-btn"
                type="button"
                title="关闭 (Esc)"
                aria-label="关闭壁纸库"
                @click="closeWallpaperGallery"
              >
                <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                  <path d="M6 6l12 12M18 6L6 18" stroke-linecap="round" />
                </svg>
              </button>
            </div>

            <div
              ref="wpGridScrollRef"
              class="wp-grid-scroll"
              @scroll="handleWallpaperGridScroll"
            >
              <div v-if="wallpaperLoading" class="wp-grid">
                <div
                  v-for="idx in WALLPAPER_SKELETON_COUNT"
                  :key="`wp-skel-${idx}`"
                  class="wp-card wp-skeleton-card"
                />
              </div>

              <div v-else-if="wallpaperError" class="wp-error-state">
                <p class="wp-error-text">{{ wallpaperError }}</p>
                <button
                  v-if="wallpaperTab === 'wallhaven' || wallpaperTab === 'bing'"
                  class="wp-retry-btn"
                  type="button"
                  @click="loadWallpaperSource(wallpaperTab, true)"
                >
                  重新加载
                </button>
              </div>

              <template v-else>
                <div
                  v-if="wallpaperTab === 'favorites' && galleryItems.length === 0"
                  class="wp-empty-fav"
                >
                  <svg
                    class="wp-empty-fav-icon"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="1.4"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  >
                    <path d="M20.84 4.61a5.5 5.5 0 0 0-7.78 0L12 5.67l-1.06-1.06a5.5 5.5 0 0 0-7.78 7.78l1.06 1.06L12 21.23l7.78-7.78 1.06-1.06a5.5 5.5 0 0 0 0-7.78z" />
                  </svg>
                  <p class="wp-empty-fav-title">暂无数据</p>
                  <p class="wp-empty-fav-sub">点击壁纸右上角心形图标即可加入收藏</p>
                </div>

                <div v-else class="wp-grid">
                  <div
                    v-for="item in galleryItems"
                    :key="item.id"
                    class="wp-card"
                    :class="{ active: activeWallpaper?.id === item.id }"
                    role="button"
                    tabindex="0"
                    :title="item.title"
                    @click="applyWallpaper(item)"
                    @keydown.enter.prevent="applyWallpaper(item)"
                  >
                    <img
                      v-if="item.thumbUrl"
                      :src="item.thumbUrl"
                      :alt="item.title"
                      class="wp-card-img"
                      loading="lazy"
                      decoding="async"
                    />
                    <div
                      v-else
                      class="wp-card-solid"
                      :style="{ background: item.cssBackground }"
                    />

                    <span
                      v-if="activeWallpaper?.id === item.id"
                      class="wp-active-badge"
                    >
                      使用中
                    </span>

                    <button
                      class="wp-card-fav-btn"
                      :class="{
                        favorited: isWallpaperFavorited(item.id, favoriteWallpapers),
                      }"
                      type="button"
                      :title="
                        isWallpaperFavorited(item.id, favoriteWallpapers)
                          ? '取消收藏'
                          : '收藏壁纸'
                      "
                      :aria-label="
                        isWallpaperFavorited(item.id, favoriteWallpapers)
                          ? '取消收藏'
                          : '收藏壁纸'
                      "
                      @click.stop="handleToggleFavoriteWallpaper(item)"
                      @keydown.enter.stop
                    >
                      <svg
                        viewBox="0 0 24 24"
                        :fill="
                          isWallpaperFavorited(item.id, favoriteWallpapers)
                            ? 'currentColor'
                            : 'none'
                        "
                        stroke="currentColor"
                        stroke-width="2"
                        stroke-linecap="round"
                        stroke-linejoin="round"
                      >
                        <path
                          d="M20.84 4.61a5.5 5.5 0 0 0-7.78 0L12 5.67l-1.06-1.06a5.5 5.5 0 0 0-7.78 7.78l1.06 1.06L12 21.23l7.78-7.78 1.06-1.06a5.5 5.5 0 0 0 0-7.78z"
                        />
                      </svg>
                    </button>

                    <div class="wp-card-overlay">
                      <span class="wp-card-title">{{ item.title }}</span>
                      <button
                        v-if="item.fullUrl"
                        class="wp-card-dl-btn"
                        type="button"
                        title="下载原图"
                        aria-label="下载原图"
                        @click.stop="triggerWallpaperDownload(item)"
                        @keydown.enter.stop
                      >
                        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                          <path d="M12 3v12" stroke-linecap="round" />
                          <path d="M7 11l5 5 5-5" stroke-linecap="round" stroke-linejoin="round" />
                          <path d="M4 19h16" stroke-linecap="round" />
                        </svg>
                      </button>
                    </div>
                  </div>
                </div>

                <div
                  v-if="wallpaperTab === 'wallhaven' && wallpaperLoadingMore"
                  class="wp-grid-footer"
                >
                  <span class="wp-loading-more-text">加载中…</span>
                </div>
                <div
                  v-else-if="
                    galleryItems.length > 0 &&
                    (wallpaperTab !== 'wallhaven' || !wallhavenHasMore)
                  "
                  class="wp-grid-footer wp-end-divider"
                >
                  <span>已经到底了</span>
                </div>
              </template>
            </div>
          </section>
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
            人机对局进行中，退出将放弃本局且不计入战绩，确定退出房间？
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

    <!-- Full-screen ultra-minimalist frosted-glass asset preloader overlay -->
    <Transition name="preload-fade">
      <div
        v-if="showPreloadOverlay"
        class="preload-overlay"
        role="status"
        aria-live="polite"
      >
        <div class="preload-minimal">
          <template v-if="preloadFailed">
            <div class="preload-error-text">部分资源加载失败，请检查网络后重试</div>
            <div class="preload-actions">
              <button
                type="button"
                class="preload-btn primary"
                @click="handleRetryPreload"
              >
                重试
              </button>
              <button
                type="button"
                class="preload-btn"
                @click="handleDismissPreloadFailure"
              >
                返回大厅
              </button>
            </div>
          </template>
          <template v-else>
            <div class="preload-label">加载中...</div>
            <div class="preload-track">
              <div
                class="preload-fill"
                :style="{ width: `${preloadProgress.percent}%` }"
              />
            </div>
            <div class="preload-percent">{{ preloadProgress.percent }}%</div>
          </template>
        </div>
      </div>
    </Transition>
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
  z-index: 48;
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

.brand-btn {
  border: none;
  background: transparent;
  padding: 4px 6px;
  margin-left: -6px;
  border-radius: 6px;
  cursor: pointer;
  transition: background-color 0.15s ease, opacity 0.15s ease;
}

.brand-btn:hover {
  background: var(--bg-hover);
}

.mode-nav {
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

/* Circular user avatar + hover-zoom popover (left of theme toggle) */
.nav-account-wrap {
  --popover-w: 296px;
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  margin-right: 4px;
  z-index: 60;
}

/* Invisible hover bridge on unclipped parent between navbar avatar and popover card */
.nav-account-wrap.open::after {
  content: '';
  position: absolute;
  top: 32px;
  right: 0;
  width: var(--popover-w);
  height: 22px;
  z-index: 59;
}

.nav-avatar-btn {
  position: relative;
  z-index: 62;
  width: 34px;
  height: 34px;
  padding: 0;
  border-radius: 50%;
  border: 1.5px solid var(--border-strong);
  background: var(--bg-surface);
  color: var(--text-primary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  cursor: pointer;
  transform-origin: center center;
  transition:
    transform 0.28s cubic-bezier(0.22, 1, 0.36, 1),
    box-shadow 0.28s ease,
    border-color 0.2s ease;
}

.nav-avatar-btn.has-img {
  border-color: var(--border-strong);
}

.nav-avatar-btn.is-guest {
  background: var(--bg-hover);
  border-style: dashed;
}

.nav-avatar-btn:hover:not(.open) {
  border-color: var(--text-secondary);
}

/* Smoothly zooms ~1.85x and glides down to sit half-overlapping the top center of the card */
.nav-avatar-btn.open {
  transform: translate(calc((var(--popover-w) - 34px) / -2), 34px) scale(1.85);
  border-color: var(--text-primary);
  box-shadow:
    0 0 0 2.5px var(--bg-surface),
    0 8px 22px rgba(0, 0, 0, 0.38);
}

.nav-avatar-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.nav-avatar-glyph {
  font-size: 14px;
  font-weight: 700;
  line-height: 1;
  user-select: none;
}

.nav-avatar-guest {
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.02em;
  color: var(--text-secondary);
  user-select: none;
}

.account-popover {
  position: absolute;
  top: 50px;
  right: 0;
  width: var(--popover-w);
  max-height: calc(100vh - 76px);
  overflow-y: auto;
  padding: 44px 16px 14px 16px;
  box-sizing: border-box;
  border-radius: 12px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  box-shadow:
    0 18px 46px rgba(0, 0, 0, 0.42),
    0 2px 10px rgba(0, 0, 0, 0.22);
  z-index: 60;
}

.account-pop-enter-active,
.account-pop-leave-active {
  transition:
    opacity 0.2s ease,
    transform 0.22s cubic-bezier(0.22, 1, 0.36, 1);
}

.account-pop-enter-from,
.account-pop-leave-to {
  opacity: 0;
  transform: translateY(-6px) scale(0.97);
}

.sr-only-input {
  position: absolute;
  width: 1px;
  height: 1px;
  padding: 0;
  margin: -1px;
  overflow: hidden;
  clip: rect(0, 0, 0, 0);
  white-space: nowrap;
  border: 0;
}

.account-header {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 6px;
}

.account-nickname {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  font-size: 16px;
  font-weight: 600;
  color: var(--text-primary);
  line-height: 1.25;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.account-username {
  font-size: 12px;
  font-weight: 400;
  color: var(--text-muted);
  line-height: 1.2;
  margin-top: -2px;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.account-guest-badge {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 500;
  color: var(--accent);
  background: color-mix(in srgb, var(--accent) 14%, transparent);
  border: 1px solid color-mix(in srgb, var(--accent) 32%, transparent);
  flex-shrink: 0;
}

.account-upgrade-cta {
  color: var(--accent);
  font-weight: 500;
}

.account-meta-line {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  font-size: 12px;
  color: var(--text-secondary);
  font-variant-numeric: tabular-nums;
}

.account-meta-line strong {
  color: var(--text-primary);
  font-weight: 600;
}

.account-meta-line .meta-sep {
  opacity: 0.45;
}

.account-stats-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 6px;
  text-align: center;
}

.account-stats-grid.four-col {
  grid-template-columns: repeat(4, 1fr);
}

.account-stats-cell {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
  padding: 4px 2px;
}

.account-stats-cell strong {
  font-size: 15px;
  font-weight: 700;
  color: var(--text-primary);
  font-variant-numeric: tabular-nums;
  line-height: 1.2;
}

.account-stats-cell span {
  font-size: 11px;
  color: var(--text-muted);
}

.account-stats-tiers {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding-top: 6px;
  border-top: 1px solid var(--border-subtle);
}

.account-tier-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 11.5px;
}

.account-tier-name {
  color: var(--text-secondary);
  font-weight: 500;
}

.account-tier-val {
  color: var(--text-primary);
  font-variant-numeric: tabular-nums;
}

.account-rename-lock {
  margin: 0;
  font-size: 11.5px;
  color: var(--text-muted);
}

.account-menu {
  margin-top: 10px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.account-menu-row {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 9px 10px;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--text-primary);
  font-size: 13px;
  cursor: pointer;
  transition: background-color 0.14s ease;
}

.account-menu-row:hover,
.account-menu-row.expanded {
  background: var(--bg-hover);
}

.account-menu-left {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.account-menu-left svg {
  width: 16px;
  height: 16px;
  color: var(--text-secondary);
  flex-shrink: 0;
}

.account-menu-right {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.account-menu-hint {
  font-size: 11px;
  color: var(--text-muted);
}

.account-menu-chevron {
  font-size: 16px;
  line-height: 1;
  color: var(--text-muted);
  transition: transform 0.16s ease;
}

.account-menu-row.expanded .account-menu-chevron {
  transform: rotate(90deg);
}

.account-menu-divider {
  height: 1px;
  margin: 6px 4px;
  background: var(--border-subtle);
}

.account-sub-panel {
  margin: 2px 0 6px 0;
  padding: 10px;
  border-radius: 8px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.account-switch-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.account-logout-link {
  border: none;
  background: transparent;
  color: #d96b63;
  font-size: 12px;
  font-weight: 500;
  padding: 2px 4px;
  cursor: pointer;
  white-space: nowrap;
}

.account-logout-link:hover {
  text-decoration: underline;
}

.account-guest-sub {
  font-size: 12px;
  color: var(--text-muted);
}

.account-guest-form {
  margin-top: 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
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

/* Flagship minimalist homepage (inspired by ref/5.png & ref/6.png) */
.home-stage {
  flex: 1;
  display: flex;
  align-items: stretch;
  justify-content: center;
  padding: 28px 64px 28px 28px;
  position: relative;
  overflow: hidden;
  background:
    radial-gradient(960px 540px at 22% 24%, rgba(58, 108, 128, 0.28), transparent 68%),
    radial-gradient(820px 520px at 78% 28%, rgba(84, 72, 134, 0.24), transparent 66%),
    radial-gradient(900px 460px at 52% 92%, rgba(196, 150, 96, 0.18), transparent 70%),
    linear-gradient(180deg, #10141c 0%, #151924 52%, #19181e 100%);
}

/* Soft vertical fluted glass light-pillars (ref/5.png aesthetic) */
.home-aurora-ribs {
  position: absolute;
  inset: 0;
  pointer-events: none;
  background-image: repeating-linear-gradient(
    90deg,
    rgba(255, 255, 255, 0.045) 0px,
    rgba(255, 255, 255, 0.01) 18px,
    rgba(0, 0, 0, 0.06) 34px,
    rgba(255, 255, 255, 0.03) 48px
  );
  mask-image: linear-gradient(180deg, rgba(0, 0, 0, 0.82) 0%, rgba(0, 0, 0, 0.95) 60%, rgba(0, 0, 0, 0.5) 100%);
}

.home-flagship {
  position: relative;
  z-index: 1;
  width: min(860px, 100%);
  min-height: calc(100vh - 108px);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: space-between;
  text-align: center;
  padding: 24px 0 8px 0;
}

.home-center-hero {
  margin: auto 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 18px;
}

.home-flagship-title {
  margin: 0;
  font-size: clamp(44px, 6.8vw, 72px);
  font-weight: 500;
  letter-spacing: 0.14em;
  line-height: 1.1;
  color: var(--text-primary);
  text-shadow: 0 6px 32px rgba(0, 0, 0, 0.28);
}

.home-flagship-slogan {
  margin: 0 0 10px 0;
  font-size: clamp(15px, 2vw, 20px);
  font-weight: 400;
  letter-spacing: 0.24em;
  color: var(--text-secondary);
}

.home-modes-grid {
  width: min(760px, 100%);
  margin-top: 10px;
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
}

.home-mode-card {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 20px 18px;
  border-radius: 14px;
  border: 1px solid var(--border-subtle);
  background: rgba(255, 255, 255, 0.045);
  backdrop-filter: blur(10px);
  color: var(--text-primary);
  text-align: left;
  cursor: pointer;
  transition:
    transform 0.2s cubic-bezier(0.22, 1, 0.36, 1),
    border-color 0.18s ease,
    background-color 0.18s ease,
    box-shadow 0.2s ease;
}

.home-mode-card.is-active {
  border-color: rgba(255, 255, 255, 0.34);
  background: rgba(255, 255, 255, 0.09);
  box-shadow: 0 14px 34px rgba(0, 0, 0, 0.24);
}

.home-mode-card.is-active:hover {
  transform: translateY(-3px);
  border-color: rgba(255, 255, 255, 0.58);
}

.home-mode-card.is-soon {
  opacity: 0.76;
}

.home-mode-card.is-soon:hover {
  opacity: 0.92;
  transform: translateY(-1px);
  border-color: var(--border-strong);
}

.home-mode-head {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.home-mode-name {
  font-size: 20px;
  font-weight: 600;
  letter-spacing: 0.06em;
  color: var(--text-primary);
}

.home-mode-badge {
  font-size: 11px;
  padding: 2px 8px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  white-space: nowrap;
}

.home-mode-badge.live {
  background: var(--bg-active);
  border-color: var(--border-strong);
  color: var(--text-primary);
}

.home-mode-badge.soon {
  background: var(--bg-hover);
  color: var(--text-muted);
}

.home-mode-desc {
  margin: 0;
  font-size: 13px;
  line-height: 1.5;
  color: var(--text-secondary);
}

.home-mode-action {
  margin-top: 4px;
  font-size: 12.5px;
  font-weight: 500;
  color: var(--text-muted);
}

.home-mode-action.primary {
  color: var(--text-primary);
}

.coming-soon-lobby {
  width: min(460px, 100%);
  padding: 36px 28px;
  border-radius: 16px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 14px;
}

.coming-soon-pill {
  font-size: 11px;
  letter-spacing: 0.1em;
  padding: 3px 12px;
  border-radius: 999px;
  background: var(--bg-hover);
  border: 1px solid var(--border-subtle);
  color: var(--text-secondary);
}

.coming-soon-desc {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.65;
  color: var(--text-secondary);
}

.coming-soon-actions {
  margin-top: 8px;
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
}

.coming-soon-actions .jieqi-card-cta {
  width: auto;
  min-width: 124px;
  padding: 0 20px;
}

.home-sub-meta {
  margin-top: 4px;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 12.5px;
  letter-spacing: 0.06em;
  color: var(--text-muted);
}

.home-meta-dot {
  opacity: 0.5;
}

.home-quick-link {
  border: none;
  background: transparent;
  padding: 2px 4px;
  color: var(--text-secondary);
  font-size: 12.5px;
  letter-spacing: 0.04em;
  cursor: pointer;
  transition: color 0.15s ease;
}

.home-quick-link:hover:not(:disabled) {
  color: var(--text-primary);
}

.home-quick-link:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.home-bottom-strip {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  padding-top: 20px;
}

.home-pillars {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  justify-content: center;
  gap: 10px;
  padding: 7px 18px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.05);
  border: 1px solid var(--border-subtle);
  backdrop-filter: blur(8px);
  font-size: 12px;
  letter-spacing: 0.08em;
  color: var(--text-secondary);
}

.home-pillar-sep {
  opacity: 0.35;
}

.home-footnote {
  font-size: 11px;
  letter-spacing: 0.08em;
  color: var(--text-muted);
  opacity: 0.85;
}

/* Jieqi intermediate lobby view */
.jieqi-lobby-stage {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 36px 80px 56px 28px;
}

.jieqi-lobby-inner {
  width: min(1080px, 100%);
  display: flex;
  flex-direction: column;
  gap: 24px;
}

.jieqi-lobby-header {
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
}

.jieqi-lobby-title {
  margin: 0;
  font-size: 28px;
  font-weight: 600;
  letter-spacing: 0.1em;
  color: var(--text-primary);
}

.jieqi-lobby-sub {
  margin: 0;
  font-size: 13px;
  letter-spacing: 0.08em;
  color: var(--text-muted);
}

.jieqi-mode-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 18px;
}

.jieqi-room-input {
  height: 36px;
  font-variant-numeric: tabular-nums;
  letter-spacing: 0.14em;
  text-align: center;
}

@media (max-width: 980px) {
  .jieqi-mode-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.pvp-postgame-stamp-layer {
  position: absolute;
  inset: 0;
  z-index: 6;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: space-between;
  padding: 12% 0;
  pointer-events: none;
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

.jieqi-mode-card {
  padding: 24px;
  border-radius: 14px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 18px;
  transition: border-color 0.18s ease, box-shadow 0.18s ease;
}

.jieqi-mode-card:hover {
  border-color: var(--border-strong);
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.14);
}

.jieqi-mode-card.is-soon {
  opacity: 0.78;
}

.jieqi-card-heading {
  flex: 1;
  min-width: 0;
}

.jieqi-card-title-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.jieqi-card-cta.is-coming-soon {
  border-color: var(--border-subtle);
  color: var(--text-muted);
  background: transparent;
}

.jieqi-card-top {
  display: flex;
  align-items: center;
  gap: 14px;
}

.jieqi-card-icon {
  width: 42px;
  height: 42px;
  border-radius: 10px;
  background: var(--bg-hover);
  border: 1px solid var(--border-subtle);
  color: var(--text-primary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.jieqi-card-icon svg {
  width: 20px;
  height: 20px;
}

.jieqi-card-title {
  margin: 0;
  font-size: 17px;
  font-weight: 600;
  color: var(--text-primary);
}

.jieqi-card-desc {
  margin: 3px 0 0 0;
  font-size: 12.5px;
  color: var(--text-muted);
}

.jieqi-option-group {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.jieqi-option-label {
  font-size: 11.5px;
  font-weight: 500;
  color: var(--text-muted);
  letter-spacing: 0.04em;
}

.jieqi-pill-row {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}

.jieqi-pill-row.two-col {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

.jieqi-pill-btn {
  height: 34px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-input);
  color: var(--text-secondary);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 0.14s ease, border-color 0.14s ease, color 0.14s ease;
}

.jieqi-pill-btn:hover {
  background: var(--bg-hover);
  color: var(--text-primary);
}

.jieqi-pill-btn.active {
  background: var(--bg-active);
  border-color: var(--border-strong);
  color: var(--text-primary);
}

.jieqi-elo-box {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding: 12px 14px;
  border-radius: 10px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
}

.jieqi-elo-label {
  font-size: 12px;
  color: var(--text-muted);
}

.jieqi-elo-value {
  font-size: 22px;
  font-weight: 700;
  color: var(--text-primary);
  font-variant-numeric: tabular-nums;
}

.jieqi-match-note {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.65;
  color: var(--text-secondary);
  flex: 1;
}

.jieqi-matching-status {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--bg-active);
  border: 1px solid var(--border-strong);
  font-size: 12.5px;
  color: var(--text-primary);
  flex: 1;
}

.matching-pulse-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--text-primary);
  animation: match-pulse 1.2s ease-in-out infinite;
  flex-shrink: 0;
}

@keyframes match-pulse {
  0%,
  100% {
    opacity: 0.35;
    transform: scale(0.85);
  }
  50% {
    opacity: 1;
    transform: scale(1.15);
  }
}

.jieqi-card-cta {
  margin-top: auto;
  height: 42px;
  border-radius: 9px;
  border: 1px solid var(--border-strong);
  background: transparent;
  color: var(--text-primary);
  font-size: 14px;
  font-weight: 600;
  letter-spacing: 0.06em;
  cursor: pointer;
  transition: background-color 0.15s ease, transform 0.15s ease, opacity 0.15s ease;
}

.jieqi-card-cta:hover:not(:disabled) {
  background: var(--bg-hover);
  transform: translateY(-1px);
}

.jieqi-card-cta.primary {
  border-color: transparent;
  background: var(--solid-bg);
  color: var(--solid-text);
}

.jieqi-card-cta.primary:hover:not(:disabled) {
  background: var(--solid-bg);
  opacity: 0.92;
}

.jieqi-card-cta.danger {
  border-color: rgba(217, 107, 99, 0.55);
  color: #e0766e;
}

.jieqi-card-cta:disabled {
  opacity: 0.42;
  cursor: not-allowed;
}

.jieqi-friend-bar {
  padding: 14px 18px;
  border-radius: 12px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.jieqi-friend-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.jieqi-friend-title {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-secondary);
}

.jieqi-friend-tabs {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

.jieqi-friend-tab {
  height: 30px;
  padding: 0 12px;
  border-radius: 7px;
  border: 1px solid var(--border-subtle);
  background: transparent;
  color: var(--text-secondary);
  font-size: 12.5px;
  cursor: pointer;
  transition: background-color 0.14s ease, border-color 0.14s ease, color 0.14s ease;
}

.jieqi-friend-tab:hover,
.jieqi-friend-tab.active {
  background: var(--bg-hover);
  border-color: var(--border-strong);
  color: var(--text-primary);
}

.jieqi-friend-form {
  display: flex;
  align-items: center;
  gap: 8px;
}

/* Seat ready pill (AI opponent auto-ready indicator) */
.seat-ready-pill {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border-radius: 999px;
  font-size: 10px;
  font-weight: 600;
  color: #5cc489;
  background: rgba(92, 196, 137, 0.14);
  border: 1px solid rgba(92, 196, 137, 0.32);
  flex-shrink: 0;
}

/* Board-center classical rice-paper ready panel + cinnabar "已准备" stamp (ref/4.jpg) */
.pve-ready-overlay {
  position: absolute;
  inset: 0;
  z-index: 8;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 14px;
  padding: 18px;
  border-radius: 6px;
  background: rgba(24, 18, 12, 0.18);
}

.pve-ready-card {
  width: min(82%, 410px);
  padding: 18px 20px 20px 20px;
  box-sizing: border-box;
  border-radius: 10px;
  background: linear-gradient(180deg, #f8f3e9 0%, #f1e9da 100%);
  border: 1.5px solid #c9b99d;
  box-shadow:
    inset 0 0 0 3px #f6f0e4,
    inset 0 0 0 4px rgba(186, 168, 138, 0.55),
    0 14px 34px rgba(24, 16, 8, 0.34);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 14px;
  color: #3a2d21;
}

.pve-ready-title-wrap {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 4px 22px;
  border-top: 1px solid #cdbda2;
  border-bottom: 1px solid #cdbda2;
  background: rgba(235, 224, 204, 0.42);
}

.pve-ready-title-diamond {
  width: 6px;
  height: 6px;
  background: #b7a280;
  transform: rotate(45deg);
}

.pve-ready-title {
  font-size: 17px;
  font-weight: 700;
  letter-spacing: 0.18em;
  color: #3b2d20;
}

.pve-ready-info {
  width: 100%;
  padding: 14px 16px;
  box-sizing: border-box;
  border-radius: 6px;
  background: rgba(226, 215, 195, 0.52);
  border: 1px solid rgba(196, 180, 152, 0.45);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
}

.pve-ready-line {
  font-size: 14px;
  font-weight: 500;
  letter-spacing: 0.04em;
  color: #463728;
}

.pve-ready-actions {
  width: min(82%, 410px);
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.pve-ready-btn {
  height: 40px;
  border-radius: 999px;
  font-size: 15px;
  font-weight: 600;
  letter-spacing: 0.12em;
  cursor: pointer;
  transition: transform 0.14s ease, filter 0.14s ease, opacity 0.14s ease;
}

.pve-ready-btn.start {
  border: 1.5px solid #262930;
  background: #1d1f24;
  color: #ffffff;
  box-shadow: 0 6px 16px rgba(18, 19, 22, 0.28);
}

.pve-ready-btn.back {
  border: 1.5px solid #afa495;
  background: linear-gradient(180deg, #efeae0 0%, #d4cab8 100%);
  color: #42362a;
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.72),
    0 6px 16px rgba(32, 20, 8, 0.24);
}

.pve-ready-btn:hover:not(:disabled) {
  transform: translateY(-1px);
  filter: brightness(1.03);
}

.pve-ready-btn:disabled {
  opacity: 0.7;
  cursor: default;
}

.pve-ready-stamp-slot {
  height: 52px;
  display: flex;
  align-items: center;
  justify-content: center;
}

.pve-ready-stamp {
  padding: 5px 22px;
  border-radius: 5px;
  border: 2.5px solid rgba(196, 52, 42, 0.88);
  box-shadow:
    inset 0 0 0 2px rgba(248, 241, 228, 0.45),
    inset 0 0 0 3.5px rgba(196, 52, 42, 0.65),
    0 4px 12px rgba(120, 20, 14, 0.22);
  background: rgba(206, 56, 44, 0.84);
  color: #fdf6ec;
  font-size: 20px;
  font-weight: 800;
  letter-spacing: 0.22em;
  text-indent: 0.22em;
  transform: rotate(-8deg);
  user-select: none;
}

.stamp-slam-enter-active {
  animation: stamp-slam 0.24s cubic-bezier(0.2, 0.9, 0.3, 1.15) forwards;
}

@keyframes stamp-slam {
  0% {
    opacity: 0;
    transform: rotate(-14deg) scale(1.75);
  }
  70% {
    opacity: 1;
    transform: rotate(-7deg) scale(0.94);
  }
  100% {
    opacity: 1;
    transform: rotate(-8deg) scale(1);
  }
}

.ready-fade-enter-active,
.ready-fade-leave-active {
  transition: opacity 0.22s ease;
}

.ready-fade-enter-from,
.ready-fade-leave-to {
  opacity: 0;
}

/* Full-screen ultra-minimalist frosted-glass asset preloader overlay */
.preload-overlay {
  position: fixed;
  inset: 0;
  z-index: 90;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  background: rgba(12, 13, 16, 0.54);
  backdrop-filter: blur(18px);
  -webkit-backdrop-filter: blur(18px);
}

.preload-minimal {
  width: min(260px, 78vw);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
}

.preload-label {
  font-size: 13px;
  font-weight: 500;
  letter-spacing: 0.08em;
  color: var(--text-primary);
  text-align: center;
  opacity: 0.9;
}

.preload-track {
  width: 100%;
  height: 3px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.14);
  overflow: hidden;
}

.preload-fill {
  height: 100%;
  border-radius: 999px;
  background: #ffffff;
  transition: width 0.16s ease-out;
}

.preload-error-text {
  font-size: 13.5px;
  font-weight: 500;
  line-height: 1.5;
  color: var(--text-primary);
  text-align: center;
}

.preload-actions {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  margin-top: 4px;
}

.preload-btn {
  min-width: 88px;
  height: 34px;
  padding: 0 16px;
  border-radius: 8px;
  border: 1px solid var(--border-strong);
  background: var(--bg-surface);
  color: var(--text-primary);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, opacity 0.15s ease;
}

.preload-btn:hover {
  background: var(--bg-hover);
}

.preload-btn.primary {
  background: var(--solid-bg);
  border-color: var(--solid-bg);
  color: var(--solid-text);
}

.preload-btn.primary:hover {
  opacity: 0.9;
}

.preload-percent {
  font-size: 13px;
  font-weight: 500;
  letter-spacing: 0.08em;
  color: var(--text-primary);
  font-variant-numeric: tabular-nums;
  opacity: 0.88;
}

.preload-fade-enter-active,
.preload-fade-leave-active {
  transition: opacity 0.24s ease;
}

.preload-fade-enter-from,
.preload-fade-leave-to {
  opacity: 0;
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

/* Compact transparent borderless top & bottom player bars matching sidebar */
.player-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 6px 4px;
  border-radius: 8px;
  background: transparent;
  border: none;
  box-shadow: none;
}

.player-bar.active .avatar-circle {
  box-shadow: 0 0 0 2px var(--border-strong), 0 2px 8px rgba(0, 0, 0, 0.32);
}

.player-bar.active .player-name {
  font-weight: 600;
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
  overflow: hidden;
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

.avatar-circle.has-img {
  padding: 0;
  background: transparent;
}

.avatar-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.avatar-circle[data-side='1'] {
  border-color: rgba(194, 85, 74, 0.72);
}

.avatar-circle[data-side='2'] {
  border-color: var(--border-strong);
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

/* Dedicated minimalist transparent borderless board-right toolbar */
.board-toolbar {
  width: 66px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 6px;
  padding: 8px 4px;
  border-radius: 10px;
  background: transparent;
  border: none;
  box-shadow: none;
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

.ai-skin-wrap {
  position: relative;
  display: flex;
  flex-direction: column;
}

.ai-skin-wrap .tool-btn {
  width: 100%;
}

.ai-skin-popover {
  position: absolute;
  right: calc(100% + 10px);
  top: 50%;
  transform: translateY(-50%);
  width: 210px;
  padding: 10px;
  border-radius: 10px;
  background: var(--bg-drawer);
  border: 1px solid var(--border-strong);
  box-shadow: 0 16px 38px rgba(0, 0, 0, 0.36);
  backdrop-filter: blur(14px);
  z-index: 45;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ai-skin-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-primary);
  padding: 0 2px;
}

.ai-skin-close {
  width: 22px;
  height: 22px;
  border: none;
  border-radius: 5px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 16px;
  line-height: 1;
  cursor: pointer;
}

.ai-skin-close:hover {
  background: var(--bg-hover);
  color: var(--text-primary);
}

.ai-skin-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-height: 240px;
  overflow-y: auto;
}

.ai-skin-option {
  width: 100%;
  padding: 6px 8px;
  border-radius: 7px;
  border: 1px solid transparent;
  background: transparent;
  color: var(--text-primary);
  display: flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  text-align: left;
  transition: background-color 0.14s ease, border-color 0.14s ease;
}

.ai-skin-option:hover {
  background: var(--bg-hover);
}

.ai-skin-option.active {
  background: var(--bg-active);
  border-color: var(--border-strong);
}

.ai-skin-thumb {
  width: 28px;
  height: 28px;
  border-radius: 50%;
  object-fit: contain;
  flex-shrink: 0;
}

.ai-skin-name {
  flex: 1;
  font-size: 12px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ai-skin-check {
  font-size: 12px;
  color: var(--text-primary);
  font-weight: 700;
}

.chat-popover-wrap {
  position: relative;
  display: flex;
  flex-direction: column;
}

.chat-popover-wrap .tool-btn {
  width: 100%;
}

.chat-btn-icon-wrap {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.chat-unread-badge {
  position: absolute;
  top: -6px;
  right: -10px;
  min-width: 15px;
  height: 15px;
  padding: 0 4px;
  border-radius: 999px;
  background: #ef4444;
  color: #ffffff;
  font-size: 9.5px;
  font-weight: 700;
  line-height: 15px;
  text-align: center;
  box-shadow: 0 1px 4px rgba(0, 0, 0, 0.35);
  pointer-events: none;
}

.chat-popover {
  position: absolute;
  left: calc(100% + 10px);
  top: 50%;
  transform: translateY(-50%);
  width: 300px;
  height: 420px;
  max-height: 70vh;
  padding: 10px;
  border-radius: 12px;
  background: var(--bg-drawer);
  border: 1px solid var(--border-strong);
  box-shadow: 0 16px 38px rgba(0, 0, 0, 0.36);
  backdrop-filter: blur(16px);
  -webkit-backdrop-filter: blur(16px);
  z-index: 50;
  display: flex;
  flex-direction: column;
  gap: 8px;
  box-sizing: border-box;
}

.chat-popover-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-primary);
  padding: 0 2px 4px;
  border-bottom: 1px solid var(--border-subtle);
  flex-shrink: 0;
}

.chat-popover-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.chat-pop-enter-active,
.chat-pop-leave-active {
  transition: opacity 0.14s ease, transform 0.14s ease;
}

.chat-pop-enter-from,
.chat-pop-leave-to {
  opacity: 0;
  transform: translateY(-50%) scale(0.97);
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
  background: transparent;
  border: none;
  box-shadow: none;
  backdrop-filter: none;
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
  scrollbar-width: thin;
  scrollbar-color: rgba(255, 255, 255, 0.14) transparent;
}

.drawer-body::-webkit-scrollbar,
.wp-grid-scroll::-webkit-scrollbar {
  width: 5px;
  height: 5px;
}

.drawer-body::-webkit-scrollbar-track,
.wp-grid-scroll::-webkit-scrollbar-track {
  background: transparent;
}

.drawer-body::-webkit-scrollbar-thumb,
.wp-grid-scroll::-webkit-scrollbar-thumb {
  background: rgba(255, 255, 255, 0.14);
  border-radius: 999px;
}

.drawer-body::-webkit-scrollbar-thumb:hover,
.wp-grid-scroll::-webkit-scrollbar-thumb:hover {
  background: rgba(255, 255, 255, 0.26);
}

.drawer-desc {
  margin: 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--text-secondary);
}

.drawer-empty-state {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 180px;
  font-size: 14px;
  color: var(--text-muted);
  letter-spacing: 0.08em;
  user-select: none;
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

.pve-stats-card {
  display: flex;
  flex-direction: column;
  gap: 7px;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
  font-size: 12px;
}

.pve-stats-title {
  font-size: 11px;
  font-weight: 600;
  color: var(--text-muted);
  letter-spacing: 0.04em;
  margin-bottom: 1px;
}

.pve-stats-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.pve-tier-label {
  color: var(--text-secondary);
  font-weight: 500;
}

.pve-tier-nums {
  color: var(--text-primary);
  font-variant-numeric: tabular-nums;
}

.profile-edit-card {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px;
  border-radius: 8px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
}

.rename-row {
  display: flex;
  align-items: center;
  gap: 6px;
}

.rename-row .field-input {
  flex: 1;
  height: 30px;
  font-size: 12px;
}

/* Replay playback control bar below board (borderless & transparent) */
.replay-bar {
  margin-top: 2px;
  padding: 6px 2px;
  border-radius: 0;
  background: transparent;
  border: none;
  box-shadow: none;
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.replay-bar .ghost-btn {
  background: transparent;
  border-color: transparent;
}

.replay-bar .ghost-btn:hover:not(:disabled) {
  background: var(--bg-hover);
  border-color: var(--border-subtle);
}

.replay-bar-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 12px;
}

.replay-bar-title {
  font-weight: 600;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.replay-step-badge {
  font-size: 11px;
  color: var(--text-secondary);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}

.compact-exit {
  height: 24px;
  padding: 0 8px;
  font-size: 11px;
}

.replay-bar-controls {
  display: flex;
  align-items: center;
  gap: 6px;
}

.replay-slider {
  flex: 1;
  min-width: 60px;
  height: 18px;
  -webkit-appearance: none;
  appearance: none;
  background: transparent;
  cursor: pointer;
}

.replay-slider::-webkit-slider-runnable-track {
  height: 4px;
  border-radius: 999px;
  background: var(--border-strong);
}

.replay-slider::-webkit-slider-thumb {
  -webkit-appearance: none;
  appearance: none;
  width: 14px;
  height: 14px;
  margin-top: -5px;
  border-radius: 50%;
  background: #ffffff;
  border: 1px solid rgba(0, 0, 0, 0.22);
  box-shadow: 0 1px 4px rgba(0, 0, 0, 0.35);
  transition: transform 0.14s ease, box-shadow 0.14s ease;
}

.replay-slider::-webkit-slider-thumb:hover {
  transform: scale(1.12);
  box-shadow: 0 2px 6px rgba(0, 0, 0, 0.42);
}

.replay-slider::-moz-range-track {
  height: 4px;
  border-radius: 999px;
  background: var(--border-strong);
}

.replay-slider::-moz-range-thumb {
  width: 14px;
  height: 14px;
  border-radius: 50%;
  background: #ffffff;
  border: 1px solid rgba(0, 0, 0, 0.22);
  box-shadow: 0 1px 4px rgba(0, 0, 0, 0.35);
  transition: transform 0.14s ease, box-shadow 0.14s ease;
}

.replay-slider::-moz-range-thumb:hover {
  transform: scale(1.12);
  box-shadow: 0 2px 6px rgba(0, 0, 0, 0.42);
}

.replay-bar-analysis {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  padding-top: 2px;
  border-top: none;
  font-size: 12px;
}

.replay-analysis-info {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  color: var(--text-secondary);
}

.replay-analysis-info strong {
  color: #38bdf8;
}

.replay-analysis-btns {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.replay-analyzing-hint {
  color: var(--text-muted);
  font-size: 11.5px;
}

.replay-analysis-progress {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding-top: 2px;
}

.replay-analysis-progress-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 11px;
  color: var(--text-secondary);
  font-variant-numeric: tabular-nums;
}

.replay-analysis-progress-track {
  width: 100%;
  height: 4px;
  border-radius: 999px;
  background: var(--border-subtle);
  overflow: hidden;
}

.replay-analysis-progress-fill {
  height: 100%;
  border-radius: 999px;
  background: linear-gradient(90deg, #38bdf8, #22c55e);
  transition: width 0.25s ease;
}

/* Saved replays list inside drawer */
.replay-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.replay-card {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 9px 10px;
  border-radius: 8px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
  transition: border-color 0.14s ease, background-color 0.14s ease;
}

.replay-card:hover,
.replay-card.active {
  border-color: var(--border-strong);
  background: var(--bg-hover);
}

.replay-card-main {
  flex: 1;
  min-width: 0;
  cursor: pointer;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.replay-card-top {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
}

.replay-result-tag {
  font-size: 10px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 4px;
  background: var(--bg-active);
  color: var(--text-secondary);
  flex-shrink: 0;
}

.replay-result-tag.win {
  background: rgba(108, 154, 118, 0.22);
  color: #7ec48c;
}

.replay-result-tag.loss {
  background: rgba(201, 88, 79, 0.2);
  color: #e07a72;
}

.replay-opp {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-primary);
}

.replay-tier {
  font-size: 10px;
  color: var(--text-muted);
  flex-shrink: 0;
}

.replay-card-meta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 11px;
  color: var(--text-muted);
}

.replay-del-btn {
  width: 24px;
  height: 24px;
  border: none;
  border-radius: 5px;
  background: transparent;
  color: var(--text-muted);
  font-size: 16px;
  line-height: 1;
  cursor: pointer;
  flex-shrink: 0;
}

.replay-del-btn:hover {
  background: var(--bg-hover);
  color: var(--text-primary);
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

.chat-empty-state {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px 16px;
  border-radius: 8px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
  color: var(--text-muted);
  font-size: 12px;
  text-align: center;
}

.chat-feed {
  flex: 1;
  list-style: none;
  margin: 0;
  padding: 12px 10px;
  overflow-y: auto;
  border-radius: 8px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.chat-msg-row {
  display: flex;
  align-items: flex-start;
  gap: 8px;
}

.chat-msg-row.is-self {
  flex-direction: row-reverse;
}

.chat-avatar {
  width: 30px;
  height: 30px;
  border-radius: 50%;
  overflow: hidden;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--bg-hover);
  border: 1px solid var(--border-strong);
  color: var(--text-primary);
  font-size: 12px;
  font-weight: 600;
}

.chat-avatar-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.chat-bubble-col {
  max-width: calc(100% - 42px);
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 3px;
}

.chat-msg-row.is-self .chat-bubble-col {
  align-items: flex-end;
}

.chat-sender-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
  color: var(--text-muted);
}

.chat-msg-row.is-self .chat-sender-meta {
  flex-direction: row-reverse;
}

.chat-sender-name {
  color: var(--text-secondary);
  font-weight: 500;
}

.chat-meta {
  color: var(--text-muted);
  font-size: 10px;
}

.chat-bubble {
  padding: 7px 11px;
  border-radius: 10px;
  border-top-left-radius: 3px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  color: var(--text-primary);
  font-size: 12.5px;
  line-height: 1.5;
  word-break: break-word;
}

.chat-msg-row.is-self .chat-bubble {
  border-top-left-radius: 10px;
  border-top-right-radius: 3px;
  background: var(--bg-active);
  border-color: var(--border-strong);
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

.shop-thumb.item-thumb {
  width: 40px;
  height: 40px;
  border-radius: 8px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: var(--bg-hover);
  border: 1px solid var(--border-subtle);
  color: var(--text-primary);
}

.shop-thumb.item-thumb svg {
  width: 22px;
  height: 22px;
}

.shop-info {
  flex: 1;
  min-width: 0;
}

.shop-name-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.shop-name {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-primary);
}

.shop-owned-badge {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border-radius: 999px;
  font-size: 10.5px;
  font-weight: 500;
  color: var(--text-secondary);
  background: var(--bg-hover);
  border: 1px solid var(--border-subtle);
  white-space: nowrap;
}

.shop-price {
  font-size: 11px;
  color: var(--text-muted);
  margin-top: 2px;
}

.shop-desc {
  font-size: 11px;
  line-height: 1.4;
  color: var(--text-muted);
  margin-top: 2px;
}

.shop-action {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  flex-shrink: 0;
  width: 72px;
}

.shop-action .ghost-btn,
.shop-action .solid-btn.compact,
.shop-action .equipped-text,
.shop-action .owned-status-text {
  width: 72px;
  height: 28px;
  padding: 0;
  box-sizing: border-box;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  text-align: center;
}

.equipped-text {
  font-size: 12px;
  color: var(--text-secondary);
  white-space: nowrap;
}

.owned-status-text {
  font-size: 12px;
  color: var(--text-muted);
  white-space: nowrap;
  user-select: none;
}

.account-rename-info {
  margin: 6px 0 0;
  font-size: 11.5px;
  line-height: 1.45;
  color: var(--text-muted);
}

@media (max-width: 780px) {
  .nav-bar {
    height: 46px;
    padding: 0 10px;
    gap: 6px;
  }
  .nav-left {
    gap: 8px;
  }
  .brand {
    font-size: 13px;
  }
  .mode-nav {
    gap: 3px;
  }
  .nav-btn {
    height: 28px;
    padding: 0 8px;
    font-size: 12px;
  }
  .nav-account-wrap {
    --popover-w: min(296px, calc(100vw - 20px));
  }
  .account-popover {
    top: 48px;
  }
  .update-bar {
    flex-wrap: wrap;
    gap: 6px 10px;
    padding: 6px 10px;
    text-align: center;
  }
  .home-stage {
    padding: 20px 16px 84px 16px;
  }
  .home-modes-grid {
    grid-template-columns: 1fr;
    gap: 10px;
  }
  .jieqi-lobby-stage {
    padding: 20px 14px 86px 14px;
    align-items: flex-start;
  }
  .jieqi-mode-grid {
    grid-template-columns: 1fr;
    gap: 14px;
  }
  .pve-ready-card,
  .pve-ready-actions {
    width: min(90%, 360px);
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
  .player-bar {
    padding: 5px 8px;
    gap: 8px;
  }
  .captured-mini {
    width: 24px;
    height: 24px;
  }
  .captured-strip {
    min-height: 24px;
    gap: 2px;
  }
  .board-toolbar {
    width: 100%;
    max-width: min(560px, calc(100vw - 16px));
    box-sizing: border-box;
    flex-direction: row;
    flex-wrap: wrap;
    justify-content: center;
    padding: 6px 6px;
    gap: 4px;
  }
  .difficulty-group {
    flex-direction: row;
    align-items: center;
    gap: 3px;
  }
  .toolbar-divider {
    width: 1px;
    height: 22px;
    margin: 0 2px;
  }
  .tool-btn {
    min-width: 44px;
    padding: 5px 6px;
    font-size: 10.5px;
  }
  .ai-skin-popover {
    right: auto;
    left: 50%;
    top: auto;
    bottom: calc(100% + 8px);
    transform: translateX(-50%);
    width: min(220px, calc(100vw - 24px));
  }
  .chat-popover {
    position: fixed;
    left: 50%;
    right: auto;
    top: auto;
    bottom: 70px;
    transform: translateX(-50%);
    width: min(320px, calc(100vw - 24px));
    height: min(380px, 60vh);
    max-height: 60vh;
  }
  .chat-pop-enter-from,
  .chat-pop-leave-to {
    transform: translateX(-50%) scale(0.97);
  }
  .replay-bar-controls {
    flex-wrap: wrap;
  }
  /* Mobile bottom dock for right sidebar */
  .vector-sidebar {
    position: fixed;
    left: 0;
    right: 0;
    top: auto;
    bottom: 0;
    transform: none;
    flex-direction: row;
    justify-content: space-around;
    align-items: center;
    gap: 2px;
    padding: 4px 6px calc(4px + env(safe-area-inset-bottom, 0px));
    background: var(--bg-nav);
    border-top: 1px solid var(--border-subtle);
    backdrop-filter: blur(12px);
    z-index: 35;
  }
  .rail-item {
    flex: 1;
    width: auto;
    padding: 5px 2px;
    font-size: 10px;
    gap: 2px;
  }
  .rail-item svg {
    width: 18px;
    height: 18px;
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

@media (max-width: 480px) {
  .brand {
    font-size: 12px;
    letter-spacing: 0.01em;
  }
  .nav-btn {
    padding: 0 6px;
    font-size: 11.5px;
  }
  .nav-hint {
    display: none;
  }
  .clock-area {
    font-size: 11px;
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
  width: min(380px, 92vw);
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

.app-root.has-battle-wallpaper .player-name,
.app-root.has-battle-wallpaper .clock-area,
.app-root.has-battle-wallpaper .status-line,
.app-root.has-battle-wallpaper .replay-bar-title,
.app-root.has-battle-wallpaper .replay-step-badge,
.app-root.has-battle-wallpaper .replay-analysis-info,
.app-root.has-battle-wallpaper .replay-bar .ghost-btn,
.app-root.has-battle-wallpaper .board-toolbar .tool-btn,
.app-root.has-battle-wallpaper .board-toolbar .diff-pill,
.app-root.has-battle-wallpaper .board-toolbar .toolbar-group-label,
.app-root.has-battle-wallpaper .vector-sidebar .rail-item {
  text-shadow: 0 1px 3px rgba(0, 0, 0, 0.78), 0 0 8px rgba(0, 0, 0, 0.45);
}

.app-root.has-battle-wallpaper .board-toolbar .tool-btn svg,
.app-root.has-battle-wallpaper .vector-sidebar .rail-item svg {
  filter: drop-shadow(0 1px 2px rgba(0, 0, 0, 0.72));
}

.app-root.has-battle-wallpaper .avatar-circle {
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.36);
}

@media (max-width: 1280px) and (min-width: 781px) {
  .chat-popover {
    left: auto;
    right: calc(100% + 10px);
  }
}

.nav-bar.is-battle-nav {
  background: rgba(15, 18, 26, 0.14);
  backdrop-filter: blur(10px);
  -webkit-backdrop-filter: blur(10px);
  border-bottom-color: rgba(255, 255, 255, 0.06);
}

/* iTab-style right-click context menu */
.wallpaper-context-menu {
  box-sizing: border-box;
  position: fixed;
  z-index: 120;
  width: 196px;
  padding: 5px;
  border-radius: 10px;
  background: rgba(20, 22, 27, 0.9);
  backdrop-filter: blur(18px);
  -webkit-backdrop-filter: blur(18px);
  border: 1px solid rgba(255, 255, 255, 0.12);
  box-shadow: 0 14px 36px rgba(0, 0, 0, 0.45);
  color: #eef0f4;
  display: flex;
  flex-direction: column;
  gap: 2px;
  user-select: none;
}

.wallpaper-context-menu *,
.wallpaper-context-menu *::before,
.wallpaper-context-menu *::after {
  box-sizing: border-box;
}

.wp-ctx-row {
  width: 100%;
  min-width: 0;
  min-height: 32px;
  padding: 5px 8px;
  border: none;
  border-radius: 7px;
  background: transparent;
  color: inherit;
  font-size: 12px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  cursor: pointer;
  text-align: left;
  transition: background-color 0.14s ease;
}

.wp-ctx-row:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.1);
}

.wp-ctx-row:disabled {
  opacity: 0.42;
  cursor: not-allowed;
}

.wp-ctx-label {
  flex: 1;
  min-width: 0;
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.wp-ctx-inline-actions {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}

.wp-ctx-divider {
  height: 1px;
  margin: 3px 5px;
  background: rgba(255, 255, 255, 0.08);
}

.wp-ctx-slider-row {
  width: 100%;
  min-width: 0;
  padding: 5px 8px 6px;
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.wp-ctx-slider-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  font-size: 11.5px;
  color: #cfd4df;
}

.wp-ctx-slider-val {
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  color: #9fa6b4;
  flex-shrink: 0;
}

.wp-opacity-slider {
  width: 100%;
  height: 4px;
  margin: 2px 0 0;
  border-radius: 999px;
  accent-color: #3b82f6;
  cursor: pointer;
}

.wp-ctx-icon-btn {
  width: 24px;
  height: 24px;
  border: none;
  border-radius: 6px;
  background: rgba(255, 255, 255, 0.1);
  color: #eef0f4;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: background-color 0.14s ease, transform 0.12s ease;
}

.wp-ctx-icon-btn:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.2);
}

.wp-ctx-icon-btn:disabled {
  opacity: 0.35;
  cursor: not-allowed;
}

.wp-ctx-icon-btn.favorited {
  color: #f43f5e;
  background: rgba(244, 63, 94, 0.16);
}

.wp-ctx-icon-btn.favorited:hover:not(:disabled) {
  background: rgba(244, 63, 94, 0.24);
}

.wp-ctx-icon-btn svg,
.wp-ctx-trailing-icon {
  width: 13.5px;
  height: 13.5px;
  flex-shrink: 0;
}

.wp-ctx-kbd {
  font-size: 10px;
  padding: 1px 5px;
  border-radius: 4px;
  background: rgba(255, 255, 255, 0.08);
  color: #b7bcc6;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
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

/* iTab-style Wallpaper Gallery modal */
.wallpaper-modal-backdrop {
  position: fixed;
  inset: 0;
  z-index: 130;
  background: rgba(8, 10, 14, 0.62);
  backdrop-filter: blur(6px);
  -webkit-backdrop-filter: blur(6px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
}

.wallpaper-modal {
  width: min(940px, 94vw);
  height: min(620px, 86vh);
  border-radius: 16px;
  overflow: hidden;
  display: flex;
  background: rgba(21, 23, 28, 0.94);
  border: 1px solid rgba(255, 255, 255, 0.12);
  box-shadow: 0 24px 64px rgba(0, 0, 0, 0.58);
  color: #eceff4;
}

.wp-sidebar {
  width: 172px;
  flex-shrink: 0;
  padding: 18px 12px 14px;
  background: rgba(13, 15, 19, 0.72);
  border-right: 1px solid rgba(255, 255, 255, 0.08);
  display: flex;
  flex-direction: column;
}

.wp-sidebar-title {
  font-size: 18px;
  font-weight: 700;
  letter-spacing: 0.02em;
  padding: 2px 10px 16px;
  color: #f4f6fa;
}

.wp-tab-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  flex: 1;
}

.wp-tab-btn {
  width: 100%;
  height: 38px;
  padding: 0 12px;
  border: none;
  border-radius: 9px;
  background: transparent;
  color: #b0b6c2;
  font-size: 13.5px;
  font-weight: 500;
  display: flex;
  align-items: center;
  gap: 10px;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.wp-tab-btn:hover {
  background: rgba(255, 255, 255, 0.07);
  color: #f3f5f9;
}

.wp-tab-btn.active {
  background: rgba(255, 255, 255, 0.13);
  color: #ffffff;
}

.wp-tab-icon {
  width: 16px;
  height: 16px;
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.wp-tab-letter {
  font-size: 13px;
  font-weight: 800;
  font-family: system-ui, sans-serif;
}

.wp-sidebar-settings {
  padding: 12px 6px 12px;
  border-top: 1px solid rgba(255, 255, 255, 0.08);
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.wp-sidebar-settings-title {
  font-size: 11px;
  font-weight: 600;
  letter-spacing: 0.04em;
  color: #8b93a2;
}

.wp-sidebar-slider-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  font-size: 12.5px;
  color: #d6dbe4;
}

.wp-sidebar-slider-val {
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  color: #9aa1ae;
}

.wp-sidebar-footer {
  padding-top: 12px;
  border-top: 1px solid rgba(255, 255, 255, 0.08);
}

.wp-reset-btn {
  width: 100%;
  height: 34px;
  border-radius: 8px;
  border: 1px solid rgba(255, 255, 255, 0.14);
  background: rgba(255, 255, 255, 0.05);
  color: #d6dbe4;
  font-size: 12.5px;
  cursor: pointer;
  transition: background-color 0.15s ease;
}

.wp-reset-btn:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.12);
}

.wp-reset-btn:disabled {
  opacity: 0.38;
  cursor: not-allowed;
}

.wp-content {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}

.wp-topbar {
  padding: 14px 16px 10px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.07);
}

.wp-filters {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
}

.wp-pill-group,
.wp-sort-group {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.wp-pill-btn,
.wp-sort-btn {
  height: 28px;
  padding: 0 12px;
  border-radius: 999px;
  border: 1px solid rgba(255, 255, 255, 0.1);
  background: rgba(255, 255, 255, 0.06);
  color: #c8cdd8;
  font-size: 12.5px;
  cursor: pointer;
  transition: background-color 0.14s ease, color 0.14s ease, border-color 0.14s ease;
}

.wp-pill-btn:hover,
.wp-sort-btn:hover:not(:disabled) {
  background: rgba(255, 255, 255, 0.13);
  color: #ffffff;
}

.wp-pill-btn.active,
.wp-sort-btn.active {
  background: #2f7df6;
  border-color: #2f7df6;
  color: #ffffff;
}

.wp-batch-btn:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.wp-topbar-hint {
  font-size: 12.5px;
  color: #9aa1ae;
}

.wp-close-btn {
  width: 30px;
  height: 30px;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: #9fa6b4;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 0.14s ease, color 0.14s ease;
}

.wp-close-btn:hover {
  background: rgba(255, 255, 255, 0.1);
  color: #ffffff;
}

.wp-close-btn svg {
  width: 17px;
  height: 17px;
}

.wp-grid-scroll {
  flex: 1;
  overflow-y: auto;
  padding: 14px 16px 18px;
  scrollbar-width: thin;
  scrollbar-color: rgba(255, 255, 255, 0.14) transparent;
}

.wp-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
}

.wp-card {
  position: relative;
  aspect-ratio: 16 / 10;
  border-radius: 10px;
  overflow: hidden;
  background: rgba(255, 255, 255, 0.06);
  border: 2px solid transparent;
  cursor: pointer;
  transition: border-color 0.16s ease, box-shadow 0.16s ease;
}

.wp-card.active {
  border-color: #3b82f6;
  box-shadow: 0 0 0 2px rgba(59, 130, 246, 0.35);
}

.wp-card-img,
.wp-card-solid {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
  transition: transform 0.25s ease;
}

.wp-card:hover .wp-card-img,
.wp-card:hover .wp-card-solid {
  transform: scale(1.06);
}

.wp-active-badge {
  position: absolute;
  top: 7px;
  left: 7px;
  padding: 2px 7px;
  border-radius: 999px;
  background: rgba(47, 125, 246, 0.92);
  color: #ffffff;
  font-size: 11px;
  font-weight: 600;
  z-index: 2;
}

.wp-card-fav-btn {
  position: absolute;
  top: 7px;
  right: 7px;
  width: 26px;
  height: 26px;
  border: none;
  border-radius: 50%;
  background: rgba(20, 22, 27, 0.68);
  backdrop-filter: blur(6px);
  color: #f3f5f9;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  z-index: 2;
  opacity: 0;
  transition: opacity 0.16s ease, background-color 0.14s ease, color 0.14s ease, transform 0.12s ease;
}

.wp-card:hover .wp-card-fav-btn,
.wp-card-fav-btn:focus-visible,
.wp-card-fav-btn.favorited {
  opacity: 1;
}

.wp-card-fav-btn:hover {
  background: rgba(20, 22, 27, 0.88);
  transform: scale(1.06);
}

.wp-card-fav-btn.favorited {
  color: #f43f5e;
  background: rgba(20, 22, 27, 0.78);
}

.wp-card-fav-btn svg {
  width: 14px;
  height: 14px;
}

.wp-card-overlay {
  position: absolute;
  inset: auto 0 0 0;
  padding: 20px 8px 7px;
  background: linear-gradient(to top, rgba(0, 0, 0, 0.72), transparent);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  opacity: 0;
  transition: opacity 0.18s ease;
}

.wp-card:hover .wp-card-overlay,
.wp-card.active .wp-card-overlay {
  opacity: 1;
}

.wp-card-title {
  font-size: 11.5px;
  color: #f3f5f9;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.wp-card-dl-btn {
  width: 24px;
  height: 24px;
  border: none;
  border-radius: 6px;
  background: rgba(20, 22, 27, 0.76);
  color: #f3f5f9;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 0.14s ease;
}

.wp-card-dl-btn:hover {
  background: rgba(47, 125, 246, 0.92);
}

.wp-card-dl-btn svg {
  width: 13px;
  height: 13px;
}

.wp-skeleton-card {
  cursor: default;
  background: linear-gradient(
    90deg,
    rgba(255, 255, 255, 0.05) 25%,
    rgba(255, 255, 255, 0.11) 50%,
    rgba(255, 255, 255, 0.05) 75%
  );
  background-size: 200% 100%;
  animation: wp-shimmer 1.25s infinite linear;
}

@keyframes wp-shimmer {
  0% {
    background-position: 200% 0;
  }
  100% {
    background-position: -200% 0;
  }
}

.wp-error-state {
  min-height: 220px;
  margin: 16px auto;
  max-width: 420px;
  padding: 24px 28px;
  border-radius: 12px;
  background: rgba(239, 68, 68, 0.12);
  border: 1px solid rgba(248, 113, 113, 0.32);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 14px;
  text-align: center;
  color: #f8fafc;
}

.wp-error-text {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.5;
  color: #fef2f2;
}

.wp-retry-btn {
  height: 32px;
  padding: 0 18px;
  border-radius: 8px;
  border: 1px solid rgba(255, 255, 255, 0.28);
  background: rgba(255, 255, 255, 0.14);
  color: #ffffff;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 0.14s ease, border-color 0.14s ease;
}

.wp-retry-btn:hover {
  background: rgba(255, 255, 255, 0.24);
  border-color: rgba(255, 255, 255, 0.4);
}

.wp-empty-fav {
  min-height: 240px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  color: #8f96a4;
  text-align: center;
  padding: 24px 16px;
}

.wp-empty-fav-icon {
  width: 44px;
  height: 44px;
  color: rgba(255, 255, 255, 0.24);
  margin-bottom: 4px;
}

.wp-empty-fav-title {
  margin: 0;
  font-size: 14px;
  font-weight: 500;
  color: #b4bac6;
}

.wp-empty-fav-sub {
  margin: 0;
  font-size: 12px;
  color: #7e8694;
}

.wp-grid-footer {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 14px;
  margin-top: 18px;
  padding: 6px 0 4px;
  font-size: 12px;
  color: rgba(255, 255, 255, 0.42);
  user-select: none;
}

.wp-loading-more-text {
  color: rgba(255, 255, 255, 0.56);
  letter-spacing: 0.04em;
}

.wp-end-divider::before,
.wp-end-divider::after {
  content: '';
  flex: 1;
  height: 1px;
  background: rgba(255, 255, 255, 0.1);
}

.modal-fade-enter-active,
.modal-fade-leave-active {
  transition: opacity 0.16s ease;
}

.modal-fade-enter-from,
.modal-fade-leave-to {
  opacity: 0;
}

/* Chat Emoji Picker popover */
.chat-compose {
  position: relative;
}

.emoji-trigger-btn {
  width: 34px;
  height: 34px;
  padding: 0;
  border-radius: 7px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-input);
  font-size: 17px;
  line-height: 1;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 0.14s ease, border-color 0.14s ease;
}

.emoji-trigger-btn:hover:not(:disabled),
.emoji-trigger-btn.active {
  background: var(--bg-hover);
  border-color: var(--border-strong);
}

.emoji-trigger-btn:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.emoji-popover {
  position: absolute;
  left: 0;
  right: 0;
  bottom: calc(100% + 8px);
  z-index: 45;
  padding: 8px;
  border-radius: 10px;
  background: var(--bg-drawer);
  backdrop-filter: blur(16px);
  -webkit-backdrop-filter: blur(16px);
  border: 1px solid var(--border-strong);
  box-shadow: 0 12px 28px rgba(0, 0, 0, 0.34);
}

.emoji-tabs {
  display: flex;
  gap: 4px;
  margin-bottom: 8px;
  padding-bottom: 6px;
  border-bottom: 1px solid var(--border-subtle);
}

.emoji-tab-btn {
  flex: 1;
  height: 26px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 0.14s ease, color 0.14s ease;
}

.emoji-tab-btn.active {
  background: var(--bg-active);
  color: var(--text-primary);
}

.emoji-grid {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  gap: 2px;
}

.emoji-cell-btn {
  height: 32px;
  border: none;
  border-radius: 6px;
  background: transparent;
  font-size: 18px;
  line-height: 1;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: background-color 0.12s ease, transform 0.12s ease;
}

.emoji-cell-btn:hover {
  background: var(--bg-hover);
  transform: scale(1.14);
}

.emoji-phrase-list {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 5px;
  max-height: 176px;
  overflow-y: auto;
}

.emoji-phrase-btn {
  padding: 6px 8px;
  border-radius: 7px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-input);
  color: var(--text-primary);
  font-size: 12px;
  text-align: left;
  cursor: pointer;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  transition: background-color 0.12s ease, border-color 0.12s ease;
}

.emoji-phrase-btn:hover {
  background: var(--bg-hover);
  border-color: var(--border-strong);
}

.emoji-pop-enter-active,
.emoji-pop-leave-active {
  transition: opacity 0.12s ease, transform 0.12s ease;
}

.emoji-pop-enter-from,
.emoji-pop-leave-to {
  opacity: 0;
  transform: translateY(6px);
}

@media (max-width: 780px) {
  .wallpaper-modal {
    flex-direction: column;
    height: min(86vh, 660px);
  }
  .wp-sidebar {
    width: 100%;
    padding: 12px;
    border-right: none;
    border-bottom: 1px solid rgba(255, 255, 255, 0.08);
    flex-direction: row;
    align-items: center;
    gap: 10px;
  }
  .wp-sidebar-title {
    padding: 0;
    font-size: 15px;
  }
  .wp-tab-list {
    flex-direction: row;
    overflow-x: auto;
  }
  .wp-tab-btn {
    width: auto;
    height: 32px;
    padding: 0 10px;
    white-space: nowrap;
  }
  .wp-sidebar-settings,
  .wp-sidebar-footer {
    display: none;
  }
  .wp-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.auth-stage {
  position: relative;
  flex: 1;
  min-height: calc(100vh - 54px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 28px 16px 40px;
  overflow-y: auto;
}

.auth-card {
  position: relative;
  z-index: 1;
  width: min(400px, 100%);
  padding: 24px 24px 22px;
  border-radius: 16px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  box-shadow: 0 20px 56px rgba(0, 0, 0, 0.24);
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.auth-upgrade-banner {
  padding: 10px 12px;
  border-radius: 10px;
  background: var(--bg-input);
  border: 1px solid var(--border-strong);
}

.auth-upgrade-banner-title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 13px;
  color: var(--text-primary);
}

.auth-inline-link {
  margin-left: 6px;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--check-accent);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  text-decoration: underline;
  text-underline-offset: 2px;
}

.auth-mode-tabs {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 4px;
  padding: 4px;
  border-radius: 10px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
}

.auth-mode-tab {
  height: 36px;
  border: none;
  border-radius: 7px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 14px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.auth-mode-tab:hover {
  color: var(--text-primary);
}

.auth-mode-tab.active {
  background: var(--bg-surface);
  color: var(--text-primary);
  font-weight: 600;
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.14);
}

.auth-form {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.auth-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.auth-label {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--text-secondary);
}

.auth-label-opt {
  font-weight: 400;
  color: var(--text-muted);
}

.auth-input {
  height: 40px;
  padding: 0 12px;
  font-size: 14px;
}

.auth-password-wrap {
  position: relative;
  display: flex;
  align-items: center;
}

.auth-password-input {
  width: 100%;
  padding-right: 40px;
}

.auth-eye-btn {
  position: absolute;
  right: 6px;
  width: 30px;
  height: 30px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--icon-color);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: color 0.14s ease, background-color 0.14s ease;
}

.auth-eye-btn:hover {
  color: var(--icon-hover);
  background: var(--bg-hover);
}

.auth-eye-btn svg {
  width: 17px;
  height: 17px;
}

.auth-captcha-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.auth-captcha-input {
  flex: 1;
  min-width: 0;
  letter-spacing: 2px;
  text-transform: uppercase;
}

.auth-captcha-box {
  width: 122px;
  height: 42px;
  padding: 0;
  border: 1px solid var(--border-strong);
  border-radius: 8px;
  background: var(--bg-input);
  overflow: hidden;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  transition: opacity 0.15s ease, border-color 0.15s ease;
}

.auth-captcha-box:hover:not(:disabled) {
  border-color: var(--text-secondary);
  opacity: 0.92;
}

.auth-captcha-box:disabled {
  cursor: wait;
  opacity: 0.65;
}

.auth-captcha-img {
  width: 120px;
  height: 42px;
  display: block;
}

.auth-captcha-loading {
  font-size: 12px;
  color: var(--text-secondary);
}

.auth-error-msg {
  margin: 0;
  padding: 8px 11px;
  border-radius: 8px;
  background: rgba(201, 88, 79, 0.12);
  border: 1px solid rgba(201, 88, 79, 0.35);
  color: var(--check-accent);
  font-size: 12.5px;
  line-height: 1.45;
}

.auth-submit-btn {
  height: 42px;
  margin-top: 2px;
  font-size: 14.5px;
  font-weight: 600;
}

@media (max-width: 480px) {
  .auth-card {
    padding: 20px 18px 18px;
  }
}

/* Batch L: Compact Create/Join Room Modal Dialogs ("小方框") */
.friend-auto-id-hint {
  font-size: 12px;
  color: var(--text-secondary);
}

.room-dialog-backdrop {
  position: fixed;
  inset: 0;
  z-index: 125;
  background: rgba(8, 10, 14, 0.52);
  backdrop-filter: blur(5px);
  -webkit-backdrop-filter: blur(5px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
}

.room-dialog-card {
  width: min(356px, 92vw);
  border-radius: 14px;
  background: var(--bg-drawer);
  border: 1px solid var(--border-strong);
  box-shadow: 0 20px 54px rgba(0, 0, 0, 0.42);
  color: var(--text-primary);
  overflow: hidden;
}

.room-dialog-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 16px 10px;
  border-bottom: 1px solid var(--border-subtle);
}

.room-dialog-title {
  font-size: 14.5px;
  font-weight: 600;
  letter-spacing: 0.02em;
}

.room-dialog-body {
  padding: 14px 16px 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.room-dialog-desc {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.5;
  color: var(--text-secondary);
}

.room-dialog-presets {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 6px;
}

.room-dialog-preset-btn {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  padding: 7px 6px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-input);
  color: var(--text-primary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: border-color 0.14s ease, background-color 0.14s ease;
}

.room-dialog-preset-btn small {
  font-size: 10.5px;
  font-weight: 400;
  color: var(--text-secondary);
}

.room-dialog-preset-btn:hover {
  border-color: var(--border-strong);
  background: var(--bg-hover);
}

.room-dialog-preset-btn.active {
  border-color: var(--check-accent);
  background: rgba(201, 88, 79, 0.14);
}

.room-code-input {
  text-align: center;
  font-size: 20px;
  font-weight: 600;
  letter-spacing: 0.24em;
  font-variant-numeric: tabular-nums;
  height: 44px;
}

.room-dialog-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 2px;
}

/* Batch L/N: PVP Pre-Game Ready Overlay additions */
.pvp-ready-card {
  width: min(94%, 440px);
  padding: 16px 14px 14px;
  gap: 10px;
}

.pvp-ready-title {
  margin: 0;
  font-size: 17px;
  font-weight: 600;
  letter-spacing: 0.14em;
  color: #3a2414;
  line-height: 1.3;
  text-align: center;
}

.pvp-room-code-row {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  margin: 2px 0;
}

.pvp-room-code-label {
  font-size: 12px;
  color: #6b533b;
}

.pvp-room-code-value {
  font-size: 20px;
  font-weight: 700;
  letter-spacing: 0.16em;
  font-variant-numeric: tabular-nums;
  color: #3a2414;
}

.pvp-copy-btn {
  height: 24px;
  padding: 0 9px;
  border-radius: 999px;
  border: 1px solid rgba(139, 69, 45, 0.36);
  background: rgba(196, 61, 47, 0.1);
  color: #9b2c20;
  font-size: 11px;
  font-weight: 600;
  cursor: pointer;
  transition: background-color 0.14s ease;
}

.pvp-copy-btn:hover {
  background: rgba(196, 61, 47, 0.2);
}

.pvp-time-summary {
  font-size: 12.5px;
  font-weight: 600;
  color: #4f3824;
  text-align: center;
  margin-bottom: 2px;
}

.pvp-preset-grid {
  width: 100%;
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 5px;
  margin-bottom: 2px;
}

.pvp-preset-chip {
  display: inline-flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 1px;
  min-width: 0;
  padding: 5px 2px;
  border-radius: 7px;
  border: 1px solid rgba(112, 82, 54, 0.28);
  background: rgba(255, 252, 245, 0.65);
  color: #4b3522;
  font-size: 11px;
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
  transition: background-color 0.14s ease, border-color 0.14s ease, color 0.14s ease;
}

.pvp-preset-chip small {
  font-size: 9px;
  font-weight: 400;
  opacity: 0.85;
  white-space: nowrap;
}

.pvp-preset-chip:hover {
  background: rgba(255, 252, 245, 0.92);
  border-color: rgba(155, 44, 32, 0.45);
}

.pvp-preset-chip.active {
  background: #b8372a;
  border-color: #9b2c20;
  color: #fffaf2;
}

.pvp-guest-hint,
.pvp-wait-hint {
  font-size: 11.5px;
  color: #7c5e42;
  text-align: center;
  margin-top: 2px;
}

/* Batch L/N: Borderless Non-blocking PVP Post-Game Rematch Bar */
.pvp-postgame-bar {
  margin-top: 4px;
  padding: 6px 2px;
  border-radius: 0;
  background: transparent;
  border: none;
  box-shadow: none;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.pvp-postgame-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
}

.pvp-postgame-status {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  min-width: 0;
  text-shadow: 0 1px 4px rgba(0, 0, 0, 0.72);
}

.pvp-postgame-badge {
  padding: 2px 9px;
  border-radius: 999px;
  background: rgba(201, 88, 79, 0.24);
  border: 1px solid rgba(201, 88, 79, 0.5);
  color: #f8fafc;
  font-size: 12px;
  font-weight: 600;
}

.pvp-postgame-meta {
  font-size: 11.5px;
  color: var(--text-secondary);
}

.pvp-postgame-opp-ready {
  font-size: 11.5px;
  font-weight: 600;
  color: #4ade80;
}

.pvp-postgame-actions {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.pvp-postgame-presets {
  width: 100%;
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 5px;
  padding-top: 4px;
}

.pvp-preset-chip.compact {
  background: rgba(24, 26, 32, 0.52);
  border-color: rgba(255, 255, 255, 0.16);
  color: var(--text-primary);
}

.pvp-preset-chip.compact:hover {
  background: rgba(34, 38, 48, 0.72);
  border-color: rgba(255, 255, 255, 0.32);
}

.pvp-preset-chip.compact.active {
  background: #b8372a;
  border-color: #9b2c20;
  color: #ffffff;
}

@media (max-width: 480px) {
  .pvp-ready-card {
    width: min(96%, 440px);
    padding: 12px 8px 10px;
  }

  .pvp-preset-grid,
  .pvp-postgame-presets {
    gap: 3px;
  }

  .pvp-preset-chip {
    padding: 4px 1px;
    font-size: 10px;
  }

  .pvp-preset-chip small {
    font-size: 8px;
  }
}

/* Batch L: Tiantian-Xiangqi Low-Time Avatar Countdown Animation */
.avatar-wrap {
  position: relative;
  width: 32px;
  height: 32px;
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.avatar-wrap.is-low-time::after {
  content: '';
  position: absolute;
  inset: -4px;
  border-radius: 50%;
  border: 2px solid #ef4444;
  box-shadow: 0 0 12px rgba(239, 68, 68, 0.72);
  pointer-events: none;
  animation: avatar-low-time-ring 1s ease-out infinite;
}

.avatar-wrap.is-urgent-time::after {
  border-width: 2.5px;
  border-color: #ff2e2e;
  box-shadow: 0 0 16px rgba(255, 46, 46, 0.92);
  animation-duration: 0.65s;
}

.avatar-countdown-badge {
  position: absolute;
  inset: -2px;
  border-radius: 50%;
  background: rgba(185, 28, 28, 0.84);
  color: #ffffff;
  font-size: 16px;
  font-weight: 800;
  font-variant-numeric: tabular-nums;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  text-shadow: 0 1px 4px rgba(0, 0, 0, 0.65);
  box-shadow: 0 0 0 2px rgba(255, 255, 255, 0.85), 0 0 14px rgba(239, 68, 68, 0.85);
  pointer-events: none;
  animation: avatar-countdown-pop 0.45s cubic-bezier(0.22, 1, 0.36, 1);
}

.avatar-countdown-badge.urgent {
  background: rgba(220, 38, 38, 0.94);
  font-size: 18px;
}

.clock-area.is-low-time {
  padding: 2px 8px;
  border-radius: 999px;
  background: rgba(220, 38, 38, 0.2);
  border: 1px solid rgba(239, 68, 68, 0.55);
  color: #fecaca;
  font-weight: 700;
  animation: clock-low-pulse 1s ease-in-out infinite;
}

.clock-area.is-urgent-time {
  animation-duration: 0.6s;
}

@keyframes avatar-low-time-ring {
  0% {
    transform: scale(0.96);
    opacity: 0.95;
  }
  70% {
    transform: scale(1.24);
    opacity: 0.15;
  }
  100% {
    transform: scale(1.28);
    opacity: 0;
  }
}

@keyframes avatar-countdown-pop {
  0% {
    transform: scale(1.38);
    opacity: 0.72;
  }
  65% {
    transform: scale(0.95);
    opacity: 1;
  }
  100% {
    transform: scale(1);
    opacity: 1;
  }
}

@keyframes clock-low-pulse {
  0%,
  100% {
    box-shadow: 0 0 0 0 rgba(239, 68, 68, 0.45);
  }
  50% {
    box-shadow: 0 0 10px 2px rgba(239, 68, 68, 0.55);
  }
}

.pvp-request-stack {
  position: absolute;
  left: 50%;
  bottom: 14px;
  transform: translateX(-50%);
  z-index: 30;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  max-width: calc(100% - 24px);
  pointer-events: none;
}

.pvp-request-pill {
  pointer-events: auto;
  display: inline-flex;
  align-items: center;
  gap: 12px;
  padding: 8px 12px 8px 16px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.88);
  border: 1px solid rgba(255, 255, 255, 0.16);
  backdrop-filter: blur(12px);
  -webkit-backdrop-filter: blur(12px);
  box-shadow: 0 10px 28px rgba(0, 0, 0, 0.45);
  color: #f8fafc;
  white-space: nowrap;
}

.pvp-request-text {
  font-size: 13px;
  font-weight: 600;
  letter-spacing: 0.02em;
}

.pvp-request-actions {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.pvp-req-btn {
  border: none;
  border-radius: 999px;
  padding: 5px 12px;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  transition: transform 0.12s ease, opacity 0.15s ease, background 0.15s ease;
}

.pvp-req-btn:active {
  transform: scale(0.95);
}

.pvp-req-btn.accept {
  background: #10b981;
  color: #052e16;
}

.pvp-req-btn.accept:hover {
  background: #34d399;
}

.pvp-req-btn.decline {
  background: rgba(255, 255, 255, 0.12);
  color: #e2e8f0;
}

.pvp-req-btn.decline:hover {
  background: rgba(255, 255, 255, 0.2);
}
</style>
