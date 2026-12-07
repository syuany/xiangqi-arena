<script setup lang="ts">
import { ref } from 'vue';
import { getSkinPreviewImageUrl } from '../game/boardRenderer';
import {
  AiDifficulty,
  type AiDifficultyValue,
  Side,
  type SideValue,
  type SkinItem,
} from '../game/types';

interface DifficultyOption {
  value: AiDifficultyValue;
  label: string;
}

const AI_DIFFICULTY_OPTIONS: readonly DifficultyOption[] = [
  { value: AiDifficulty.EASY, label: '入门' },
  { value: AiDifficulty.MEDIUM, label: '进阶' },
  { value: AiDifficulty.MASTER, label: '大师' },
];

defineProps<{
  isPvPRoom: boolean;
  isPvERoom: boolean;
  selectedAiDifficulty: AiDifficultyValue;
  preferredPvESide: SideValue;
  isMatching: boolean;
  isRequestingUndo: boolean;
  canUndo: boolean;
  pvpUndoRemaining: number;
  isUndoSupportedForRoom: boolean;
  hasActiveReplay: boolean;
  showAiSkinPicker: boolean;
  ownedPieceSkins: readonly SkinItem[];
  effectiveAiPieceSkinId: number;
  isOfferingDraw: boolean;
  canOfferDraw: boolean;
  pvpDrawRemaining: number;
  canResign: boolean;
  canSaveReplay: boolean;
  isFullscreen: boolean;
  isMuted: boolean;
  hasBattleWallpaper: boolean;
}>();

const emit = defineEmits<{
  (e: 'update:selectedAiDifficulty', value: AiDifficultyValue): void;
  (e: 'select-preferred-side', side: SideValue): void;
  (e: 'new-pve-game'): void;
  (e: 'undo'): void;
  (e: 'toggle-ai-skin-picker'): void;
  (e: 'close-ai-skin-picker'): void;
  (e: 'select-ai-piece-skin', skinId: number, name: string): void;
  (e: 'offer-draw'): void;
  (e: 'resign'): void;
  (e: 'flip-board'): void;
  (e: 'save-replay'): void;
  (e: 'toggle-fullscreen'): void;
  (e: 'toggle-sound'): void;
  (e: 'leave-room'): void;
}>();

const aiSkinPickerRef = ref<HTMLElement | null>(null);

function containsAiSkinTarget(target: Node | null): boolean {
  return Boolean(
    aiSkinPickerRef.value && target && aiSkinPickerRef.value.contains(target),
  );
}

defineExpose({
  containsAiSkinTarget,
});
</script>

<template>
  <!-- Dedicated minimalist action column flush to the right of the board -->
  <aside
    class="board-toolbar"
    :class="{
      'is-fullscreen': isFullscreen,
      'has-battle-wallpaper': hasBattleWallpaper,
    }"
    aria-label="对局功能栏"
  >
    <template v-if="!isPvPRoom">
      <div class="difficulty-group" role="group" aria-label="难度选择">
        <span class="toolbar-group-label">难度</span>
        <button
          v-for="opt in AI_DIFFICULTY_OPTIONS"
          :key="opt.value"
          class="diff-pill"
          :class="{ active: selectedAiDifficulty === opt.value }"
          @click="emit('update:selectedAiDifficulty', opt.value)"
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
          @click="emit('select-preferred-side', Side.RED)"
        >
          执红
        </button>
        <button
          class="diff-pill"
          :class="{ active: preferredPvESide === Side.BLACK }"
          type="button"
          title="下次新对局执黑后手"
          @click="emit('select-preferred-side', Side.BLACK)"
        >
          执黑
        </button>
      </div>

      <div class="toolbar-divider" />

      <button
        class="tool-btn"
        :disabled="isMatching"
        title="按当前难度与执子设置开始新的人机对局"
        @click="emit('new-pve-game')"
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
            ? pvpUndoRemaining <= 0
              ? '本局悔棋次数已用完（最多 3 次）'
              : `刚落子后可向对手请求悔棋（剩余 ${pvpUndoRemaining} 次）`
            : '悔棋'
      "
      @click="emit('undo')"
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
      <span>{{
        isRequestingUndo
          ? '等待中'
          : isPvPRoom
            ? `悔棋(${pvpUndoRemaining})`
            : '悔棋'
      }}</span>
    </button>

    <div v-if="!isPvPRoom" ref="aiSkinPickerRef" class="ai-skin-wrap">
      <button
        class="tool-btn"
        :class="{ active: showAiSkinPicker }"
        :disabled="hasActiveReplay"
        :title="
          hasActiveReplay
            ? '复盘模式不支持切换对手皮肤'
            : '切换 AI 棋子皮肤（已拥有）'
        "
        @click="emit('toggle-ai-skin-picker')"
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

      <div
        v-if="showAiSkinPicker"
        class="ai-skin-popover"
        role="dialog"
        aria-label="选择 AI 棋子皮肤"
      >
        <div class="ai-skin-header">
          <span>AI 棋子皮肤</span>
          <button
            class="ai-skin-close"
            type="button"
            aria-label="关闭"
            @click="emit('close-ai-skin-picker')"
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
            @click="emit('select-ai-piece-skin', item.skin_id, item.name)"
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
      :title="
        isPvERoom
          ? '向 AI 请求和棋'
          : pvpDrawRemaining <= 0
            ? '本局提和次数已用完（最多 3 次）'
            : `向对手请求和棋（剩余 ${pvpDrawRemaining} 次）`
      "
      @click="emit('offer-draw')"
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
      <span>{{
        isOfferingDraw
          ? isPvPRoom
            ? '等待中'
            : '评估中'
          : isPvPRoom
            ? `提和(${pvpDrawRemaining})`
            : '提和'
      }}</span>
    </button>

    <button
      class="tool-btn"
      :disabled="!canResign"
      title="认输"
      @click="emit('resign')"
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
      @click="emit('flip-board')"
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
      :disabled="!canSaveReplay"
      title="保存棋谱"
      @click="emit('save-replay')"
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
      @click="emit('toggle-fullscreen')"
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

    <slot name="chat" />

    <button
      class="tool-btn"
      :class="{ muted: isMuted }"
      :title="isMuted ? '开启音效' : '静音'"
      @click="emit('toggle-sound')"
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
      @click="emit('leave-room')"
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
      <span>离开</span>
    </button>
  </aside>
</template>

<style scoped>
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

.board-toolbar.is-fullscreen {
  background: transparent;
  border: none;
  box-shadow: none;
  backdrop-filter: none;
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

.board-toolbar.has-battle-wallpaper .tool-btn,
.board-toolbar.has-battle-wallpaper .diff-pill,
.board-toolbar.has-battle-wallpaper .toolbar-group-label {
  text-shadow: 0 1px 3px rgba(0, 0, 0, 0.78), 0 0 8px rgba(0, 0, 0, 0.45);
}

.board-toolbar.has-battle-wallpaper .tool-btn svg {
  filter: drop-shadow(0 1px 2px rgba(0, 0, 0, 0.72));
}

@media (max-width: 780px) {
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
}
</style>
