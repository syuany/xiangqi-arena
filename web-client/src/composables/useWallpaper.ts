import { type Ref, computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import type { WallpaperGalleryTab } from '../components/WallpaperGalleryModal.vue';
import {
  BING_MIN_PAGE,
  SOLID_WALLPAPERS,
  WALLHAVEN_MAX_PAGE,
  WALLHAVEN_MIN_PAGE,
  WALLPAPER_LOW_WATERMARK,
  WallpaperSlidingWindow,
  type WallhavenCategory,
  type WallhavenSort,
  type WallpaperItem,
  buildWallpaperDownloadUrl,
  buildWallpaperImageUrl,
  clearSavedWallpaper,
  decodeWallpaperImage,
  fetchRemoteFavoriteWallpapers,
  fetchRemoteWallpapers,
  fetchRemoteWallpapersPage,
  formatProxiedCssImageUrl,
  isWallpaperFavorited,
  loadFavoriteWallpapers,
  loadSavedWallpaper,
  mergeFavoriteWallpapers,
  pickRandomWallpaper,
  saveFavoriteWallpapers,
  saveRemoteFavoriteWallpapers,
  saveWallpaper,
  toggleFavoriteWallpaper,
} from '../game/wallpapers';

const STORAGE_BOARD_OPACITY_KEY = 'xiangqi_board_opacity';

export const MIN_BOARD_OPACITY = 45;
export const MAX_BOARD_OPACITY = 100;
const DEFAULT_BOARD_OPACITY = 100;

const WALLPAPER_INFINITE_SCROLL_THRESHOLD_PX = 160;
const WALLPAPER_MENU_WIDTH_PX = 196;
const WALLPAPER_MENU_HEIGHT_PX = 196;
const WALLPAPER_MENU_PADDING_PX = 12;
const WALLPAPER_FADE_MS = 380;

interface WallpaperLoadResult {
  readonly items: readonly WallpaperItem[];
  readonly aborted: boolean;
}

export interface WallpaperGalleryHandle {
  resetScrollTop: () => void;
}

export interface WallpaperContextMenuHandle {
  containsTarget: (target: Node | null) => boolean;
}

export interface UseWallpaperDeps {
  isBattleView: Ref<boolean>;
  authToken?: Ref<string>;
  showToast: (msg: string) => void;
}

function clampBoardOpacity(value: number): number {
  if (!Number.isFinite(value)) return DEFAULT_BOARD_OPACITY;
  return Math.min(
    MAX_BOARD_OPACITY,
    Math.max(MIN_BOARD_OPACITY, Math.round(value)),
  );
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

function buildWallpaperCssStyle(
  wp: WallpaperItem | null,
): Record<string, string> {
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

export function useWallpaper(deps: UseWallpaperDeps) {
  const { isBattleView, authToken, showToast } = deps;

  let unmounted = false;

  const boardOpacity = ref<number>(loadSavedBoardOpacity());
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
  const bingPage = ref<number>(BING_MIN_PAGE);
  const bingItems = ref<WallpaperItem[]>([]);
  const bingHasMore = ref(true);
  const favoriteWallpapers = ref<WallpaperItem[]>(loadFavoriteWallpapers());
  const wallpaperLoading = ref(false);
  const wallpaperLoadingMore = ref(false);
  const wallhavenHasMore = ref(true);
  const wallpaperError = ref('');
  const wallpaperGalleryRef = ref<WallpaperGalleryHandle | null>(null);
  const isSwitchingRandomWallpaper = ref(false);

  const wallpaperContextMenu = ref<{ open: boolean; x: number; y: number }>({
    open: false,
    x: 0,
    y: 0,
  });
  const wallpaperContextMenuRef = ref<WallpaperContextMenuHandle | null>(null);

  const wallpaperWindow = new WallpaperSlidingWindow();
  let activeDecodedWallpaperImg: HTMLImageElement | null = null;
  let wallpaperFetchController: AbortController | null = null;
  let wallpaperAppendController: AbortController | null = null;
  let wallpaperBgFetchController: AbortController | null = null;
  let wallpaperNextPageController: AbortController | null = null;
  let wallpaperPrefetchPage = WALLHAVEN_MIN_PAGE;
  let wallpaperLoadSeq = 0;
  let wallpaperFadeCleanupTimer: number | null = null;

  function updateBoardOpacity(value: number): void {
    const next = clampBoardOpacity(value);
    boardOpacity.value = next;
    try {
      window.localStorage.setItem(STORAGE_BOARD_OPACITY_KEY, String(next));
    } catch {
      // Ignore storage quota / private-mode errors.
    }
  }

  function clearWallpaperFadeTimer(): void {
    if (wallpaperFadeCleanupTimer !== null) {
      window.clearTimeout(wallpaperFadeCleanupTimer);
      wallpaperFadeCleanupTimer = null;
    }
  }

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
  const galleryHasMore = computed<boolean>(() => {
    if (wallpaperTab.value === 'wallhaven') return wallhavenHasMore.value;
    if (wallpaperTab.value === 'bing') return bingHasMore.value;
    return false;
  });

  let favoritesSyncController: AbortController | null = null;

  async function syncFavoritesFromServer(token: string): Promise<void> {
    if (!token) return;
    if (favoritesSyncController) {
      favoritesSyncController.abort();
    }
    const controller = new AbortController();
    favoritesSyncController = controller;
    try {
      const remote = await fetchRemoteFavoriteWallpapers(token, controller.signal);
      if (controller.signal.aborted || unmounted || remote === null) {
        return;
      }
      if (remote.length > 0) {
        favoriteWallpapers.value = remote;
        saveFavoriteWallpapers(remote);
      } else if (favoriteWallpapers.value.length > 0) {
        // First-time account sync: upload existing browser-local favorites to the account.
        const merged = mergeFavoriteWallpapers(remote, favoriteWallpapers.value);
        favoriteWallpapers.value = merged;
        saveFavoriteWallpapers(merged);
        void saveRemoteFavoriteWallpapers(token, merged);
      } else {
        favoriteWallpapers.value = [];
      }
    } finally {
      if (favoritesSyncController === controller) {
        favoritesSyncController = null;
      }
    }
  }

  function handleToggleFavoriteWallpaper(item: WallpaperItem | null): void {
    if (!item) {
      showToast('当前为默认背景，暂不支持收藏');
      return;
    }
    const result = toggleFavoriteWallpaper(item, favoriteWallpapers.value);
    favoriteWallpapers.value = result.items;
    if (authToken?.value) {
      void saveRemoteFavoriteWallpapers(authToken.value, result.items);
    }
    showToast(result.favorited ? '已收藏壁纸' : '已取消收藏');
  }

  function resetWallpaperGridScroll(): void {
    wallpaperGalleryRef.value?.resetScrollTop();
  }

  function swapDisplayedWallpaper(item: WallpaperItem | null): void {
    clearWallpaperFadeTimer();
    previousWallpaper.value = displayedWallpaper.value;
    displayedWallpaper.value = item;
    wallpaperLayerOpacity.value = 0;
    requestAnimationFrame(() => {
      requestAnimationFrame(() => {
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

  function clearStaleWallpaperErrorIfTabReady(): void {
    if (
      wallpaperTab.value === 'solid' ||
      wallpaperTab.value === 'favorites' ||
      (wallpaperTab.value === 'wallhaven' && wallhavenItems.value.length > 0) ||
      (wallpaperTab.value === 'bing' && bingItems.value.length > 0)
    ) {
      wallpaperError.value = '';
    }
  }

  async function startBattleWallpaperWindow(): Promise<void> {
    if (!isBattleView.value || unmounted) return;
    clearStaleWallpaperErrorIfTabReady();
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
      let items: WallpaperItem[] = [];
      try {
        items = await fetchRemoteWallpapers(
          'wallhaven',
          {
            category: wallhavenCategory.value,
            sort: wallhavenSort.value,
            page: wallhavenPage.value,
          },
          controller.signal,
        );
      } catch {
        if (controller.signal.aborted || unmounted || !isBattleView.value) {
          return;
        }
        items = [];
      }
      if (controller.signal.aborted || unmounted || !isBattleView.value) {
        return;
      }
      if (items.length > 0) {
        if (wallhavenItems.value.length === 0) {
          wallhavenItems.value = items;
        }
        clearStaleWallpaperErrorIfTabReady();
      } else {
        const bingPageResult = await fetchRemoteWallpapersPage(
          'bing',
          { page: BING_MIN_PAGE },
          controller.signal,
        );
        if (controller.signal.aborted || unmounted || !isBattleView.value) {
          return;
        }
        items = bingPageResult.items;
        if (bingItems.value.length === 0 && items.length > 0) {
          bingItems.value = items;
          bingHasMore.value = bingPageResult.hasMore;
        }
        clearStaleWallpaperErrorIfTabReady();
      }
      const pool = getCombinedWallpaperPool();
      const effectivePool = pool.length > 0 ? pool : items;
      if (effectivePool.length > 0) {
        wallpaperWindow.start(
          effectivePool,
          activeWallpaper.value?.id ?? null,
        );
      }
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
    if (wallpaperAppendController) {
      wallpaperAppendController.abort();
      wallpaperAppendController = null;
      wallpaperLoadingMore.value = false;
    }
    if (source === 'bing' && forceRefresh) {
      bingPage.value = BING_MIN_PAGE;
      bingHasMore.value = true;
    }
    const controller = new AbortController();
    wallpaperFetchController = controller;
    wallpaperLoading.value = true;
    wallpaperError.value = '';
    try {
      const pageResult = await fetchRemoteWallpapersPage(
        source,
        source === 'wallhaven'
          ? {
              category: wallhavenCategory.value,
              sort: wallhavenSort.value,
              page: wallhavenPage.value,
            }
          : {
              page: bingPage.value,
            },
        controller.signal,
        forceRefresh,
      );
      if (controller.signal.aborted || unmounted) {
        return { items: [], aborted: true };
      }
      const { items } = pageResult;
      if (source === 'wallhaven') {
        wallhavenItems.value = items;
        wallhavenHasMore.value =
          items.length > 0 && wallhavenPage.value < WALLHAVEN_MAX_PAGE;
      } else {
        bingItems.value = items;
        bingHasMore.value = pageResult.hasMore && items.length > 0;
      }
      syncWallpaperWindowPool();
      if (wallpaperTab.value === source) {
        wallpaperError.value =
          items.length === 0 ? '暂无可用壁纸，请稍后重试或切换分类' : '';
      }
      return { items, aborted: false };
    } catch (err) {
      if (
        controller.signal.aborted ||
        unmounted ||
        (err instanceof DOMException && err.name === 'AbortError')
      ) {
        return { items: [], aborted: true };
      }
      if (wallpaperTab.value === source) {
        wallpaperError.value =
          err instanceof Error ? err.message : '加载壁纸失败，请稍后重试';
      }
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

  async function loadNextBingPage(): Promise<void> {
    if (
      wallpaperTab.value !== 'bing' ||
      wallpaperLoading.value ||
      wallpaperLoadingMore.value ||
      !bingHasMore.value
    ) {
      return;
    }
    const nextPage = bingPage.value + 1;
    if (wallpaperAppendController) {
      wallpaperAppendController.abort();
    }
    const controller = new AbortController();
    wallpaperAppendController = controller;
    wallpaperLoadingMore.value = true;
    try {
      const pageResult = await fetchRemoteWallpapersPage(
        'bing',
        { page: nextPage },
        controller.signal,
      );
      if (controller.signal.aborted || unmounted) {
        return;
      }
      bingPage.value = nextPage;
      if (pageResult.items.length === 0) {
        bingHasMore.value = false;
        return;
      }
      const existingIds = new Set(bingItems.value.map((item) => item.id));
      const uniqueNew = pageResult.items.filter(
        (item) => !existingIds.has(item.id),
      );
      if (uniqueNew.length > 0) {
        bingItems.value = [...bingItems.value, ...uniqueNew];
        wallpaperWindow.appendPool(uniqueNew);
      }
      bingHasMore.value = pageResult.hasMore && uniqueNew.length > 0;
    } catch (err) {
      if (err instanceof DOMException && err.name === 'AbortError') {
        return;
      }
      showToast('加载更多必应壁纸失败，请稍后重试');
    } finally {
      if (wallpaperAppendController === controller) {
        wallpaperAppendController = null;
        wallpaperLoadingMore.value = false;
      }
    }
  }

  function handleWallpaperGridScroll(ev: Event): void {
    if (wallpaperTab.value !== 'wallhaven' && wallpaperTab.value !== 'bing') {
      return;
    }
    const el = ev.target as HTMLElement | null;
    if (!el) return;
    if (
      el.scrollTop + el.clientHeight >=
      el.scrollHeight - WALLPAPER_INFINITE_SCROLL_THRESHOLD_PX
    ) {
      if (wallpaperTab.value === 'wallhaven') {
        void loadNextWallhavenPage();
      } else {
        void loadNextBingPage();
      }
    }
  }

  function openWallpaperGallery(): void {
    wallpaperContextMenu.value.open = false;
    wallpaperGalleryOpen.value = true;
    clearStaleWallpaperErrorIfTabReady();
    if (
      wallpaperTab.value === 'wallhaven' &&
      wallhavenItems.value.length === 0
    ) {
      void loadWallpaperSource('wallhaven');
    } else if (wallpaperTab.value === 'bing' && bingItems.value.length === 0) {
      void loadWallpaperSource('bing');
    }
  }

  function closeWallpaperGallery(): void {
    if (wallpaperFetchController) {
      wallpaperFetchController.abort();
      wallpaperFetchController = null;
      wallpaperLoading.value = false;
    }
    if (wallpaperAppendController) {
      wallpaperAppendController.abort();
      wallpaperAppendController = null;
      wallpaperLoadingMore.value = false;
    }
    wallpaperGalleryOpen.value = false;
  }

  function selectWallpaperTab(tab: WallpaperGalleryTab): void {
    if (wallpaperFetchController) {
      wallpaperFetchController.abort();
      wallpaperFetchController = null;
      wallpaperLoading.value = false;
    }
    if (wallpaperAppendController) {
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
    if (
      wallhavenCategory.value === category &&
      wallhavenItems.value.length > 0
    ) {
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
        'canvas, button, input, textarea, select, a, .side-drawer, .room-popover, .wallpaper-modal-backdrop, .wallpaper-context-menu, .emoji-popover, .account-popover, .ai-skin-picker, .chat-popover',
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

  watch(isBattleView, (inBattle) => {
    if (inBattle) {
      void startBattleWallpaperWindow();
    } else {
      stopBattleWallpaperWindow();
    }
  });

  // Pause background full-res prefetching while the gallery modal is open so
  // thumbnails and Bing/Wallhaven list fetches never compete for HTTP/1.1 slots.
  watch(wallpaperGalleryOpen, (open) => {
    if (open) {
      wallpaperWindow.pause();
    } else {
      wallpaperWindow.resume();
    }
  });

  if (authToken) {
    watch(
      authToken,
      (token, prevToken) => {
        if (token && token !== prevToken) {
          void syncFavoritesFromServer(token);
        } else if (!token && prevToken) {
          if (favoritesSyncController) {
            favoritesSyncController.abort();
            favoritesSyncController = null;
          }
          favoriteWallpapers.value = loadFavoriteWallpapers();
        }
      },
      { immediate: true },
    );
  }

  onMounted(() => {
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
  });

  onBeforeUnmount(() => {
    unmounted = true;
    clearWallpaperFadeTimer();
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
    if (favoritesSyncController) {
      favoritesSyncController.abort();
      favoritesSyncController = null;
    }
  });

  return {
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
    wallhavenHasMore,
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
  };
}
