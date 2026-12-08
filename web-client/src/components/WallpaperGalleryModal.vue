<script setup lang="ts">
import { onBeforeUnmount, reactive, ref } from 'vue';
import {
  WALLHAVEN_CATEGORIES,
  WALLHAVEN_SORTS,
  type WallhavenCategory,
  type WallhavenSort,
  type WallpaperItem,
  type WallpaperSource,
  buildWallpaperImageUrl,
  isWallpaperFavorited,
} from '../game/wallpapers';

export type WallpaperGalleryTab = WallpaperSource | 'favorites';

const WALLPAPER_SKELETON_COUNT = 8;
const MAX_THUMB_RETRIES = 2;
const THUMB_RETRY_DELAYS_MS = [600, 1800];

defineProps<{
  visible: boolean;
  tab: WallpaperGalleryTab;
  wallhavenCategory: WallhavenCategory;
  wallhavenSort: WallhavenSort;
  loading: boolean;
  loadingMore: boolean;
  hasMore: boolean;
  error: string;
  items: readonly WallpaperItem[];
  activeWallpaper: WallpaperItem | null;
  favoriteWallpapers: readonly WallpaperItem[];
  boardOpacity: number;
  minBoardOpacity: number;
  maxBoardOpacity: number;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'select-tab', tab: WallpaperGalleryTab): void;
  (e: 'select-category', category: WallhavenCategory): void;
  (e: 'select-sort', sort: WallhavenSort): void;
  (e: 'next-batch'): void;
  (e: 'retry', source: 'wallhaven' | 'bing'): void;
  (e: 'apply', item: WallpaperItem): void;
  (e: 'toggle-favorite', item: WallpaperItem): void;
  (e: 'download', item: WallpaperItem): void;
  (e: 'clear'): void;
  (e: 'update:boardOpacity', value: number): void;
  (e: 'grid-scroll', ev: Event): void;
}>();

const gridScrollEl = ref<HTMLElement | null>(null);
const thumbRetryCount = reactive<Record<string, number>>({});
const thumbFailed = reactive<Record<string, boolean>>({});
const thumbLoaded = reactive<Record<string, boolean>>({});
const thumbRetryTimers = new Map<string, number>();

function getThumbSrc(item: WallpaperItem): string {
  const base = buildWallpaperImageUrl(item.thumbUrl) ?? item.thumbUrl;
  const attempt = thumbRetryCount[item.id] ?? 0;
  if (attempt <= 0) return base;
  const sep = base.includes('?') ? '&' : '?';
  return `${base}${sep}_r=${attempt}`;
}

function handleThumbLoad(id: string): void {
  thumbLoaded[id] = true;
  thumbFailed[id] = false;
  const timer = thumbRetryTimers.get(id);
  if (timer !== undefined) {
    window.clearTimeout(timer);
    thumbRetryTimers.delete(id);
  }
}

function handleThumbError(id: string): void {
  const current = thumbRetryCount[id] ?? 0;
  if (current < MAX_THUMB_RETRIES) {
    if (thumbRetryTimers.has(id)) return;
    const delay = THUMB_RETRY_DELAYS_MS[current] ?? 1500;
    const timer = window.setTimeout(() => {
      thumbRetryTimers.delete(id);
      thumbRetryCount[id] = current + 1;
    }, delay);
    thumbRetryTimers.set(id, timer);
  } else {
    thumbFailed[id] = true;
  }
}

function retryThumbManually(id: string): void {
  thumbFailed[id] = false;
  thumbLoaded[id] = false;
  thumbRetryCount[id] = (thumbRetryCount[id] ?? 0) + 1;
}

onBeforeUnmount(() => {
  for (const timer of thumbRetryTimers.values()) {
    window.clearTimeout(timer);
  }
  thumbRetryTimers.clear();
});

function handleOpacityInput(ev: Event): void {
  const input = ev.target as HTMLInputElement | null;
  if (!input) return;
  emit('update:boardOpacity', Number(input.value));
}

function resetScrollTop(): void {
  if (gridScrollEl.value) {
    gridScrollEl.value.scrollTop = 0;
  }
}

defineExpose({ resetScrollTop });
</script>

<template>
  <Transition name="modal-fade">
    <div
      v-if="visible"
      class="wallpaper-modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="壁纸库"
      @click.self="emit('close')"
      @contextmenu.prevent
    >
      <div class="wallpaper-modal">
        <aside class="wp-sidebar">
          <div class="wp-sidebar-title">壁纸库</div>
          <nav class="wp-tab-list" aria-label="壁纸来源分类">
            <button
              class="wp-tab-btn"
              :class="{ active: tab === 'wallhaven' }"
              type="button"
              @click="emit('select-tab', 'wallhaven')"
            >
              <span class="wp-tab-icon wp-tab-letter">W</span>
              <span>Wallhaven</span>
            </button>
            <button
              class="wp-tab-btn"
              :class="{ active: tab === 'bing' }"
              type="button"
              @click="emit('select-tab', 'bing')"
            >
              <svg class="wp-tab-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9">
                <path d="M6 3v14l5.5 3.2L18 16.5v-4.2l-6.2-2.2 1.8 4.4-3.6 2V5.3L6 3z" stroke-linejoin="round" />
              </svg>
              <span>必应壁纸</span>
            </button>
            <button
              class="wp-tab-btn"
              :class="{ active: tab === 'solid' }"
              type="button"
              @click="emit('select-tab', 'solid')"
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
              :class="{ active: tab === 'favorites' }"
              type="button"
              @click="emit('select-tab', 'favorites')"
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
              :min="minBoardOpacity"
              :max="maxBoardOpacity"
              :value="boardOpacity"
              aria-label="棋盘不透明度"
              @input="handleOpacityInput"
            />
          </div>

          <div class="wp-sidebar-footer">
            <button
              class="wp-reset-btn"
              type="button"
              :disabled="!activeWallpaper"
              @click="emit('clear')"
            >
              恢复默认背景
            </button>
          </div>
        </aside>

        <section class="wp-content">
          <div class="wp-topbar">
            <div v-if="tab === 'wallhaven'" class="wp-filters">
              <div class="wp-pill-group">
                <button
                  v-for="cat in WALLHAVEN_CATEGORIES"
                  :key="cat.value"
                  class="wp-pill-btn"
                  :class="{ active: wallhavenCategory === cat.value }"
                  type="button"
                  @click="emit('select-category', cat.value)"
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
                  @click="emit('select-sort', opt.value)"
                >
                  {{ opt.label }}
                </button>
                <button
                  class="wp-sort-btn wp-batch-btn"
                  type="button"
                  :disabled="loading"
                  @click="emit('next-batch')"
                >
                  换一批
                </button>
              </div>
            </div>

            <div
              v-else-if="tab === 'bing' || tab === 'favorites'"
              class="wp-topbar-hint"
            >
              {{ tab === 'bing' ? '必应每日高清精选壁纸' : '我的收藏壁纸' }}
            </div>

            <button
              class="wp-close-btn"
              type="button"
              title="关闭"
              aria-label="关闭壁纸库"
              @click="emit('close')"
            >
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                <path d="M6 6l12 12M18 6L6 18" stroke-linecap="round" />
              </svg>
            </button>
          </div>

          <div
            ref="gridScrollEl"
            class="wp-grid-scroll"
            @scroll="emit('grid-scroll', $event)"
          >
            <div v-if="loading" class="wp-grid">
              <div
                v-for="idx in WALLPAPER_SKELETON_COUNT"
                :key="`wp-skel-${idx}`"
                class="wp-card wp-skeleton-card"
              />
            </div>

            <div v-else-if="error" class="wp-error-state">
              <p class="wp-error-text">{{ error }}</p>
              <button
                v-if="tab === 'wallhaven' || tab === 'bing'"
                class="wp-retry-btn"
                type="button"
                @click="emit('retry', tab)"
              >
                重新加载
              </button>
            </div>

            <template v-else>
              <div
                v-if="tab === 'favorites' && items.length === 0"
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
                  v-for="item in items"
                  :key="item.id"
                  class="wp-card"
                  :class="{ active: activeWallpaper?.id === item.id }"
                  role="button"
                  tabindex="0"
                  :title="item.title"
                  @click="emit('apply', item)"
                  @keydown.enter.prevent="emit('apply', item)"
                >
                  <template v-if="item.thumbUrl">
                    <img
                      v-if="!thumbFailed[item.id]"
                      :src="getThumbSrc(item)"
                      alt=""
                      class="wp-card-img"
                      :class="{ loaded: Boolean(thumbLoaded[item.id]) }"
                      loading="lazy"
                      decoding="async"
                      @load="handleThumbLoad(item.id)"
                      @error="handleThumbError(item.id)"
                    />
                    <button
                      v-else
                      type="button"
                      class="wp-card-retry"
                      @click.stop="retryThumbManually(item.id)"
                    >
                      点击重试
                    </button>
                  </template>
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
                    @click.stop="emit('toggle-favorite', item)"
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
                      @click.stop="emit('download', item)"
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
                v-if="(tab === 'wallhaven' || tab === 'bing') && loadingMore"
                class="wp-grid-footer"
              >
                <span class="wp-loading-more-text">加载中…</span>
              </div>
              <div
                v-else-if="
                  items.length > 0 &&
                  ((tab !== 'wallhaven' && tab !== 'bing') || !hasMore)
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
</template>

<style scoped>
button {
  touch-action: manipulation;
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

.wp-opacity-slider {
  width: 100%;
  height: 4px;
  margin: 2px 0 0;
  border-radius: 999px;
  accent-color: #3b82f6;
  cursor: pointer;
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
  margin-left: auto;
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

.wp-grid-scroll::-webkit-scrollbar {
  width: 5px;
  height: 5px;
}

.wp-grid-scroll::-webkit-scrollbar-track {
  background: transparent;
}

.wp-grid-scroll::-webkit-scrollbar-thumb {
  background: rgba(255, 255, 255, 0.14);
  border-radius: 999px;
}

.wp-grid-scroll::-webkit-scrollbar-thumb:hover {
  background: rgba(255, 255, 255, 0.26);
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
  transition: transform 0.25s ease, opacity 0.2s ease;
}

.wp-card-img {
  opacity: 0;
}

.wp-card-img.loaded {
  opacity: 1;
}

.wp-card-retry {
  width: 100%;
  height: 100%;
  border: none;
  background: transparent;
  color: rgba(255, 255, 255, 0.52);
  font-size: 12px;
  cursor: pointer;
  display: flex;
  align-items: center;
  justify-content: center;
}

.wp-card-retry:hover {
  color: rgba(255, 255, 255, 0.85);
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
</style>
