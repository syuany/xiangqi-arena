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

/** Maximum page index supported by the Wallhaven gateway proxy. */
export const WALLHAVEN_MAX_PAGE = 20;

/** Minimum page index supported by the Wallhaven gateway proxy. */
export const WALLHAVEN_MIN_PAGE = 1;

/** Number of upcoming wallpapers kept decoded ahead in the sliding window cache. */
export const WALLPAPER_WINDOW_SIZE = 5;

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

/** Loads the persisted battle room wallpaper from localStorage, or null if none. */
export function loadSavedWallpaper(): WallpaperItem | null {
  try {
    const raw = window.localStorage.getItem(STORAGE_WALLPAPER_KEY);
    if (!raw) return null;
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object') return null;
    const record = parsed as Record<string, unknown>;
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

/**
 * Fetches normalized remote wallpapers (`bing` or `wallhaven`) through the Go
 * gateway in-memory JSON proxy.
 */
export async function fetchRemoteWallpapers(
  source: 'bing' | 'wallhaven',
  query: RemoteWallpaperQuery = {},
  signal?: AbortSignal,
): Promise<WallpaperItem[]> {
  const params = new URLSearchParams({ source });
  if (source === 'wallhaven') {
    if (query.category) params.set('category', query.category);
    if (query.sort) params.set('sort', query.sort);
    if (query.page !== undefined) params.set('page', String(query.page));
  }

  const resp = await fetch(`/api/wallpapers?${params.toString()}`, {
    method: 'GET',
    headers: { Accept: 'application/json' },
    signal,
  });
  if (!resp.ok) {
    throw new Error(`壁纸服务响应异常 (${resp.status})`);
  }

  const data = (await resp.json()) as Partial<WallpaperListResponse>;
  const list = Array.isArray(data.wallpapers) ? data.wallpapers : [];
  return list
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
}

/**
 * Builds the safe gateway memory-cached image proxy URL for a validated
 * remote wallpaper URL, or returns null if the URL is rejected.
 */
export function buildWallpaperImageUrl(rawUrl: string): string | null {
  if (!isSafeWallpaperUrl(rawUrl)) return null;
  const params = new URLSearchParams({ url: rawUrl });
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
 * for instant 0ms random switching.
 */
export class WallpaperSlidingWindow {
  private readonly windowSize: number;
  private readonly readyQueue: PreloadedWallpaperEntry[] = [];
  private readonly inflightIds = new Set<string>();
  private readonly failedIds = new Set<string>();
  private pool: WallpaperItem[] = [];
  private activeId: string | null = null;
  private running = false;
  private isPreloading = false;
  private generation = 0;

  constructor(windowSize = WALLPAPER_WINDOW_SIZE) {
    this.windowSize = Math.max(1, windowSize);
  }

  /** Starts background preloading for the given wallpaper pool and active ID. */
  start(pool: readonly WallpaperItem[], activeId: string | null): void {
    this.running = true;
    this.setPool(pool, activeId);
  }

  /** Stops background preloading and releases all cached decoded images. */
  stop(): void {
    this.running = false;
    this.generation += 1;
    this.isPreloading = false;
    this.readyQueue.length = 0;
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
    this.pruneQueuedId(activeId);
    if (this.running) {
      this.scheduleFill();
    }
  }

  /** Updates the currently active wallpaper ID and refills the window if needed. */
  setActiveId(activeId: string | null): void {
    this.activeId = activeId;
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
      this.activeId = entry.item.id;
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
    const candidates = this.pool.filter(
      (item) =>
        item.id !== this.activeId &&
        !queuedIds.has(item.id) &&
        !this.inflightIds.has(item.id) &&
        !this.failedIds.has(item.id),
    );
    if (candidates.length === 0) return null;
    const idx = Math.floor(Math.random() * candidates.length);
    return candidates[idx] ?? candidates[0] ?? null;
  }

  private scheduleFill(): void {
    if (
      !this.running ||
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

    void loadPromise
      .then((image) => {
        if (
          gen !== this.generation ||
          !this.running ||
          this.readyQueue.length >= this.windowSize
        ) {
          return;
        }
        if (
          candidate.id !== this.activeId &&
          !this.readyQueue.some((entry) => entry.item.id === candidate.id)
        ) {
          this.readyQueue.push({ item: candidate, image });
        }
      })
      .catch(() => {
        if (gen === this.generation) {
          this.failedIds.add(candidate.id);
        }
      })
      .finally(() => {
        if (gen !== this.generation) return;
        this.inflightIds.delete(candidate.id);
        this.isPreloading = false;
        if (this.running && this.readyQueue.length < this.windowSize) {
          this.scheduleFill();
        }
      });
  }
}

/**
 * Builds the safe gateway streaming download URL for an image wallpaper, or
 * returns null for non-downloadable solid/gradient presets or unsafe URLs.
 */
export function buildWallpaperDownloadUrl(item: WallpaperItem | null): string | null {
  if (!item || !isSafeWallpaperUrl(item.fullUrl)) return null;
  const params = new URLSearchParams({
    url: item.fullUrl,
    name: item.id,
  });
  return `/api/wallpapers/download?${params.toString()}`;
}
