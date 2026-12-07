<script setup lang="ts">
import { ref } from 'vue';
import type { DifficultyRecord, PvEStats } from '../game/types';
import AccountPopover from './AccountPopover.vue';

type NavView = 'home' | 'xiangqi' | 'jieqi' | 'banqi' | 'game' | 'auth';

defineProps<{
  currentView: NavView;
  isMatching: boolean;
  matchElapsedSec: number;
  matchEstimatedSec: number;
  sidebarVisible: boolean;
  loggedIn: boolean;
  isGuest: boolean;
  nickname: string;
  username: string;
  avatarSrc: string;
  elo: number;
  points: number;
  pveStats: PvEStats;
  pvpStats: DifficultyRecord;
  isInPlayingMatch: boolean;
  remainingRenames: number;
  isUpdatingProfile: boolean;
  renameInput: string;
  receiveOpponentChat: boolean;
  soundEnabled: boolean;
}>();

const emit = defineEmits<{
  (e: 'go-home'): void;
  (e: 'go-xiangqi'): void;
  (e: 'go-jieqi'): void;
  (e: 'go-banqi'): void;
  (e: 'cancel-match'): void;
  (e: 'toggle-sidebar'): void;
  (e: 'update:renameInput', value: string): void;
  (e: 'rename'): void;
  (e: 'upload-avatar', dataUrl: string): void;
  (e: 'toast', message: string): void;
  (e: 'open-auth', mode: 'login' | 'upgrade'): void;
  (e: 'logout'): void;
  (e: 'quick-guest'): void;
  (e: 'update:receiveOpponentChat', value: boolean): void;
  (e: 'update:soundEnabled', value: boolean): void;
}>();

const accountPopoverRef = ref<InstanceType<typeof AccountPopover> | null>(null);

function containsAccountTarget(target: Node | null): boolean {
  return Boolean(accountPopoverRef.value?.containsTarget(target));
}

function closeAccountPopover(): void {
  accountPopoverRef.value?.close();
}

function isAccountPopoverOpen(): boolean {
  return Boolean(accountPopoverRef.value?.isOpen());
}

defineExpose({
  containsAccountTarget,
  closeAccountPopover,
  isAccountPopoverOpen,
});
</script>

<template>
  <!-- Top navigation bar with 3 direct game mode links -->
  <header
    class="nav-bar"
    :class="{ 'is-battle-nav': currentView === 'game' }"
  >
    <div class="nav-left">
      <button
        class="brand brand-btn"
        type="button"
        title="返回首页"
        @click="emit('go-home')"
      >
        Xiangqi Arena
      </button>

      <nav class="mode-nav" aria-label="玩法导航">
        <button
          class="nav-btn"
          :class="{ active: currentView === 'xiangqi' }"
          type="button"
          @click="emit('go-xiangqi')"
        >
          象棋
        </button>
        <button
          class="nav-btn"
          :class="{ active: currentView === 'jieqi' || currentView === 'game' }"
          type="button"
          @click="emit('go-jieqi')"
        >
          揭棋
        </button>
        <button
          class="nav-btn"
          :class="{ active: currentView === 'banqi' }"
          type="button"
          @click="emit('go-banqi')"
        >
          翻翻棋
        </button>
      </nav>
    </div>

    <div class="nav-right">
      <button
        v-if="isMatching"
        class="nav-btn active"
        type="button"
        @click="emit('cancel-match')"
      >
        取消匹配 {{ matchElapsedSec }}s
      </button>
      <span v-if="isMatching" class="nav-hint">
        预计 {{ matchEstimatedSec }}s
      </span>

      <AccountPopover
        ref="accountPopoverRef"
        :logged-in="loggedIn"
        :is-guest="isGuest"
        :nickname="nickname"
        :username="username"
        :avatar-src="avatarSrc"
        :elo="elo"
        :points="points"
        :pve-stats="pveStats"
        :pvp-stats="pvpStats"
        :is-in-playing-match="isInPlayingMatch"
        :remaining-renames="remainingRenames"
        :is-updating-profile="isUpdatingProfile"
        :rename-input="renameInput"
        :receive-opponent-chat="receiveOpponentChat"
        :sound-enabled="soundEnabled"
        @update:rename-input="emit('update:renameInput', $event)"
        @rename="emit('rename')"
        @upload-avatar="emit('upload-avatar', $event)"
        @toast="emit('toast', $event)"
        @open-auth="emit('open-auth', $event)"
        @logout="emit('logout')"
        @quick-guest="emit('quick-guest')"
        @update:receive-opponent-chat="emit('update:receiveOpponentChat', $event)"
        @update:sound-enabled="emit('update:soundEnabled', $event)"
      />

      <button
        class="icon-btn"
        :class="{ active: sidebarVisible }"
        :title="sidebarVisible ? '隐藏侧栏' : '显示侧栏'"
        :aria-label="sidebarVisible ? '隐藏侧栏' : '显示侧栏'"
        @click="emit('toggle-sidebar')"
      >
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.6"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <rect x="3" y="4" width="18" height="16" rx="2" />
          <line x1="15" y1="4" x2="15" y2="20" />
        </svg>
      </button>
    </div>
  </header>
</template>

<style scoped>
/* Minimalist top bar (48px) */
.nav-bar {
  height: 48px;
  padding: 0 20px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  border-bottom: 1px solid var(--border-subtle);
  background: var(--bg-nav);
  backdrop-filter: blur(10px);
  position: sticky;
  top: 0;
  z-index: 48;
}

.nav-bar.is-battle-nav {
  background: rgba(15, 18, 26, 0.14);
  backdrop-filter: blur(10px);
  -webkit-backdrop-filter: blur(10px);
  border-bottom-color: rgba(255, 255, 255, 0.06);
}

.nav-left {
  display: flex;
  align-items: center;
  gap: 16px;
  min-width: 0;
}

.brand {
  font-size: 14px;
  font-weight: 600;
  letter-spacing: 0.04em;
  color: var(--text-primary);
  white-space: nowrap;
}

.brand-btn {
  border: none;
  background: transparent;
  padding: 4px 6px;
  margin-left: -6px;
  border-radius: 6px;
  cursor: pointer;
  transition: background-color 0.15s ease, opacity 0.15s ease;
}

.brand-btn:hover {
  background: var(--bg-hover);
}

.mode-nav {
  display: flex;
  align-items: center;
  gap: 6px;
}

.nav-btn {
  height: 30px;
  padding: 0 12px;
  border-radius: 6px;
  border: 1px solid var(--border-subtle);
  background: transparent;
  color: var(--text-primary);
  font-size: 13px;
  cursor: pointer;
  white-space: nowrap;
  transition: background-color 0.15s ease, border-color 0.15s ease;
}

.nav-btn:hover:not(:disabled) {
  background: var(--bg-hover);
  border-color: var(--border-strong);
}

.nav-btn.active {
  background: var(--bg-active);
  border-color: var(--border-strong);
}

.nav-btn:disabled {
  opacity: 0.35;
  cursor: not-allowed;
}

.nav-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.nav-hint {
  font-size: 12px;
  color: var(--text-muted);
  margin-right: 4px;
}

.icon-btn {
  width: 32px;
  height: 32px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid transparent;
  border-radius: 6px;
  background: transparent;
  color: var(--icon-color);
  cursor: pointer;
  transition: color 0.15s ease, background-color 0.15s ease;
}

.icon-btn svg {
  width: 18px;
  height: 18px;
}

.icon-btn:hover {
  color: var(--icon-hover);
  background: var(--bg-hover);
}

.icon-btn.active {
  color: var(--icon-hover);
}

@media (max-width: 780px) {
  .nav-bar {
    height: 46px;
    padding: 0 10px;
    gap: 6px;
  }
  .nav-left {
    gap: 8px;
  }
  .brand {
    font-size: 13px;
  }
  .mode-nav {
    gap: 3px;
  }
  .nav-btn {
    height: 28px;
    padding: 0 8px;
    font-size: 12px;
  }
}

@media (max-width: 480px) {
  .brand {
    font-size: 12px;
    letter-spacing: 0.01em;
  }
  .nav-btn {
    padding: 0 6px;
    font-size: 11.5px;
  }
  .nav-hint {
    display: none;
  }
}
</style>
