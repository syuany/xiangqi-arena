<script lang="ts">
/** Preset PVP match time-control configuration (total game time + per-step limit). */
export interface PvpTimePreset {
  readonly id: string;
  readonly label: string;
  readonly desc: string;
  readonly totalMs: number;
  readonly stepMs: number;
}
</script>

<script setup lang="ts">
import { type RoomLobbyNotify, Side, type SideValue } from '../game/types';

const MS_PER_SECOND = 1000;
const MS_PER_MINUTE = 60_000;

defineProps<{
  section: 'board' | 'postgame';
  pveReadyStage?: 'none' | 'waiting' | 'stamped';
  hasSnapshot?: boolean;
  hasActiveReplay: boolean;
  aiDifficultyLabel?: string;
  preferredPvESide?: SideValue;
  pvpLobbyState: RoomLobbyNotify | null;
  opponentPvpReady?: boolean;
  opponentPvpSeated?: boolean;
  myPvpReady: boolean;
  isPvpHost?: boolean;
  presets?: readonly PvpTimePreset[];
  topSeatReady?: boolean;
  bottomSeatReady?: boolean;
  incomingDrawOffer?: boolean;
  incomingUndoOffer?: boolean;
  undoCountdownSec?: number;
  boardStatusText?: string;
  showPostgameTimePicker?: boolean;
}>();

const emit = defineEmits<{
  (e: 'confirm-pve-ready'): void;
  (e: 'cancel-pve-ready'): void;
  (e: 'copy-room-id', roomId: string): void;
  (e: 'select-preset', preset: PvpTimePreset): void;
  (e: 'toggle-pvp-ready'): void;
  (e: 'leave-room'): void;
  (e: 'reply-draw-offer', accept: boolean): void;
  (e: 'reply-undo-offer', accept: boolean): void;
  (e: 'toggle-postgame-time-picker'): void;
}>();

function formatTotalMinutes(totalMs: number): number {
  return Math.max(1, Math.round(totalMs / MS_PER_MINUTE));
}

function formatStepSeconds(stepMs: number): number {
  return Math.max(1, Math.round(stepMs / MS_PER_SECOND));
}

function formatTimeControlLabel(totalMs: number, stepMs: number): string {
  return `局时 ${formatTotalMinutes(totalMs)} 分钟 · 步时 ${formatStepSeconds(stepMs)} 秒`;
}
</script>

<template>
  <template v-if="section === 'board'">
    <!-- Classical rice-paper ready panel + cinnabar "已准备" stamp (ref/4.jpg) -->
    <Transition name="ready-fade">
      <div
        v-if="pveReadyStage && pveReadyStage !== 'none' && !hasSnapshot && !hasActiveReplay"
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
            @click="emit('confirm-pve-ready')"
          >
            开始
          </button>
          <button
            class="pve-ready-btn back"
            type="button"
            :disabled="pveReadyStage === 'stamped'"
            @click="emit('cancel-pve-ready')"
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
        v-if="pvpLobbyState && pvpLobbyState.phase === 'pregame' && !hasActiveReplay"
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

        <div class="pvp-ready-card">
          <h3 class="pvp-ready-title">好友对战</h3>

          <div class="pvp-room-code-row">
            <span class="pvp-room-code-label">房间号</span>
            <strong class="pvp-room-code-value">{{ pvpLobbyState.room_id }}</strong>
            <button
              class="pvp-copy-btn"
              type="button"
              @click="emit('copy-room-id', pvpLobbyState.room_id)"
            >
              复制
            </button>
          </div>

          <div class="pvp-card-divider" aria-hidden="true" />

          <div class="pvp-time-rows">
            <div class="pvp-time-row">
              <span class="pvp-time-key">局时</span>
              <span class="pvp-time-val">
                {{ formatTotalMinutes(pvpLobbyState.total_timeout_ms) }} 分钟
              </span>
            </div>
            <div class="pvp-time-row">
              <span class="pvp-time-key">步时</span>
              <span class="pvp-time-val">
                {{ formatStepSeconds(pvpLobbyState.step_timeout_ms) }} 秒
              </span>
            </div>
          </div>

          <div v-if="!opponentPvpSeated" class="pvp-wait-hint">
            等待好友输入房间号加入…
          </div>
        </div>

        <div class="pve-ready-actions">
          <button
            class="pve-ready-btn start"
            type="button"
            @click="emit('toggle-pvp-ready')"
          >
            {{ myPvpReady ? '取消准备' : '开始' }}
          </button>
          <button
            class="pve-ready-btn back"
            type="button"
            @click="emit('leave-room')"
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
        !hasActiveReplay &&
        (topSeatReady || bottomSeatReady)
      "
      class="pvp-postgame-stamp-layer"
      aria-live="polite"
    >
      <div class="pve-ready-stamp-slot pve-ready-stamp-slot-top">
        <Transition name="stamp-slam">
          <div
            v-if="topSeatReady"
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
            v-if="bottomSeatReady"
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
              @click="emit('reply-draw-offer', true)"
            >
              同意
            </button>
            <button
              type="button"
              class="pvp-req-btn decline"
              @click="emit('reply-draw-offer', false)"
            >
              拒绝
            </button>
          </div>
        </div>
        <div v-if="incomingUndoOffer" class="pvp-request-pill">
          <span class="pvp-request-text">
            对手请求悔棋<template v-if="(undoCountdownSec ?? 0) > 0"> ({{ undoCountdownSec }}s)</template>
          </span>
          <div class="pvp-request-actions">
            <button
              type="button"
              class="pvp-req-btn accept"
              @click="emit('reply-undo-offer', true)"
            >
              同意
            </button>
            <button
              type="button"
              class="pvp-req-btn decline"
              @click="emit('reply-undo-offer', false)"
            >
              拒绝
            </button>
          </div>
        </div>
      </div>
    </Transition>
  </template>

  <!-- Non-blocking PVP Post-Game Rematch Bar (keeps final checkmate board visible) -->
  <div
    v-else-if="pvpLobbyState && pvpLobbyState.phase === 'postgame' && !hasActiveReplay"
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
          @click="emit('toggle-pvp-ready')"
        >
          {{ myPvpReady ? '取消准备' : '再来一局' }}
        </button>
        <button
          v-if="isPvpHost"
          class="ghost-btn"
          type="button"
          @click="emit('toggle-postgame-time-picker')"
        >
          调时设置
        </button>
        <button
          class="ghost-btn"
          type="button"
          @click="emit('leave-room')"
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
        v-for="preset in presets"
        :key="`pg-${preset.id}`"
        type="button"
        class="pvp-preset-chip compact"
        :class="{
          active:
            pvpLobbyState.total_timeout_ms === preset.totalMs &&
            pvpLobbyState.step_timeout_ms === preset.stepMs,
        }"
        @click="emit('select-preset', preset)"
      >
        <span>{{ preset.label }}</span>
        <small>{{ preset.desc }}</small>
      </button>
    </div>
  </div>
</template>

<style scoped>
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

/* Minimalist dark-obsidian glass PVP Pre-Game Ready Overlay */
.pvp-ready-card {
  width: min(86%, 340px);
  padding: 24px 26px 22px;
  box-sizing: border-box;
  border-radius: 16px;
  background: rgba(16, 18, 24, 0.86);
  backdrop-filter: blur(20px) saturate(130%);
  -webkit-backdrop-filter: blur(20px) saturate(130%);
  border: 1px solid rgba(255, 255, 255, 0.11);
  box-shadow:
    inset 0 1px 0 rgba(255, 255, 255, 0.08),
    0 20px 48px rgba(0, 0, 0, 0.46);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 16px;
  color: #f3f1ec;
}

.pvp-ready-title {
  margin: 0;
  font-size: 15px;
  font-weight: 500;
  letter-spacing: 0.24em;
  text-indent: 0.24em;
  color: #e8e4dc;
  line-height: 1.3;
  text-align: center;
}

.pvp-room-code-row {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
}

.pvp-room-code-label {
  font-size: 12px;
  letter-spacing: 0.06em;
  color: #9a9ea8;
}

.pvp-room-code-value {
  font-size: 24px;
  font-weight: 600;
  letter-spacing: 0.2em;
  font-variant-numeric: tabular-nums;
  color: #f7f3ea;
}

.pvp-copy-btn {
  height: 24px;
  padding: 0 10px;
  border-radius: 999px;
  border: 1px solid rgba(214, 184, 128, 0.34);
  background: rgba(214, 184, 128, 0.12);
  color: #e2c896;
  font-size: 11px;
  font-weight: 500;
  letter-spacing: 0.06em;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease;
}

.pvp-copy-btn:hover {
  background: rgba(214, 184, 128, 0.22);
  border-color: rgba(214, 184, 128, 0.56);
}

.pvp-card-divider {
  width: 100%;
  height: 1px;
  background: linear-gradient(
    90deg,
    transparent 0%,
    rgba(255, 255, 255, 0.12) 20%,
    rgba(255, 255, 255, 0.12) 80%,
    transparent 100%
  );
}

.pvp-time-rows {
  width: 100%;
  max-width: 210px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.pvp-time-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  font-size: 13.5px;
  line-height: 1.4;
}

.pvp-time-key {
  color: #9a9ea8;
  letter-spacing: 0.12em;
}

.pvp-time-val {
  color: #f3f1ec;
  font-weight: 500;
  font-variant-numeric: tabular-nums;
  letter-spacing: 0.04em;
}

.pvp-wait-hint {
  font-size: 12px;
  letter-spacing: 0.06em;
  color: #8b909c;
  text-align: center;
  margin-top: 2px;
}

.pvp-ready-overlay .pve-ready-actions {
  width: min(86%, 340px);
}

.pvp-ready-overlay .pve-ready-btn.start {
  border: 1px solid rgba(255, 255, 255, 0.2);
  background: #f2efe9;
  color: #14161b;
  box-shadow: 0 8px 20px rgba(0, 0, 0, 0.32);
}

.pvp-ready-overlay .pve-ready-btn.back {
  border: 1px solid rgba(255, 255, 255, 0.16);
  background: rgba(18, 20, 26, 0.78);
  backdrop-filter: blur(12px);
  -webkit-backdrop-filter: blur(12px);
  color: #dcdfe6;
  box-shadow: 0 8px 20px rgba(0, 0, 0, 0.28);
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
  border: 1px solid rgba(255, 255, 255, 0.14);
  background: rgba(24, 26, 32, 0.56);
  color: #e4e5e7;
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
  background: rgba(255, 255, 255, 0.12);
  border-color: rgba(214, 184, 128, 0.45);
}

.pvp-preset-chip.active {
  background: rgba(214, 184, 128, 0.22);
  border-color: rgba(214, 184, 128, 0.72);
  color: #f7e6c4;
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

@media (max-width: 780px) {
  .pve-ready-card,
  .pve-ready-actions {
    width: min(90%, 360px);
  }
}

@media (max-width: 480px) {
  .pvp-ready-card {
    width: min(92%, 340px);
    padding: 20px 18px 18px;
  }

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
</style>
