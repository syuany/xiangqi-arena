<script setup lang="ts">
import { ref } from 'vue';
import { type SavedReplay } from '../game/replayStorage';
import { AiDifficulty, type AiDifficultyValue, Side } from '../game/types';

defineProps<{
  replays: readonly SavedReplay[];
  activeReplayId: string | null;
  isInPlayingMatch: boolean;
}>();

const emit = defineEmits<{
  (e: 'import-file', ev: Event): void;
  (e: 'open-replay', item: SavedReplay): void;
  (e: 'delete-replay', id: string): void;
}>();

const fileInputRef = ref<HTMLInputElement | null>(null);

function triggerImport(): void {
  fileInputRef.value?.click();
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
</script>

<template>
  <div class="drawer-body">
    <div class="drawer-toolbar">
      <span class="muted-text">支持回放与导入本地棋谱</span>
      <button
        class="ghost-btn"
        type="button"
        :disabled="isInPlayingMatch"
        @click="triggerImport"
      >
        导入棋谱
      </button>
      <input
        ref="fileInputRef"
        type="file"
        accept=".json,application/json"
        class="sr-only-input"
        @change="emit('import-file', $event)"
      />
    </div>
    <p class="drawer-desc">
      系统自动保存您最近 10 局对局记录，点击任意对局或导入本地棋谱即可在棋盘回放并调用 AI 分析全局。
    </p>
    <div v-if="!replays.length" class="empty-cell">
      暂无已保存的对局，完成一局后将自动归档
    </div>
    <div v-else class="replay-list">
      <div
        v-for="item in replays"
        :key="item.id"
        class="replay-card"
        :class="{ active: activeReplayId === item.id }"
      >
        <div class="replay-card-main" @click="emit('open-replay', item)">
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
          @click.stop="emit('delete-replay', item.id)"
        >
          ×
        </button>
      </div>
    </div>
  </div>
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

.drawer-body::-webkit-scrollbar {
  width: 5px;
  height: 5px;
}

.drawer-body::-webkit-scrollbar-track {
  background: transparent;
}

.drawer-body::-webkit-scrollbar-thumb {
  background: rgba(255, 255, 255, 0.14);
  border-radius: 999px;
}

.drawer-body::-webkit-scrollbar-thumb:hover {
  background: rgba(255, 255, 255, 0.26);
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

.drawer-desc {
  margin: 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--text-secondary);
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

.empty-cell {
  text-align: center;
  color: var(--text-muted);
  padding: 18px 0;
  font-size: 12px;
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
</style>
