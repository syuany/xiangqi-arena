<script setup lang="ts">
import { ref } from 'vue';

defineProps<{
  visible: boolean;
  x: number;
  y: number;
  isSwitchingRandom: boolean;
  hasWallpaper: boolean;
  hasDownloadUrl: boolean;
  isFavorited: boolean;
  boardOpacity: number;
  minBoardOpacity: number;
  maxBoardOpacity: number;
}>();

const emit = defineEmits<{
  (e: 'random'): void;
  (e: 'download'): void;
  (e: 'toggle-favorite'): void;
  (e: 'open-gallery'): void;
  (e: 'clear'): void;
  (e: 'update:boardOpacity', value: number): void;
}>();

const menuEl = ref<HTMLElement | null>(null);

function handleOpacityInput(ev: Event): void {
  const input = ev.target as HTMLInputElement | null;
  if (!input) return;
  emit('update:boardOpacity', Number(input.value));
}

function containsTarget(target: Node | null): boolean {
  return Boolean(menuEl.value && target && menuEl.value.contains(target));
}

defineExpose({ containsTarget });
</script>

<template>
  <Transition name="ctx-fade">
    <div
      v-if="visible"
      ref="menuEl"
      class="wallpaper-context-menu"
      :style="{
        left: `${x}px`,
        top: `${y}px`,
      }"
      role="menu"
      aria-label="对局背景菜单"
      @contextmenu.prevent
    >
      <div
        class="wp-ctx-row wp-ctx-row-split"
        role="menuitem"
        tabindex="0"
        @click="emit('random')"
        @keydown.enter.prevent="emit('random')"
      >
        <span class="wp-ctx-label">
          {{ isSwitchingRandom ? '切换中…' : '换壁纸' }}
        </span>
        <span class="wp-ctx-inline-actions">
          <button
            class="wp-ctx-icon-btn"
            type="button"
            title="下载当前壁纸"
            aria-label="下载当前壁纸"
            :disabled="!hasDownloadUrl"
            @click.stop="emit('download')"
          >
            <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
              <path d="M12 3v12" stroke-linecap="round" />
              <path d="M7 11l5 5 5-5" stroke-linecap="round" stroke-linejoin="round" />
              <path d="M4 19h16" stroke-linecap="round" />
            </svg>
          </button>
          <button
            class="wp-ctx-icon-btn"
            :class="{ favorited: isFavorited }"
            type="button"
            :title="isFavorited ? '取消收藏当前壁纸' : '收藏当前壁纸'"
            :aria-label="isFavorited ? '取消收藏当前壁纸' : '收藏当前壁纸'"
            :disabled="!hasWallpaper"
            @click.stop="emit('toggle-favorite')"
          >
            <svg
              viewBox="0 0 24 24"
              :fill="isFavorited ? 'currentColor' : 'none'"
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
        @click="emit('open-gallery')"
      >
        <span class="wp-ctx-label">壁纸库</span>
        <span class="wp-ctx-kbd">Ctrl+G</span>
      </button>

      <button
        class="wp-ctx-row"
        type="button"
        role="menuitem"
        :disabled="!hasWallpaper"
        @click="emit('clear')"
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
          :min="minBoardOpacity"
          :max="maxBoardOpacity"
          :value="boardOpacity"
          aria-label="棋盘不透明度"
          @input="handleOpacityInput"
          @click.stop
          @pointerdown.stop
        />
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
</style>
