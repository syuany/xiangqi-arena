/**
 * Wallpaper catalog, persistence, and remote gateway proxy client for the
 * battle room iTab-style wallpaper system. All remote images are loaded
 * directly from third-party CDNs (Wallhaven, Bing) with zero local image
 * storage on the server.
 */

/** Supported wallpaper gallery tabs. */
export type WallpaperSource = 'wallhaven' | 'bing' | 'solid';

/** Wallhaven category filter values accepted by `/api/wallpapers`. */
export type WallhavenCategory = 'all' | 'nature' | 'anime' | 'art';

/** Wallhaven sort values accepted by `/api/wallpapers`. */
export type WallhavenSort = 'toplist' | 'date_added';

/** Normalized wallpaper item used across the UI and localStorage persistence. */
export interface WallpaperItem {
  readonly id: string;
  readonly title: string;
  readonly source: WallpaperSource;
  readonly thumbUrl: string;
  readonly fullUrl: string;
  readonly cssBackground: string;
}

/** Wire DTO item returned by `GET /api/wallpapers`. */
export interface WallpaperWireItem {
  readonly id: string;
  readonly title: string;
  readonly thumb_url: string;
  readonly full_url: string;
  readonly source: string;
}

/** Wire DTO response returned by `GET /api/wallpapers`. */
export interface WallpaperListResponse {
  readonly wallpapers: readonly WallpaperWireItem[];
  readonly has_more?: boolean;
  readonly total?: number;
}

/** Paginated result returned by `fetchRemoteWallpapersPage`. */
export interface WallpaperPageResult {
  readonly items: WallpaperItem[];
  readonly hasMore: boolean;
  readonly total: number | null;
}

/** Labeled filter option for Wallhaven categories and sort toggles. */
export interface WallpaperFilterOption<T extends string> {
  readonly value: T;
  readonly label: string;
}

/** Query parameters for fetching remote Wallhaven wallpapers. */
export interface RemoteWallpaperQuery {
  readonly category?: WallhavenCategory;
  readonly sort?: WallhavenSort;
  readonly page?: number;
}

/** LocalStorage key for persisting the active battle room wallpaper. */
export const STORAGE_WALLPAPER_KEY = 'xiangqi_battle_wallpaper';

/** LocalStorage key for persisting browser-local favorite wallpapers. */
export const STORAGE_WALLPAPER_FAVORITES_KEY = 'xiangqi_wallpaper_favorites';

/** Maximum number of wallpapers persisted in browser-local favorites. */
export const MAX_FAVORITE_WALLPAPERS = 100;

const STORAGE_WALLPAPER_LIST_CACHE_KEY = 'xiangqi_wallpaper_list_cache_v1';

/** Browser cache TTL for fetched wallpaper gallery lists (30 minutes). */
export const WALLPAPER_LIST_CACHE_TTL_MS = 30 * 60 * 1000;

const WALLPAPER_LIST_STALE_MAX_AGE_MS = 24 * 60 * 60 * 1000;
const WALLPAPER_LIST_CACHE_MAX_ENTRIES = 24;
const WALLPAPER_FETCH_RETRY_DELAY_MS = 400;
const WALLPAPER_NETWORK_ERROR_MESSAGE = '网络连接异常，请点击重新加载重试';

/** Maximum page index supported by the Wallhaven gateway proxy. */
export const WALLHAVEN_MAX_PAGE = 20;

/** Minimum page index supported by the Wallhaven gateway proxy. */
export const WALLHAVEN_MIN_PAGE = 1;

/** Minimum page index supported by the Bing archived wallpaper proxy. */
export const BING_MIN_PAGE = 1;

/** Page size returned by the Bing archived wallpaper proxy when paginated. */
export const BING_PAGE_SIZE = 24;

/** Number of upcoming wallpapers kept decoded ahead in the sliding window cache. */
export const WALLPAPER_WINDOW_SIZE = 2;

/** Remaining unshown threshold below which the client silently prefetches the next page. */
export const WALLPAPER_LOW_WATERMARK = 5;

/** Preloaded and decoded wallpaper entry retained in the sliding window. */
export interface PreloadedWallpaperEntry {
  readonly item: WallpaperItem;
  readonly image: HTMLImageElement | null;
}

/** Strict host allow-list for remote wallpaper URLs (mirrors gateway SSRF policy). */
export const ALLOWED_WALLPAPER_HOSTS: ReadonlySet<string> = new Set([
  'cn.bing.com',
  'w.wallhaven.cc',
  'th.wallhaven.cc',
]);

const UNSAFE_WALLPAPER_URL_CHARS = /[\u0000-\u001f\u007f\s"\\)]/;

/**
 * Validates that a wallpaper image URL is an HTTPS URL on an allow-listed CDN
 * host with no whitespace, control characters, or unescaped CSS-breaking chars.
 */
export function isSafeWallpaperUrl(rawUrl: string): boolean {
  if (!rawUrl || UNSAFE_WALLPAPER_URL_CHARS.test(rawUrl)) {
    return false;
  }
  try {
    const parsed = new URL(rawUrl);
    if (parsed.protocol !== 'https:') return false;
    if (parsed.username !== '' || parsed.password !== '') return false;
    if (parsed.port !== '' && parsed.port !== '443') return false;
    return ALLOWED_WALLPAPER_HOSTS.has(parsed.hostname.toLowerCase());
  } catch {
    return false;
  }
}

/**
 * Formats a validated wallpaper URL into a safe CSS `url("...")` value,
 * escaping `"`, `\`, and `)` characters. Returns null if the URL is rejected.
 */
export function formatSafeCssImageUrl(rawUrl: string): string | null {
  if (!isSafeWallpaperUrl(rawUrl)) return null;
  try {
    const parsed = new URL(rawUrl);
    const escaped = parsed.href
      .replace(/\\/g, '%5C')
      .replace(/"/g, '%22')
      .replace(/\)/g, '%29');
    return `url("${escaped}")`;
  } catch {
    return null;
  }
}

/** Tasteful low-saturation solid and ink-wash gradient presets (`纯色`). */
export const SOLID_WALLPAPERS: readonly WallpaperItem[] = [
  {
    id: 'solid-ink-abyss',
    title: '墨韵玄青',
    source: 'solid',
    thumbUrl: '',
    fullUrl: '',
    cssBackground: 'linear-gradient(135deg, #0f1419 0%, #1b242c 52%, #11161b 100%)',
  },
  {
    id: 'solid-pine-night',
    title: '暗夜松影',
    source: 'solid',
    thumbUrl: '',
    fullUrl: '',
    cssBackground: 'linear-gradient(140deg, #101916 0%, #1b2c25 50%, #0e1513 100%)',
  },
  {
    id: 'solid-distant-peak',
    title: '远山黛青',
    source: 'solid',
    thumbUrl: '',
    fullUrl: '',
    cssBackground: 'linear-gradient(145deg, #171f2b 0%, #273647 48%, #141a22 100%)',
  },
  {
    id: 'solid-dusk-agarwood',
    title: '暮云沉香',
    source: 'solid',
    thumbUrl: '',
    fullUrl: '',
    cssBackground: 'linear-gradient(135deg, #1f1916 0%, #342923 50%, #171311 100%)',
  },
  {
    id: 'solid-starry-indigo',
    title: '星夜深蓝',
    source: 'solid',
    thumbUrl: '',
    fullUrl: '',
    cssBackground: 'linear-gradient(135deg, #111524 0%, #1e2742 52%, #12151f 100%)',
  },
  {
    id: 'solid-plum-slate',
    title: '寒梅烟紫',
    source: 'solid',
    thumbUrl: '',
    fullUrl: '',
    cssBackground: 'linear-gradient(140deg, #1a1621 0%, #2c2436 50%, #15121a 100%)',
  },
  {
    id: 'solid-xuan-paper',
    title: '宣纸素雅',
    source: 'solid',
    thumbUrl: '',
    fullUrl: '',
    cssBackground: 'linear-gradient(135deg, #eae6dc 0%, #f5f2ea 52%, #e2ddd0 100%)',
  },
  {
    id: 'solid-mist-jiangnan',
    title: '烟雨江南',
    source: 'solid',
    thumbUrl: '',
    fullUrl: '',
    cssBackground: 'linear-gradient(140deg, #cfd8dc 0%, #e1e8eb 50%, #c4cfd4 100%)',
  },
  {
    id: 'solid-bamboo-dew',
    title: '竹露清晖',
    source: 'solid',
    thumbUrl: '',
    fullUrl: '',
    cssBackground: 'linear-gradient(145deg, #d5dfd7 0%, #e7eee8 52%, #cad6cc 100%)',
  },
  {
    id: 'solid-warm-ochre',
    title: '暖砚赭石',
    source: 'solid',
    thumbUrl: '',
    fullUrl: '',
    cssBackground: 'linear-gradient(135deg, #dfd4c5 0%, #efe7dc 50%, #d4c6b4 100%)',
  },
];

/** Category filter pills for the Wallhaven tab. */
export const WALLHAVEN_CATEGORIES: readonly WallpaperFilterOption<WallhavenCategory>[] = [
  { value: 'all', label: '全部' },
  { value: 'nature', label: '自然' },
  { value: 'anime', label: '动漫' },
  { value: 'art', label: '艺术' },
];

/** Sort toggle options for the Wallhaven tab. */
export const WALLHAVEN_SORTS: readonly WallpaperFilterOption<WallhavenSort>[] = [
  { value: 'toplist', label: '最热' },
  { value: 'date_added', label: '最新' },
];

function isValidWallpaperSource(value: unknown): value is WallpaperSource {
  return value === 'wallhaven' || value === 'bing' || value === 'solid';
}

function normalizeStoredWallpaperItem(raw: unknown): WallpaperItem | null {
  if (!raw || typeof raw !== 'object') return null;
  const record = raw as Record<string, unknown>;
  if (
    typeof record.id !== 'string' ||
    typeof record.title !== 'string' ||
    !isValidWallpaperSource(record.source) ||
    typeof record.thumbUrl !== 'string' ||
    typeof record.fullUrl !== 'string'
  ) {
    return null;
  }
  if (record.source === 'solid') {
    return SOLID_WALLPAPERS.find((item) => item.id === record.id) ?? null;
  }
  if (!isSafeWallpaperUrl(record.fullUrl)) {
    return null;
  }
  const safeThumb = isSafeWallpaperUrl(record.thumbUrl)
    ? record.thumbUrl
    : record.fullUrl;
  return {
    id: record.id,
    title: record.title || '精选壁纸',
    source: record.source,
    thumbUrl: safeThumb,
    fullUrl: record.fullUrl,
    cssBackground: '',
  };
}

/** Loads the persisted battle room wallpaper from localStorage, or null if none. */
export function loadSavedWallpaper(): WallpaperItem | null {
  try {
    const raw = window.localStorage.getItem(STORAGE_WALLPAPER_KEY);
    if (!raw) return null;
    const parsed: unknown = JSON.parse(raw);
    return normalizeStoredWallpaperItem(parsed);
  } catch {
    return null;
  }
}

/** Persists the selected battle room wallpaper to localStorage. */
export function saveWallpaper(item: WallpaperItem): void {
  try {
    window.localStorage.setItem(STORAGE_WALLPAPER_KEY, JSON.stringify(item));
  } catch {
    // Ignore storage quota or private-mode errors.
  }
}

/** Removes the persisted battle room wallpaper from localStorage. */
export function clearSavedWallpaper(): void {
  try {
    window.localStorage.removeItem(STORAGE_WALLPAPER_KEY);
  } catch {
    // Ignore storage errors.
  }
}

/**
 * Loads browser-local favorite wallpapers from localStorage, strictly
 * re-validating remote CDN URLs via `isSafeWallpaperUrl` and resolving `solid`
 * items strictly from `SOLID_WALLPAPERS`.
 */
export function loadFavoriteWallpapers(): WallpaperItem[] {
  try {
    const raw = window.localStorage.getItem(STORAGE_WALLPAPER_FAVORITES_KEY);
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    const seen = new Set<string>();
    const result: WallpaperItem[] = [];
    for (const entry of parsed) {
      const normalized = normalizeStoredWallpaperItem(entry);
      if (!normalized || seen.has(normalized.id)) continue;
      seen.add(normalized.id);
      result.push(normalized);
      if (result.length >= MAX_FAVORITE_WALLPAPERS) break;
    }
    return result;
  } catch {
    return [];
  }
}

export function saveFavoriteWallpapers(items: readonly WallpaperItem[]): void {
  try {
    window.localStorage.setItem(
      STORAGE_WALLPAPER_FAVORITES_KEY,
      JSON.stringify(items.slice(0, MAX_FAVORITE_WALLPAPERS)),
    );
  } catch {
    // Ignore storage quota or private-mode errors.
  }
}

/** Merges server-persisted and local favorite wallpapers, deduplicated by ID. */
export function mergeFavoriteWallpapers(
  primary: readonly WallpaperItem[],
  secondary: readonly WallpaperItem[],
): WallpaperItem[] {
  const seen = new Set<string>();
  const merged: WallpaperItem[] = [];
  for (const list of [primary, secondary]) {
    for (const item of list) {
      if (seen.has(item.id)) continue;
      seen.add(item.id);
      merged.push(item);
      if (merged.length >= MAX_FAVORITE_WALLPAPERS) {
        return merged;
      }
    }
  }
  return merged;
}

/** Fetches account-synced favorite wallpapers from `/api/wallpapers/favorites`. */
export async function fetchRemoteFavoriteWallpapers(
  token: string,
  signal?: AbortSignal,
): Promise<WallpaperItem[] | null> {
  if (!token) return null;
  try {
    const resp = await fetch('/api/wallpapers/favorites', {
      method: 'GET',
      headers: {
        Accept: 'application/json',
        Authorization: `Bearer ${token}`,
      },
      cache: 'no-store',
      signal,
    });
    if (!resp.ok) return null;
    const data = (await resp.json()) as { items?: unknown };
    if (!Array.isArray(data.items)) return [];
    const seen = new Set<string>();
    const result: WallpaperItem[] = [];
    for (const entry of data.items) {
      const normalized = normalizeStoredWallpaperItem(entry);
      if (!normalized || seen.has(normalized.id)) continue;
      seen.add(normalized.id);
      result.push(normalized);
      if (result.length >= MAX_FAVORITE_WALLPAPERS) break;
    }
    return result;
  } catch {
    return null;
  }
}

/** Persists account-synced favorite wallpapers metadata to `/api/wallpapers/favorites`. */
export async function saveRemoteFavoriteWallpapers(
  token: string,
  items: readonly WallpaperItem[],
): Promise<boolean> {
  if (!token) return false;
  try {
    const resp = await fetch('/api/wallpapers/favorites', {
      method: 'PUT',
      headers: {
        'Content-Type': 'application/json',
        Accept: 'application/json',
        Authorization: `Bearer ${token}`,
      },
      body: JSON.stringify({
        items: items.slice(0, MAX_FAVORITE_WALLPAPERS),
      }),
    });
    return resp.ok;
  } catch {
    return false;
  }
}

/** Returns whether the wallpaper ID is present in the given favorites list. */
export function isWallpaperFavorited(
  id: string | null | undefined,
  list: readonly WallpaperItem[],
): boolean {
  if (!id) return false;
  return list.some((item) => item.id === id);
}

/** Result returned after toggling a wallpaper in browser-local favorites. */
export interface ToggleFavoriteWallpaperResult {
  readonly items: WallpaperItem[];
  readonly favorited: boolean;
}

/**
 * Toggles a wallpaper in browser-local favorites (`localStorage`), capping the
 * list at `MAX_FAVORITE_WALLPAPERS` items.
 */
export function toggleFavoriteWallpaper(
  wp: WallpaperItem,
  currentList?: readonly WallpaperItem[],
): ToggleFavoriteWallpaperResult {
  const base = currentList ? [...currentList] : loadFavoriteWallpapers();
  const existingIdx = base.findIndex((item) => item.id === wp.id);
  if (existingIdx >= 0) {
    const next = base.filter((item) => item.id !== wp.id);
    saveFavoriteWallpapers(next);
    return { items: next, favorited: false };
  }
  const normalized = normalizeStoredWallpaperItem(wp);
  if (!normalized) {
    return { items: base, favorited: false };
  }
  const next = [normalized, ...base].slice(0, MAX_FAVORITE_WALLPAPERS);
  saveFavoriteWallpapers(next);
  return { items: next, favorited: true };
}

/**
 * Picks a pseudo-random wallpaper from `pool`, guaranteed not to repeat
 * `currentId` whenever the pool contains more than one distinct item.
 */
export function pickRandomWallpaper(
  pool: readonly WallpaperItem[],
  currentId: string | null,
): WallpaperItem | null {
  if (pool.length === 0) return null;
  const candidates =
    currentId !== null && pool.length > 1
      ? pool.filter((item) => item.id !== currentId)
      : pool;
  const effectivePool = candidates.length > 0 ? candidates : pool;
  const index = Math.floor(Math.random() * effectivePool.length);
  return effectivePool[index] ?? effectivePool[0] ?? null;
}

interface CachedWallpaperListEntry {
  readonly cachedAt: number;
  readonly items: readonly WallpaperItem[];
  readonly hasMore?: boolean;
  readonly total?: number | null;
}

function buildWallpaperListCacheKey(
  source: 'bing' | 'wallhaven',
  query: RemoteWallpaperQuery,
): string {
  if (source === 'bing') {
    return query.page !== undefined ? `bing:p${query.page}` : 'bing';
  }
  const category = query.category ?? 'all';
  const sort = query.sort ?? 'toplist';
  const page = query.page ?? WALLHAVEN_MIN_PAGE;
  return `wallhaven:${category}:${sort}:${page}`;
}

function readWallpaperListCache(
  cacheKey: string,
  expectedSource: 'bing' | 'wallhaven',
  allowStale = false,
): WallpaperPageResult | null {
  try {
    const raw = window.localStorage.getItem(STORAGE_WALLPAPER_LIST_CACHE_KEY);
    if (!raw) return null;
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object') return null;
    const store = parsed as Record<string, unknown>;
    const entry = store[cacheKey];
    if (!entry || typeof entry !== 'object') return null;
    const record = entry as Record<string, unknown>;
    const now = Date.now();
    const maxAgeMs = allowStale
      ? WALLPAPER_LIST_STALE_MAX_AGE_MS
      : WALLPAPER_LIST_CACHE_TTL_MS;
    if (
      typeof record.cachedAt !== 'number' ||
      record.cachedAt > now ||
      now - record.cachedAt > maxAgeMs ||
      !Array.isArray(record.items)
    ) {
      return null;
    }
    const validated: WallpaperItem[] = [];
    for (const rawItem of record.items) {
      if (!rawItem || typeof rawItem !== 'object') continue;
      const item = rawItem as Record<string, unknown>;
      if (
        typeof item.id !== 'string' ||
        typeof item.title !== 'string' ||
        typeof item.fullUrl !== 'string' ||
        !isSafeWallpaperUrl(item.fullUrl)
      ) {
        continue;
      }
      const safeThumb =
        typeof item.thumbUrl === 'string' && isSafeWallpaperUrl(item.thumbUrl)
          ? item.thumbUrl
          : item.fullUrl;
      validated.push({
        id: item.id,
        title: item.title || '精选壁纸',
        source: expectedSource,
        thumbUrl: safeThumb,
        fullUrl: item.fullUrl,
        cssBackground: '',
      });
    }
    if (validated.length === 0) return null;
    const hasMore =
      typeof record.hasMore === 'boolean'
        ? record.hasMore
        : expectedSource === 'wallhaven';
    const total = typeof record.total === 'number' ? record.total : null;
    return { items: validated, hasMore, total };
  } catch {
    return null;
  }
}

function writeWallpaperListCache(
  cacheKey: string,
  result: WallpaperPageResult,
): void {
  if (result.items.length === 0) return;
  try {
    const now = Date.now();
    const store: Record<string, CachedWallpaperListEntry> = {};
    const raw = window.localStorage.getItem(STORAGE_WALLPAPER_LIST_CACHE_KEY);
    if (raw) {
      const parsed: unknown = JSON.parse(raw);
      if (parsed && typeof parsed === 'object') {
        for (const [k, v] of Object.entries(parsed as Record<string, unknown>)) {
          if (!v || typeof v !== 'object') continue;
          const rec = v as Record<string, unknown>;
          if (
            typeof rec.cachedAt === 'number' &&
            rec.cachedAt <= now &&
            now - rec.cachedAt <= WALLPAPER_LIST_STALE_MAX_AGE_MS &&
            Array.isArray(rec.items)
          ) {
            store[k] = {
              cachedAt: rec.cachedAt,
              items: rec.items as WallpaperItem[],
              hasMore:
                typeof rec.hasMore === 'boolean' ? rec.hasMore : undefined,
              total: typeof rec.total === 'number' ? rec.total : undefined,
            };
          }
        }
      }
    }
    store[cacheKey] = {
      cachedAt: now,
      items: result.items,
      hasMore: result.hasMore,
      total: result.total,
    };

    const keys = Object.keys(store);
    if (keys.length > WALLPAPER_LIST_CACHE_MAX_ENTRIES) {
      keys.sort((a, b) => (store[a]?.cachedAt ?? 0) - (store[b]?.cachedAt ?? 0));
      const excess = keys.length - WALLPAPER_LIST_CACHE_MAX_ENTRIES;
      for (let i = 0; i < excess; i += 1) {
        const oldestKey = keys[i];
        if (oldestKey) {
          delete store[oldestKey];
        }
      }
    }

    window.localStorage.setItem(
      STORAGE_WALLPAPER_LIST_CACHE_KEY,
      JSON.stringify(store),
    );
  } catch {
    // Ignore storage quota or private-mode errors.
  }
}

function isAbortError(err: unknown, signal?: AbortSignal): boolean {
  return (
    Boolean(signal?.aborted) ||
    (err instanceof DOMException && err.name === 'AbortError')
  );
}

function isTransientNetworkError(err: unknown): boolean {
  if (err instanceof TypeError) return true;
  if (err instanceof Error) {
    return /failed to fetch|load failed|networkerror|network request failed/i.test(
      err.message,
    );
  }
  return false;
}

function normalizeWallpaperFetchError(err: unknown): Error {
  if (isTransientNetworkError(err)) {
    return new Error(WALLPAPER_NETWORK_ERROR_MESSAGE);
  }
  if (err instanceof Error && err.message) {
    return err;
  }
  return new Error(WALLPAPER_NETWORK_ERROR_MESSAGE);
}

function delayWithAbort(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise<void>((resolve, reject) => {
    if (signal?.aborted) {
      reject(new DOMException('The operation was aborted.', 'AbortError'));
      return;
    }
    const onAbort = (): void => {
      window.clearTimeout(timer);
      reject(new DOMException('The operation was aborted.', 'AbortError'));
    };
    const timer = window.setTimeout(() => {
      signal?.removeEventListener('abort', onAbort);
      resolve();
    }, ms);
    signal?.addEventListener('abort', onAbort, { once: true });
  });
}

/**
 * Fetches a page of normalized remote wallpapers (`bing` or `wallhaven`) along
 * with pagination metadata (`hasMore`, `total`) through the Go gateway proxy,
 * backed by a bounded 30-minute localStorage cache with stale-on-error fallback.
 */
export async function fetchRemoteWallpapersPage(
  source: 'bing' | 'wallhaven',
  query: RemoteWallpaperQuery = {},
  signal?: AbortSignal,
  forceRefresh = false,
): Promise<WallpaperPageResult> {
  const cacheKey = buildWallpaperListCacheKey(source, query);
  if (!forceRefresh) {
    const cached = readWallpaperListCache(cacheKey, source, false);
    if (cached) {
      return cached;
    }
  }

  const params = new URLSearchParams({
    source: source === 'wallhaven' ? 'wh' : source,
  });
  if (source === 'wallhaven') {
    if (query.category) params.set('category', query.category);
    if (query.sort) params.set('sort', query.sort);
    if (query.page !== undefined) params.set('page', String(query.page));
  } else if (query.page !== undefined) {
    params.set('page', String(query.page));
  }

  const endpoint = `/api/wallpapers?${params.toString()}`;
  const fetchInit: RequestInit = {
    method: 'GET',
    headers: { Accept: 'application/json' },
    signal,
    ...(forceRefresh ? { cache: 'no-store' as RequestCache } : {}),
  };

  try {
    let resp: Response;
    try {
      resp = await fetch(endpoint, fetchInit);
    } catch (firstErr) {
      if (isAbortError(firstErr, signal) || !isTransientNetworkError(firstErr)) {
        throw firstErr;
      }
      await delayWithAbort(WALLPAPER_FETCH_RETRY_DELAY_MS, signal);
      resp = await fetch(endpoint, fetchInit);
    }

    if (!resp.ok) {
      throw new Error(`壁纸服务响应异常 (${resp.status})`);
    }

    const data = (await resp.json()) as Partial<WallpaperListResponse>;
    const list = Array.isArray(data.wallpapers) ? data.wallpapers : [];
    const normalized: WallpaperItem[] = list
      .filter(
        (item): item is WallpaperWireItem =>
          Boolean(item) &&
          typeof item.id === 'string' &&
          typeof item.full_url === 'string' &&
          isSafeWallpaperUrl(item.full_url),
      )
      .map((item) => ({
        id: item.id,
        title: item.title || '精选壁纸',
        source,
        thumbUrl:
          typeof item.thumb_url === 'string' && isSafeWallpaperUrl(item.thumb_url)
            ? item.thumb_url
            : item.full_url,
        fullUrl: item.full_url,
        cssBackground: '',
      }));

    const hasMore =
      typeof data.has_more === 'boolean'
        ? data.has_more
        : source === 'wallhaven'
          ? normalized.length > 0 &&
            (query.page ?? WALLHAVEN_MIN_PAGE) < WALLHAVEN_MAX_PAGE
          : normalized.length >= BING_PAGE_SIZE;
    const total = typeof data.total === 'number' ? data.total : null;
    const pageResult: WallpaperPageResult = {
      items: normalized,
      hasMore,
      total,
    };

    writeWallpaperListCache(cacheKey, pageResult);
    return pageResult;
  } catch (err) {
    if (isAbortError(err, signal)) {
      throw err;
    }
    if (!forceRefresh) {
      const stale = readWallpaperListCache(cacheKey, source, true);
      if (stale) {
        return stale;
      }
    }
    throw normalizeWallpaperFetchError(err);
  }
}

/**
 * Fetches normalized remote wallpapers (`bing` or `wallhaven`) through the Go
 * gateway in-memory JSON proxy, backed by a bounded 30-minute localStorage
 * cache for instant gallery loading across tab switches and page refreshes.
 */
export async function fetchRemoteWallpapers(
  source: 'bing' | 'wallhaven',
  query: RemoteWallpaperQuery = {},
  signal?: AbortSignal,
): Promise<WallpaperItem[]> {
  const result = await fetchRemoteWallpapersPage(source, query, signal);
  return result.items;
}

function encodeBase64Url(input: string): string {
  const bytes = new TextEncoder().encode(input);
  let binary = '';
  for (let i = 0; i < bytes.length; i += 1) {
    binary += String.fromCharCode(bytes[i] ?? 0);
  }
  return window
    .btoa(binary)
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/g, '');
}

/**
 * Builds the safe gateway memory-cached image proxy URL for a validated
 * remote wallpaper URL, or returns null if the URL is rejected.
 */
export function buildWallpaperImageUrl(rawUrl: string): string | null {
  if (!isSafeWallpaperUrl(rawUrl)) return null;
  const params = new URLSearchParams({ u: encodeBase64Url(rawUrl) });
  return `/api/wallpapers/image?${params.toString()}`;
}

/**
 * Formats a validated wallpaper URL into a safe CSS `url("...")` pointing to
 * the gateway memory-LRU image proxy endpoint. Returns null if rejected.
 */
export function formatProxiedCssImageUrl(rawUrl: string): string | null {
  const proxiedUrl = buildWallpaperImageUrl(rawUrl);
  if (!proxiedUrl) return null;
  const escaped = proxiedUrl
    .replace(/\\/g, '%5C')
    .replace(/"/g, '%22')
    .replace(/\)/g, '%29');
  return `url("${escaped}")`;
}

/**
 * Loads and decodes a wallpaper image offscreen and resolves with the decoded
 * `HTMLImageElement` so callers can retain a strong reference in memory.
 */
export function decodeWallpaperImage(url: string): Promise<HTMLImageElement> {
  return new Promise<HTMLImageElement>((resolve, reject) => {
    const img = new Image();
    img.decoding = 'async';
    let settled = false;
    const finishOk = (): void => {
      if (settled) return;
      settled = true;
      resolve(img);
    };
    const handleLoad = (): void => {
      if (typeof img.decode === 'function') {
        void img.decode().then(finishOk, finishOk);
      } else {
        finishOk();
      }
    };
    img.onload = handleLoad;
    img.onerror = () => {
      if (settled) return;
      settled = true;
      reject(new Error('壁纸图片加载失败'));
    };
    img.src = url;
    if (img.complete && img.naturalWidth > 0) {
      handleLoad();
    }
  });
}

/**
 * Loads and decodes a wallpaper image offscreen so it can be atomically
 * swapped into the background without progressive line-by-line painting.
 */
export async function preloadWallpaperImage(url: string): Promise<void> {
  await decodeWallpaperImage(url);
}

/**
 * Client-side sliding window preloader that keeps up to `WALLPAPER_WINDOW_SIZE`
 * upcoming unique wallpapers sequentially decoded in memory (concurrency = 1)
 * for instant 0ms random switching. Uses a non-repeating shuffle bag (`shownIds`)
 * and coalesces rapid clicks onto the active in-flight preload.
 */
export class WallpaperSlidingWindow {
  private readonly windowSize: number;
  private readonly readyQueue: PreloadedWallpaperEntry[] = [];
  private readonly shownIds = new Set<string>();
  private readonly inflightIds = new Set<string>();
  private readonly failedIds = new Set<string>();
  private pool: WallpaperItem[] = [];
  private activeId: string | null = null;
  private running = false;
  private paused = false;
  private isPreloading = false;
  private inflightPromise: Promise<PreloadedWallpaperEntry | null> | null = null;
  private generation = 0;

  constructor(windowSize = WALLPAPER_WINDOW_SIZE) {
    this.windowSize = Math.max(1, windowSize);
  }

  /** Returns whether background preloading is currently active. */
  isRunning(): boolean {
    return this.running;
  }

  /** Temporarily pauses scheduling new background prefetches (e.g., while gallery is open). */
  pause(): void {
    this.paused = true;
  }

  /** Resumes background prefetching without discarding already-decoded wallpapers. */
  resume(): void {
    if (!this.paused) return;
    this.paused = false;
    if (this.running) {
      this.scheduleFill();
    }
  }

  /** Starts background preloading for the given wallpaper pool and active ID. */
  start(pool: readonly WallpaperItem[], activeId: string | null): void {
    this.running = true;
    this.paused = false;
    this.setPool(pool, activeId);
  }

  /** Stops background preloading and releases all cached decoded images. */
  stop(): void {
    this.running = false;
    this.paused = false;
    this.generation += 1;
    this.isPreloading = false;
    this.inflightPromise = null;
    this.readyQueue.length = 0;
    this.shownIds.clear();
    this.inflightIds.clear();
    this.failedIds.clear();
  }

  /** Replaces the candidate pool (deduplicated by ID) and triggers refilling. */
  setPool(items: readonly WallpaperItem[], activeId: string | null): void {
    const seen = new Set<string>();
    const deduped: WallpaperItem[] = [];
    for (const item of items) {
      if (!seen.has(item.id)) {
        seen.add(item.id);
        deduped.push(item);
      }
    }
    this.pool = deduped;
    this.activeId = activeId;
    this.failedIds.clear();

    // Retain shown history only for items still present in the pool (plus activeId).
    for (const id of [...this.shownIds]) {
      if (!seen.has(id) && id !== activeId) {
        this.shownIds.delete(id);
      }
    }
    if (activeId !== null) {
      this.shownIds.add(activeId);
    }

    // Prune readyQueue entries that are no longer in the pool or match activeId.
    for (let i = this.readyQueue.length - 1; i >= 0; i -= 1) {
      const entry = this.readyQueue[i];
      if (!entry || !seen.has(entry.item.id) || entry.item.id === activeId) {
        this.readyQueue.splice(i, 1);
      }
    }

    if (this.running) {
      this.scheduleFill();
    }
  }

  /**
   * Appends unique wallpapers to the existing pool without resetting shown
   * history or clearing already-decoded entries, then schedules refilling.
   */
  appendPool(items: readonly WallpaperItem[]): void {
    if (items.length === 0) return;
    const existingIds = new Set(this.pool.map((item) => item.id));
    let added = false;
    for (const item of items) {
      if (!existingIds.has(item.id)) {
        existingIds.add(item.id);
        this.pool.push(item);
        added = true;
      }
    }
    if (added && this.running) {
      this.scheduleFill();
    }
  }

  /** Returns the number of pool wallpapers not yet shown and not marked failed. */
  getRemainingUnshownCount(): number {
    let count = 0;
    for (const item of this.pool) {
      if (!this.shownIds.has(item.id) && !this.failedIds.has(item.id)) {
        count += 1;
      }
    }
    return count;
  }

  /** Updates the currently active wallpaper ID and refills the window if needed. */
  setActiveId(activeId: string | null): void {
    this.activeId = activeId;
    if (activeId !== null) {
      this.shownIds.add(activeId);
    }
    this.pruneQueuedId(activeId);
    if (this.running) {
      this.scheduleFill();
    }
  }

  /**
   * Pops the next already-decoded wallpaper from the front of the sliding
   * window and immediately schedules 1 new background preload to keep the
   * window full. Returns null if no decoded wallpaper is currently ready.
   */
  popNext(excludeId: string | null): PreloadedWallpaperEntry | null {
    while (this.readyQueue.length > 0) {
      const entry = this.readyQueue.shift();
      if (!entry) break;
      if (excludeId !== null && entry.item.id === excludeId) {
        continue;
      }
      if (this.shownIds.has(entry.item.id)) {
        continue;
      }
      this.activeId = entry.item.id;
      this.shownIds.add(entry.item.id);
      if (this.running) {
        this.scheduleFill();
      }
      return entry;
    }
    if (this.running) {
      this.scheduleFill();
    }
    return null;
  }

  /**
   * Returns the next decoded wallpaper, coalescing onto the single active
   * in-flight preload when rapid clicks drain `readyQueue` and silently
   * advancing past failed candidates until one succeeds or the pool is empty.
   */
  async waitForNext(excludeId: string | null): Promise<PreloadedWallpaperEntry | null> {
    const immediate = this.popNext(excludeId);
    if (immediate) return immediate;

    if (!this.running || this.pool.length === 0) {
      return null;
    }

    const gen = this.generation;
    const maxAttempts = Math.max(this.pool.length + 1, 2);

    for (let attempt = 0; attempt < maxAttempts; attempt += 1) {
      if (!this.running || gen !== this.generation) {
        return null;
      }
      if (!this.inflightPromise) {
        this.scheduleFill();
      }
      const pending = this.inflightPromise;
      if (!pending) {
        return this.popNext(excludeId);
      }
      await pending;
      if (!this.running || gen !== this.generation) {
        return null;
      }
      const ready = this.popNext(excludeId);
      if (ready) {
        return ready;
      }
    }
    return null;
  }

  private pruneQueuedId(targetId: string | null): void {
    if (targetId === null) return;
    for (let i = this.readyQueue.length - 1; i >= 0; i -= 1) {
      if (this.readyQueue[i]?.item.id === targetId) {
        this.readyQueue.splice(i, 1);
      }
    }
  }

  private pickNextCandidate(): WallpaperItem | null {
    if (this.pool.length === 0) return null;
    const queuedIds = new Set(this.readyQueue.map((entry) => entry.item.id));
    let candidates = this.pool.filter(
      (item) =>
        item.id !== this.activeId &&
        !this.shownIds.has(item.id) &&
        !queuedIds.has(item.id) &&
        !this.inflightIds.has(item.id) &&
        !this.failedIds.has(item.id),
    );

    // Entire pool exhausted: reset shuffle bag keeping only activeId & queued items.
    if (candidates.length === 0 && this.shownIds.size > 0) {
      const recyclable = this.pool.filter(
        (item) =>
          item.id !== this.activeId &&
          !queuedIds.has(item.id) &&
          !this.inflightIds.has(item.id) &&
          !this.failedIds.has(item.id),
      );
      if (recyclable.length > 0) {
        this.shownIds.clear();
        if (this.activeId !== null) {
          this.shownIds.add(this.activeId);
        }
        candidates = recyclable;
      }
    }

    if (candidates.length === 0) return null;
    const idx = Math.floor(Math.random() * candidates.length);
    return candidates[idx] ?? candidates[0] ?? null;
  }

  private scheduleFill(): void {
    if (
      !this.running ||
      this.paused ||
      this.isPreloading ||
      this.readyQueue.length >= this.windowSize
    ) {
      return;
    }

    const candidate = this.pickNextCandidate();
    if (!candidate) return;

    this.isPreloading = true;
    this.inflightIds.add(candidate.id);
    const gen = this.generation;

    const loadPromise: Promise<HTMLImageElement | null> = candidate.fullUrl
      ? (() => {
          const proxiedUrl = buildWallpaperImageUrl(candidate.fullUrl);
          if (!proxiedUrl) {
            return Promise.reject(new Error('壁纸地址无效'));
          }
          return decodeWallpaperImage(proxiedUrl);
        })()
      : Promise.resolve(null);

    const trackedPromise: Promise<PreloadedWallpaperEntry | null> = loadPromise
      .then((image): PreloadedWallpaperEntry | null => {
        if (
          gen !== this.generation ||
          !this.running ||
          this.readyQueue.length >= this.windowSize
        ) {
          return null;
        }
        if (
          candidate.id !== this.activeId &&
          !this.shownIds.has(candidate.id) &&
          !this.readyQueue.some((entry) => entry.item.id === candidate.id)
        ) {
          const entry: PreloadedWallpaperEntry = { item: candidate, image };
          this.readyQueue.push(entry);
          return entry;
        }
        return null;
      })
      .catch((): null => {
        if (gen === this.generation) {
          this.failedIds.add(candidate.id);
        }
        return null;
      })
      .finally(() => {
        if (gen !== this.generation) return;
        this.inflightIds.delete(candidate.id);
        this.isPreloading = false;
        if (this.inflightPromise === trackedPromise) {
          this.inflightPromise = null;
        }
        if (this.running && this.readyQueue.length < this.windowSize) {
          this.scheduleFill();
        }
      });

    this.inflightPromise = trackedPromise;
  }
}

/**
 * Builds the safe gateway streaming download URL for an image wallpaper, or
 * returns null for non-downloadable solid/gradient presets or unsafe URLs.
 */
export function buildWallpaperDownloadUrl(item: WallpaperItem | null): string | null {
  if (!item || !isSafeWallpaperUrl(item.fullUrl)) return null;
  const params = new URLSearchParams({
    u: encodeBase64Url(item.fullUrl),
    name: item.id,
  });
  return `/api/wallpapers/download?${params.toString()}`;
}
