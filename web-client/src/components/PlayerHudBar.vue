<script lang="ts">
import type { PieceTypeValue, SideValue } from '../game/types';

/** Single captured chess piece displayed in a player's HUD strip. */
export interface CapturedItem {
  type: PieceTypeValue;
  wasHidden: boolean;
}

/** View model for the top or bottom player HUD bar. */
export interface SeatBarData {
  side: SideValue;
  sideLabel: string;
  nickname: string;
  isBot: boolean;
  isReady: boolean;
  avatarUrl: string | null;
  avatarFallback: string;
  online: boolean;
  seated: boolean;
  isTurn: boolean;
  stepLeftMs: number;
  totalLeftMs: number;
  lowTimeSec: number | null;
  isUrgentLowTime: boolean;
  capturedItems: CapturedItem[];
  capturedSide: SideValue;
  capturedSkinId: number;
}
</script>

<script setup lang="ts">
import { getPieceAssetUrl } from '../game/boardRenderer';
import { PieceType, pieceLabel } from '../game/types';

const CLOCK_TICK_MS = 1000;
const SECONDS_PER_MINUTE = 60;

defineProps<{
  seat: SeatBarData;
  keyPrefix: 'top' | 'bot';
  showClock: boolean;
  clockClickable?: boolean;
  showPresenceDot?: boolean;
  isFullscreen: boolean;
  hasBattleWallpaper: boolean;
}>();

const emit = defineEmits<{
  (e: 'clock-click'): void;
}>();

function formatMs(ms: number): string {
  const clamped = Math.max(0, Math.ceil(ms / CLOCK_TICK_MS));
  const minutes = Math.floor(clamped / SECONDS_PER_MINUTE);
  const seconds = clamped % SECONDS_PER_MINUTE;
  return `${String(minutes).padStart(2, '0')}:${String(seconds).padStart(2, '0')}`;
}

function capturedPieceTitle(side: SideValue, item: CapturedItem): string {
  if (item.type === PieceType.HIDDEN) {
    return '暗吃（未知）';
  }
  const label = pieceLabel(side, item.type, false);
  return item.wasHidden ? `暗吃：${label}` : label;
}

function handleCapturedImageSrc(
  skinId: number,
  side: SideValue,
  pieceType: PieceTypeValue,
): string {
  return getPieceAssetUrl(
    skinId,
    side,
    pieceType,
    pieceType === PieceType.HIDDEN,
  );
}
</script>

<template>
  <div
    class="player-bar"
    :class="{
      active: seat.isTurn,
      'is-low-time': seat.lowTimeSec !== null,
      'is-urgent-time': seat.isUrgentLowTime,
      'is-fullscreen': isFullscreen,
      'has-battle-wallpaper': hasBattleWallpaper,
    }"
  >
    <div class="player-left">
      <div
        class="avatar-wrap"
        :class="{
          'is-low-time': seat.lowTimeSec !== null,
          'is-urgent-time': seat.isUrgentLowTime,
        }"
      >
        <div
          class="avatar-circle"
          :class="{
            'has-img': Boolean(seat.avatarUrl),
          }"
          :data-side="seat.side"
        >
          <img
            v-if="seat.avatarUrl"
            :src="seat.avatarUrl"
            :alt="seat.nickname"
            class="avatar-img"
          />
          <template v-else>{{ seat.avatarFallback }}</template>
        </div>
        <span
          v-if="seat.lowTimeSec !== null"
          :key="`${keyPrefix}-cd-${seat.lowTimeSec}`"
          class="avatar-countdown-badge"
          :class="{ urgent: seat.isUrgentLowTime }"
          aria-live="polite"
        >
          {{ seat.lowTimeSec }}
        </span>
      </div>
      <div class="player-info">
        <div class="player-name-row">
          <span class="player-name">{{ seat.nickname }}</span>
          <span
            v-if="seat.seated && showPresenceDot !== false"
            class="presence-dot"
            :class="{ online: seat.online }"
          />
        </div>
        <div class="captured-strip">
          <img
            v-for="(item, idx) in seat.capturedItems"
            :key="`${keyPrefix}-cap-${idx}`"
            :src="
              handleCapturedImageSrc(
                seat.capturedSkinId,
                seat.capturedSide,
                item.type,
              )
            "
            :alt="
              pieceLabel(
                seat.capturedSide,
                item.type,
                item.type === PieceType.HIDDEN,
              )
            "
            :title="capturedPieceTitle(seat.capturedSide, item)"
            class="captured-mini"
            :class="{ 'was-hidden': item.wasHidden }"
          />
        </div>
      </div>
    </div>

    <div
      v-if="showClock"
      class="clock-area"
      :class="{
        'is-low-time': seat.lowTimeSec !== null,
        'is-urgent-time': seat.isUrgentLowTime,
      }"
    >
      <button
        v-if="clockClickable"
        type="button"
        class="clock-text clock-trigger"
        title="点击调整局时与步时"
        @click="emit('clock-click')"
      >
        {{ formatMs(seat.stepLeftMs) }} ·
        {{ formatMs(seat.totalLeftMs) }}
      </button>
      <span v-else class="clock-text">
        {{ formatMs(seat.stepLeftMs) }} ·
        {{ formatMs(seat.totalLeftMs) }}
      </span>
    </div>
  </div>
</template>

<style scoped>
/* Compact transparent borderless top & bottom player bars matching sidebar */
.player-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 6px 4px;
  border-radius: 8px;
  background: transparent;
  border: none;
  box-shadow: none;
}

.player-bar.active .avatar-circle {
  box-shadow: 0 0 0 2px var(--border-strong), 0 2px 8px rgba(0, 0, 0, 0.32);
}

.player-bar.active .player-name {
  font-weight: 600;
}

.player-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
  flex: 1;
}

.avatar-circle {
  width: 32px;
  height: 32px;
  border-radius: 50%;
  overflow: hidden;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 13px;
  font-weight: 600;
  flex-shrink: 0;
  background: var(--bg-hover);
  border: 1px solid var(--border-strong);
  color: var(--text-primary);
}

.avatar-circle.has-img {
  padding: 0;
  background: transparent;
}

.avatar-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.avatar-circle[data-side='1'] {
  border-color: rgba(194, 85, 74, 0.72);
}

.avatar-circle[data-side='2'] {
  border-color: var(--border-strong);
}

.player-info {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  flex: 1;
}

.player-name-row {
  display: flex;
  align-items: center;
  gap: 6px;
}

.player-name {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.presence-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--text-muted);
  flex-shrink: 0;
}

.presence-dot.online {
  background: #6c9a76;
}

.captured-strip {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 3px;
  min-height: 31px;
}

.captured-mini {
  width: 31px;
  height: 31px;
  display: block;
  flex-shrink: 0;
  object-fit: contain;
  user-select: none;
  border-radius: 50%;
}

/* Captured unrevealed pieces show real face with darkened wood tint (ref/3.jpg) */
.captured-mini.was-hidden {
  filter: brightness(0.66) contrast(1.06) saturate(0.86);
  box-shadow: 0 0 0 1px rgba(0, 0, 0, 0.45);
}

.clock-area {
  flex-shrink: 0;
  font-size: 12px;
  color: var(--text-secondary);
  font-variant-numeric: tabular-nums;
}

.clock-text {
  font-weight: 500;
  letter-spacing: 0.02em;
}

.clock-trigger {
  appearance: none;
  border: none;
  background: transparent;
  padding: 0;
  margin: 0;
  font-family: inherit;
  font-size: inherit;
  line-height: inherit;
  color: inherit;
  text-shadow: inherit;
  cursor: pointer;
  transition: color 0.15s ease, opacity 0.15s ease;
}

.clock-trigger:hover {
  color: var(--text-primary);
}

.clock-trigger:focus-visible {
  outline: 1px solid var(--border-strong);
  outline-offset: 3px;
  border-radius: 4px;
}

/* Fullscreen scaling */
.player-bar.is-fullscreen {
  padding: 8px 14px;
}

.player-bar.is-fullscreen .avatar-circle {
  width: 38px;
  height: 38px;
  font-size: 15px;
}

.player-bar.is-fullscreen .player-name {
  font-size: 15px;
}

.player-bar.is-fullscreen .clock-area {
  font-size: 14px;
}

.player-bar.is-fullscreen .captured-strip {
  gap: 4px;
  min-height: clamp(34px, 4.4vh, 44px);
}

.player-bar.is-fullscreen .captured-mini {
  width: clamp(34px, 4.4vh, 44px);
  height: clamp(34px, 4.4vh, 44px);
}

/* Wallpaper legibility shadows */
.player-bar.has-battle-wallpaper .player-name,
.player-bar.has-battle-wallpaper .clock-area {
  text-shadow: 0 1px 3px rgba(0, 0, 0, 0.78), 0 0 8px rgba(0, 0, 0, 0.45);
}

.player-bar.has-battle-wallpaper .avatar-circle {
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.36);
}

/* Batch L: Tiantian-Xiangqi Low-Time Avatar Countdown Animation */
.avatar-wrap {
  position: relative;
  width: 32px;
  height: 32px;
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.avatar-wrap.is-low-time::after {
  content: '';
  position: absolute;
  inset: -4px;
  border-radius: 50%;
  border: 2px solid #ef4444;
  box-shadow: 0 0 12px rgba(239, 68, 68, 0.72);
  pointer-events: none;
  animation: avatar-low-time-ring 1s ease-out infinite;
}

.avatar-wrap.is-urgent-time::after {
  border-width: 2.5px;
  border-color: #ff2e2e;
  box-shadow: 0 0 16px rgba(255, 46, 46, 0.92);
  animation-duration: 0.65s;
}

.avatar-countdown-badge {
  position: absolute;
  inset: -2px;
  border-radius: 50%;
  background: rgba(185, 28, 28, 0.84);
  color: #ffffff;
  font-size: 16px;
  font-weight: 800;
  font-variant-numeric: tabular-nums;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  text-shadow: 0 1px 4px rgba(0, 0, 0, 0.65);
  box-shadow: 0 0 0 2px rgba(255, 255, 255, 0.85), 0 0 14px rgba(239, 68, 68, 0.85);
  pointer-events: none;
  animation: avatar-countdown-pop 0.45s cubic-bezier(0.22, 1, 0.36, 1);
}

.avatar-countdown-badge.urgent {
  background: rgba(220, 38, 38, 0.94);
  font-size: 18px;
}

.clock-area.is-low-time {
  padding: 2px 8px;
  border-radius: 999px;
  background: rgba(220, 38, 38, 0.2);
  border: 1px solid rgba(239, 68, 68, 0.55);
  color: #fecaca;
  font-weight: 700;
  animation: clock-low-pulse 1s ease-in-out infinite;
}

.clock-area.is-urgent-time {
  animation-duration: 0.6s;
}

@keyframes avatar-low-time-ring {
  0% {
    transform: scale(0.96);
    opacity: 0.95;
  }
  70% {
    transform: scale(1.24);
    opacity: 0.15;
  }
  100% {
    transform: scale(1.28);
    opacity: 0;
  }
}

@keyframes avatar-countdown-pop {
  0% {
    transform: scale(1.38);
    opacity: 0.72;
  }
  65% {
    transform: scale(0.95);
    opacity: 1;
  }
  100% {
    transform: scale(1);
    opacity: 1;
  }
}

@keyframes clock-low-pulse {
  0%,
  100% {
    box-shadow: 0 0 0 0 rgba(239, 68, 68, 0.45);
  }
  50% {
    box-shadow: 0 0 10px 2px rgba(239, 68, 68, 0.55);
  }
}

@media (max-width: 780px) {
  .player-bar {
    padding: 5px 8px;
    gap: 8px;
  }
  .captured-mini {
    width: 24px;
    height: 24px;
  }
  .captured-strip {
    min-height: 24px;
    gap: 2px;
  }
}

@media (max-width: 480px) {
  .clock-area {
    font-size: 11px;
  }
}
</style>
