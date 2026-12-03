<script setup lang="ts">
import {
  type SavedReplay,
  type StepAnalysis,
  formatMoveCoord,
} from '../game/replayStorage';
import { type Move, Side } from '../game/types';

defineProps<{
  replay: SavedReplay;
  stepIndex: number;
  currentAnalysis: StepAnalysis | null;
  currentNextMove: Move | null;
  isBatchAnalyzing: boolean;
  isAnalyzingStep: boolean;
  analyzingStepIndex: number | null;
  totalAnalyzableSteps: number;
  analyzedCount: number;
  analysisPercent: number;
  hasBattleWallpaper: boolean;
}>();

const emit = defineEmits<{
  (e: 'exit'): void;
  (e: 'set-step', step: number, playAudio: boolean): void;
  (e: 'analyze-whole'): void;
  (e: 'stop-analysis'): void;
}>();

function replayResultLabel(r: SavedReplay): string {
  if (r.winner === Side.NONE) return '和棋';
  return r.winner === r.mySide ? '胜' : '负';
}

function handleSliderInput(ev: Event): void {
  const input = ev.target as HTMLInputElement | null;
  if (!input) return;
  emit('set-step', Number(input.value), false);
}
</script>

<template>
  <!-- Compact replay playback bar when reviewing a saved match -->
  <div
    class="replay-bar"
    :class="{ 'has-battle-wallpaper': hasBattleWallpaper }"
  >
    <div class="replay-bar-top">
      <span class="replay-bar-title">
        复盘 · vs {{ replay.opponentName }}（{{
          replayResultLabel(replay)
        }}）
      </span>
      <span class="replay-step-badge">
        第 {{ stepIndex }} / {{ Math.max(0, replay.frames.length - 1) }} 步
      </span>
      <button
        class="ghost-btn compact-exit"
        type="button"
        @click="emit('exit')"
      >
        退出复盘
      </button>
    </div>
    <div class="replay-bar-controls">
      <button
        class="ghost-btn"
        type="button"
        :disabled="stepIndex <= 0"
        @click="emit('set-step', 0, false)"
      >
        首步
      </button>
      <button
        class="ghost-btn"
        type="button"
        :disabled="stepIndex <= 0"
        @click="emit('set-step', stepIndex - 1, true)"
      >
        上一步
      </button>
      <input
        type="range"
        class="replay-slider"
        :min="0"
        :max="Math.max(0, replay.frames.length - 1)"
        :value="stepIndex"
        @input="handleSliderInput"
      />
      <button
        class="ghost-btn"
        type="button"
        :disabled="stepIndex >= replay.frames.length - 1"
        @click="emit('set-step', stepIndex + 1, true)"
      >
        下一步
      </button>
      <button
        class="ghost-btn"
        type="button"
        :disabled="stepIndex >= replay.frames.length - 1"
        @click="emit('set-step', replay.frames.length - 1, false)"
      >
        末步
      </button>
    </div>
    <div class="replay-bar-analysis">
      <div class="replay-analysis-info">
        <template v-if="currentAnalysis">
          <span>
            AI 最优：<strong>{{ formatMoveCoord(currentAnalysis) }}</strong>
          </span>
          <span>
            实际：<strong>{{ formatMoveCoord(currentNextMove) }}</strong>
          </span>
          <span>
            胜率：<strong>{{ Math.round(currentAnalysis.winrateEstimate * 100) }}%</strong>
          </span>
        </template>
        <span
          v-else-if="isBatchAnalyzing && stepIndex < totalAnalyzableSteps"
          class="replay-analyzing-hint"
        >
          {{
            analyzingStepIndex === stepIndex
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
            (totalAnalyzableSteps > 0 &&
              analyzedCount >= totalAnalyzableSteps)
          "
          @click="emit('analyze-whole')"
        >
          {{
            totalAnalyzableSteps > 0 &&
            analyzedCount >= totalAnalyzableSteps
              ? '已分析全盘'
              : analyzedCount > 0
                ? `继续分析 (${analyzedCount}/${totalAnalyzableSteps})`
                : '分析全局'
          }}
        </button>
        <button
          v-else
          class="ghost-btn"
          type="button"
          @click="emit('stop-analysis')"
        >
          停止分析
        </button>
      </div>
    </div>
    <div v-if="isBatchAnalyzing" class="replay-analysis-progress">
      <div class="replay-analysis-progress-meta">
        <span>后台分析中 {{ analyzedCount }}/{{ totalAnalyzableSteps }} 步（可自由浏览）</span>
        <span>{{ analysisPercent }}%</span>
      </div>
      <div
        class="replay-analysis-progress-track"
        role="progressbar"
        :aria-valuenow="analysisPercent"
        aria-valuemin="0"
        aria-valuemax="100"
      >
        <div
          class="replay-analysis-progress-fill"
          :style="{ width: `${analysisPercent}%` }"
        />
      </div>
    </div>
  </div>
</template>

<style scoped>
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

.replay-bar.has-battle-wallpaper .replay-bar-title,
.replay-bar.has-battle-wallpaper .replay-step-badge,
.replay-bar.has-battle-wallpaper .replay-analysis-info,
.replay-bar.has-battle-wallpaper .ghost-btn {
  text-shadow: 0 1px 3px rgba(0, 0, 0, 0.78), 0 0 8px rgba(0, 0, 0, 0.45);
}

@media (max-width: 780px) {
  .replay-bar-controls {
    flex-wrap: wrap;
  }
}
</style>
