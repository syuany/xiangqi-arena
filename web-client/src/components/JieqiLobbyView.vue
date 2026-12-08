<script setup lang="ts">
import {
  AiDifficulty,
  type AiDifficultyValue,
  Side,
  type SideValue,
} from '../game/types';

/** Preset time-control option displayed in the Jieqi lobby friend-room card. */
export interface LobbyTimePreset {
  readonly id: string;
  readonly label: string;
}

defineProps<{
  selectedAiDifficulty: AiDifficultyValue;
  preferredPvESide: SideValue;
  hasActiveRoom: boolean;
  isPvERoom: boolean;
  isMatching: boolean;
  isPreloadingAssets: boolean;
  myElo: number;
  lobbyFriendMode: 'create' | 'join';
  pvpTimePresets: readonly LobbyTimePreset[];
  selectedPvpPresetId: string;
}>();

const joinRoomId = defineModel<string>('joinRoomId', { required: true });

const emit = defineEmits<{
  (e: 'update:selectedAiDifficulty', value: AiDifficultyValue): void;
  (e: 'select-preferred-side', side: SideValue): void;
  (e: 'enter-pve'): void;
  (e: 'start-match'): void;
  (e: 'toggle-friend-mode', mode: 'create' | 'join'): void;
  (e: 'update:selectedPvpPresetId', id: string): void;
  (e: 'create-room'): void;
  (e: 'join-room'): void;
  (e: 'backdrop-click'): void;
}>();
</script>

<template>
  <section class="jieqi-lobby-stage" @click.self="emit('backdrop-click')">
    <div class="jieqi-lobby-inner">
      <header class="jieqi-lobby-header">
        <h1 class="jieqi-lobby-title">揭棋大厅</h1>
      </header>

      <div class="jieqi-mode-grid">
        <!-- Mode Card 1: PvE AI -->
        <article class="jieqi-mode-card">
          <div class="jieqi-card-top">
            <div class="jieqi-card-icon">
              <svg
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.6"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <rect x="4" y="6" width="16" height="12" rx="3" />
                <line x1="12" y1="2" x2="12" y2="6" />
                <circle cx="9.5" cy="12" r="1.2" />
                <circle cx="14.5" cy="12" r="1.2" />
              </svg>
            </div>
            <div>
              <h2 class="jieqi-card-title">人机对弈</h2>
              <p class="jieqi-card-desc">三档揭棋引擎，随时开局切磋</p>
            </div>
          </div>

          <div class="jieqi-option-group">
            <div class="jieqi-option-label">难度选择</div>
            <div class="jieqi-pill-row">
              <button
                type="button"
                class="jieqi-pill-btn"
                :class="{ active: selectedAiDifficulty === AiDifficulty.EASY }"
                @click="emit('update:selectedAiDifficulty', AiDifficulty.EASY)"
              >
                入门
              </button>
              <button
                type="button"
                class="jieqi-pill-btn"
                :class="{ active: selectedAiDifficulty === AiDifficulty.MEDIUM }"
                @click="emit('update:selectedAiDifficulty', AiDifficulty.MEDIUM)"
              >
                进阶
              </button>
              <button
                type="button"
                class="jieqi-pill-btn"
                :class="{ active: selectedAiDifficulty === AiDifficulty.MASTER }"
                @click="emit('update:selectedAiDifficulty', AiDifficulty.MASTER)"
              >
                大师
              </button>
            </div>
          </div>

          <div class="jieqi-option-group">
            <div class="jieqi-option-label">执子先后</div>
            <div class="jieqi-pill-row two-col">
              <button
                type="button"
                class="jieqi-pill-btn"
                :class="{ active: preferredPvESide === Side.RED }"
                @click="emit('select-preferred-side', Side.RED)"
              >
                执红
              </button>
              <button
                type="button"
                class="jieqi-pill-btn"
                :class="{ active: preferredPvESide === Side.BLACK }"
                @click="emit('select-preferred-side', Side.BLACK)"
              >
                执黑
              </button>
            </div>
          </div>

          <button
            class="jieqi-card-cta primary"
            type="button"
            :disabled="isMatching || isPreloadingAssets"
            @click="emit('enter-pve')"
          >
            <span>{{ hasActiveRoom && isPvERoom ? '回到对局' : '进入房间' }}</span>
          </button>
        </article>

        <!-- Mode Card 2: Ranked Online Match (Coming Soon) -->
        <article class="jieqi-mode-card is-soon">
          <div class="jieqi-card-top">
            <div class="jieqi-card-icon">
              <svg
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.6"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
                <circle cx="9" cy="7" r="4" />
                <path d="M22 21v-2a4 4 0 0 0-3-3.87" />
                <path d="M16 3.13a4 4 0 0 1 0 7.75" />
              </svg>
            </div>
            <div class="jieqi-card-heading">
              <div class="jieqi-card-title-row">
                <h2 class="jieqi-card-title">在线匹配</h2>
                <span class="home-mode-badge soon">敬请期待</span>
              </div>
              <p class="jieqi-card-desc">实时棋力排位撮合，实力相当</p>
            </div>
          </div>

          <div class="jieqi-elo-box">
            <span class="jieqi-elo-label">当前棋力</span>
            <strong class="jieqi-elo-value">{{ myElo }}</strong>
          </div>

          <p class="jieqi-match-note">
            在线排位匹配功能正在打磨中，敬请期待后续版本开放；目前可体验人机对弈或好友房约战。
          </p>

          <button
            class="jieqi-card-cta is-coming-soon"
            type="button"
            @click="emit('start-match')"
          >
            <span>敬请期待</span>
          </button>
        </article>

        <!-- Mode Card 3: Friend Room -->
        <article class="jieqi-mode-card">
          <div class="jieqi-card-top">
            <div class="jieqi-card-icon">
              <svg
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.6"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <path d="M3 9.5 12 4l9 5.5" />
                <path d="M5 10.5V19a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-8.5" />
                <path d="M9.5 20v-5.5h5V20" />
              </svg>
            </div>
            <div>
              <h2 class="jieqi-card-title">好友房约战</h2>
              <p class="jieqi-card-desc">一键开房或凭房号入座切磋</p>
            </div>
          </div>

          <div class="jieqi-option-group">
            <div class="jieqi-pill-row two-col">
              <button
                type="button"
                class="jieqi-pill-btn"
                :class="{ active: lobbyFriendMode === 'create' }"
                @click="emit('toggle-friend-mode', 'create')"
              >
                创建房间
              </button>
              <button
                type="button"
                class="jieqi-pill-btn"
                :class="{ active: lobbyFriendMode === 'join' }"
                @click="emit('toggle-friend-mode', 'join')"
              >
                加入房间
              </button>
            </div>
          </div>

          <div
            v-if="lobbyFriendMode === 'create'"
            class="jieqi-option-group jieqi-friend-slot"
          >
            <div class="jieqi-option-label">局时预设</div>
            <div class="jieqi-pill-row">
              <button
                v-for="preset in pvpTimePresets"
                :key="`lobby-${preset.id}`"
                type="button"
                class="jieqi-pill-btn"
                :class="{ active: selectedPvpPresetId === preset.id }"
                @click="emit('update:selectedPvpPresetId', preset.id)"
              >
                {{ preset.label }}
              </button>
            </div>
          </div>

          <div v-else class="jieqi-option-group jieqi-friend-slot">
            <div class="jieqi-option-label">房间号</div>
            <input
              v-model="joinRoomId"
              class="field-input jieqi-room-input"
              inputmode="numeric"
              maxlength="6"
              placeholder="输入 6 位数字房间号"
              @keyup.enter="emit('join-room')"
            />
          </div>

          <button
            v-if="lobbyFriendMode === 'create'"
            class="jieqi-card-cta primary"
            type="button"
            :disabled="isMatching || isPreloadingAssets"
            @click="emit('create-room')"
          >
            <span>创建房间</span>
          </button>
          <button
            v-else
            class="jieqi-card-cta primary"
            type="button"
            :disabled="isMatching || isPreloadingAssets"
            @click="emit('join-room')"
          >
            <span>加入房间</span>
          </button>
        </article>
      </div>
    </div>
  </section>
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

.field-input {
  width: 100%;
  min-width: 0;
  box-sizing: border-box;
  height: 34px;
  padding: 0 10px;
  border-radius: 6px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-input);
  color: var(--text-primary);
  font-size: 13px;
  outline: none;
}

.field-input:focus {
  border-color: var(--border-strong);
}

.home-mode-badge {
  font-size: 11px;
  padding: 2px 8px;
  border-radius: 999px;
  border: 1px solid var(--border-subtle);
  white-space: nowrap;
}

.home-mode-badge.soon {
  background: var(--bg-hover);
  color: var(--text-muted);
}

/* Jieqi intermediate lobby view */
.jieqi-lobby-stage {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 36px 80px 56px 28px;
}

.jieqi-lobby-inner {
  width: min(1080px, 100%);
  display: flex;
  flex-direction: column;
  gap: 24px;
}

.jieqi-lobby-header {
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
}

.jieqi-lobby-title {
  margin: 0;
  font-size: 28px;
  font-weight: 600;
  letter-spacing: 0.1em;
  color: var(--text-primary);
}

.jieqi-mode-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 18px;
}

.jieqi-friend-slot {
  height: 102px;
  justify-content: flex-start;
}

.jieqi-room-input {
  height: 34px;
  font-variant-numeric: tabular-nums;
  letter-spacing: 0.14em;
  text-align: center;
}

@media (max-width: 980px) {
  .jieqi-mode-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

.jieqi-mode-card {
  padding: 24px;
  border-radius: 14px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 18px;
  transition: border-color 0.18s ease, box-shadow 0.18s ease;
}

.jieqi-mode-card:hover {
  border-color: var(--border-strong);
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.14);
}

.jieqi-mode-card.is-soon {
  opacity: 0.78;
}

.jieqi-card-heading {
  flex: 1;
  min-width: 0;
}

.jieqi-card-title-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.jieqi-card-cta.is-coming-soon {
  border-color: var(--border-subtle);
  color: var(--text-muted);
  background: transparent;
}

.jieqi-card-top {
  display: flex;
  align-items: center;
  gap: 14px;
}

.jieqi-card-icon {
  width: 42px;
  height: 42px;
  border-radius: 10px;
  background: var(--bg-hover);
  border: 1px solid var(--border-subtle);
  color: var(--text-primary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.jieqi-card-icon svg {
  width: 20px;
  height: 20px;
}

.jieqi-card-title {
  margin: 0;
  font-size: 17px;
  font-weight: 600;
  color: var(--text-primary);
}

.jieqi-card-desc {
  margin: 3px 0 0 0;
  font-size: 12.5px;
  color: var(--text-muted);
}

.jieqi-option-group {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.jieqi-option-label {
  font-size: 11.5px;
  line-height: 16px;
  font-weight: 500;
  color: var(--text-muted);
  letter-spacing: 0.04em;
}

.jieqi-pill-row {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}

.jieqi-pill-row.two-col {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

.jieqi-pill-btn {
  height: 34px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-input);
  color: var(--text-secondary);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 0.14s ease, border-color 0.14s ease, color 0.14s ease;
}

.jieqi-pill-btn:hover {
  background: var(--bg-hover);
  color: var(--text-primary);
}

.jieqi-pill-btn.active {
  background: var(--bg-active);
  border-color: var(--border-strong);
  color: var(--text-primary);
}

.jieqi-elo-box {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding: 12px 14px;
  border-radius: 10px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
}

.jieqi-elo-label {
  font-size: 12px;
  color: var(--text-muted);
}

.jieqi-elo-value {
  font-size: 22px;
  font-weight: 700;
  color: var(--text-primary);
  font-variant-numeric: tabular-nums;
}

.jieqi-match-note {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.65;
  color: var(--text-secondary);
  flex: 1;
}

.jieqi-card-cta {
  margin-top: auto;
  height: 42px;
  border-radius: 9px;
  border: 1px solid var(--border-strong);
  background: transparent;
  color: var(--text-primary);
  font-family: 'XiangqiZhuokai', 'STKaiti', 'KaiTi', 'Kaiti SC', serif;
  font-size: 17px;
  font-weight: 600;
  letter-spacing: 0.12em;
  text-indent: 0.12em;
  cursor: pointer;
  transition: background-color 0.15s ease, transform 0.15s ease, opacity 0.15s ease;
}

.jieqi-card-cta:hover:not(:disabled) {
  background: var(--bg-hover);
  transform: translateY(-1px);
}

.jieqi-card-cta.primary {
  border-color: transparent;
  background: var(--solid-bg);
  color: var(--solid-text);
}

.jieqi-card-cta.primary:hover:not(:disabled) {
  background: var(--solid-bg);
  opacity: 0.92;
}

.jieqi-card-cta:disabled {
  opacity: 0.42;
  cursor: not-allowed;
}

@media (max-width: 780px) {
  .jieqi-lobby-stage {
    padding: 20px 14px 86px 14px;
    align-items: flex-start;
  }
  .jieqi-mode-grid {
    grid-template-columns: 1fr;
    gap: 14px;
  }
}
</style>
