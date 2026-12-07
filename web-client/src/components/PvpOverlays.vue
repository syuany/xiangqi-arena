<script setup lang="ts">
import { type RoomLobbyNotify, Side, type SideValue } from '../game/types';

const MS_PER_SECOND = 1000;
const MS_PER_MINUTE = 60_000;

defineProps<{
  pveReadyStage?: 'none' | 'waiting' | 'stamped';
  hasSnapshot?: boolean;
  hasActiveReplay: boolean;
  aiDifficultyLabel?: string;
  preferredPvESide?: SideValue;
  pvpLobbyState: RoomLobbyNotify | null;
  opponentPvpReady?: boolean;
  opponentPvpSeated?: boolean;
  myPvpReady: boolean;
  topSeatReady?: boolean;
  bottomSeatReady?: boolean;
  incomingDrawOffer?: boolean;
  incomingUndoOffer?: boolean;
  undoCountdownSec?: number;
}>();

const emit = defineEmits<{
  (e: 'confirm-pve-ready'): void;
  (e: 'cancel-pve-ready'): void;
  (e: 'copy-room-id', roomId: string): void;
  (e: 'toggle-pvp-ready'): void;
  (e: 'leave-room'): void;
  (e: 'reply-draw-offer', accept: boolean): void;
  (e: 'reply-undo-offer', accept: boolean): void;
}>();

function formatTotalMinutes(totalMs: number): number {
  return Math.max(1, Math.round(totalMs / MS_PER_MINUTE));
}

function formatStepSeconds(stepMs: number): number {
  return Math.max(1, Math.round(stepMs / MS_PER_SECOND));
}
</script>

<template>
  <!-- Dark-obsidian glass PvE Pre-Game Ready Overlay + cinnabar "已准备" stamp -->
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

        <div class="pvp-ready-card">
          <h3 class="pvp-ready-title">揭棋</h3>

          <div class="pvp-card-divider" aria-hidden="true" />

          <div class="pvp-time-rows">
            <div class="pvp-time-row">
              <span class="pvp-time-key">模式</span>
              <span class="pvp-time-val">人机对弈 · {{ aiDifficultyLabel }}</span>
            </div>
            <div class="pvp-time-row">
              <span class="pvp-time-key">执子</span>
              <span class="pvp-time-val">
                {{ preferredPvESide === Side.BLACK ? '执黑后手' : '执红先手' }}
              </span>
            </div>
            <div class="pvp-time-row">
              <span class="pvp-time-key">局时</span>
              <span class="pvp-time-val">不限</span>
            </div>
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
            退出房间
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

    <!-- Dark-obsidian glass PVP Pre-Game Ready Overlay -->
    <Transition name="ready-fade">
      <div
        v-if="pvpLobbyState && pvpLobbyState.phase === 'pregame' && !hasActiveReplay"
        class="pve-ready-overlay"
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

    <!-- In-board lower-center post-game rematch actions (flex row ready for future sibling buttons) -->
    <Transition name="ready-fade">
      <div
        v-if="pvpLobbyState && pvpLobbyState.phase === 'postgame' && !hasActiveReplay"
        class="pvp-postgame-board-actions"
        role="group"
        aria-label="对局结束操作"
      >
        <button
          class="pve-ready-btn pvp-board-primary-btn"
          type="button"
          @click="emit('toggle-pvp-ready')"
        >
          {{ myPvpReady ? '取消准备' : '再来一局' }}
        </button>
      </div>
    </Transition>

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

/* Board-center pre-game ready overlay + cinnabar "已准备" stamp */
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

.pve-ready-btn,
.pvp-board-primary-btn {
  font-family: 'XiangqiZhuokai', 'STKaiti', 'KaiTi', 'Kaiti SC', serif;
}

.pve-ready-actions {
  width: min(86%, 340px);
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.pve-ready-btn {
  height: 40px;
  border-radius: 999px;
  font-size: 18px;
  font-weight: 600;
  letter-spacing: 0.16em;
  text-indent: 0.16em;
  cursor: pointer;
  transition: filter 0.14s ease, opacity 0.14s ease, background-color 0.14s ease, border-color 0.14s ease;
}

.pve-ready-btn.start {
  border: 1px solid rgba(255, 255, 255, 0.2);
  background: #f2efe9;
  color: #14161b;
  box-shadow: 0 8px 20px rgba(0, 0, 0, 0.32);
}

.pve-ready-btn.back {
  border: 1px solid rgba(255, 255, 255, 0.16);
  background: rgba(18, 20, 26, 0.78);
  backdrop-filter: blur(12px);
  -webkit-backdrop-filter: blur(12px);
  color: #dcdfe6;
  box-shadow: 0 8px 20px rgba(0, 0, 0, 0.28);
}

.pve-ready-btn:hover:not(:disabled) {
  filter: brightness(1.04);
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
  font-family: 'XiangqiZhiMangXing', 'XiangqiZhuokai', 'STKaiti', 'KaiTi', cursive, serif;
  font-size: 25px;
  font-weight: 400;
  line-height: 1.15;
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

/* Minimalist dark-obsidian glass Pre-Game Ready Card (PvE & PVP) */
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
  font-family: 'XiangqiNotoSerif', 'Songti SC', 'SimSun', serif;
  font-size: 16px;
  font-weight: 600;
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

.pvp-postgame-board-actions {
  position: absolute;
  left: 50%;
  bottom: 25%;
  transform: translateX(-50%);
  z-index: 9;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
  max-width: calc(100% - 32px);
}

.pvp-board-primary-btn {
  min-width: 148px;
  padding: 0 26px;
  border: 1px solid rgba(255, 255, 255, 0.2);
  background: #f2efe9;
  color: #14161b;
  box-shadow: 0 8px 20px rgba(0, 0, 0, 0.34);
  white-space: nowrap;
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

@media (max-width: 480px) {
  .pvp-ready-card,
  .pve-ready-actions {
    width: min(92%, 340px);
  }

  .pvp-ready-card {
    padding: 20px 18px 18px;
  }
}
</style>
