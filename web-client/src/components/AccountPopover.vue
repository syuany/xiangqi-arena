<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue';
import type { DifficultyRecord, PvEStats } from '../game/types';

type AccountSubPanel = null | 'ai-stats' | 'pvp-stats' | 'rename';

const MAX_AVATAR_UPLOAD_BYTES = 2 * 1024 * 1024;
const MAX_AVATAR_DATA_URL_BYTES = 80 * 1024;
const AVATAR_CROP_SIZE = 200;

const props = defineProps<{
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

const accountWrapRef = ref<HTMLElement | null>(null);
const popoverShellRef = ref<HTMLElement | null>(null);
const settingsBtnRef = ref<HTMLButtonElement | null>(null);
const avatarFileInputRef = ref<HTMLInputElement | null>(null);
const accountPopoverOpen = ref(false);
const accountSubPanel = ref<AccountSubPanel>(null);
const settingsPanelOpen = ref(false);
const settingsFlyoutTop = ref(0);
const isPickingAvatarFile = ref(false);
let accountHoverCloseTimer: number | null = null;

const aiTotalStats = computed<DifficultyRecord>(() => ({
  wins:
    props.pveStats.easy.wins +
    props.pveStats.medium.wins +
    props.pveStats.master.wins,
  losses:
    props.pveStats.easy.losses +
    props.pveStats.medium.losses +
    props.pveStats.master.losses,
  draws:
    props.pveStats.easy.draws +
    props.pveStats.medium.draws +
    props.pveStats.master.draws,
}));

const pvpWinRate = computed<string>(() => {
  const total =
    props.pvpStats.wins + props.pvpStats.losses + props.pvpStats.draws;
  if (total <= 0) return '--';
  return `${Math.round((props.pvpStats.wins / total) * 100)}%`;
});

function clearAccountHoverTimer(): void {
  if (accountHoverCloseTimer !== null) {
    window.clearTimeout(accountHoverCloseTimer);
    accountHoverCloseTimer = null;
  }
}

function handleAccountMouseEnter(): void {
  if (
    typeof window !== 'undefined' &&
    window.matchMedia('(hover: none)').matches
  ) {
    return;
  }
  clearAccountHoverTimer();
  accountPopoverOpen.value = true;
}

function handleAccountMouseLeave(): void {
  if (
    typeof window !== 'undefined' &&
    window.matchMedia('(hover: none)').matches
  ) {
    return;
  }
  if (
    isPickingAvatarFile.value ||
    accountSubPanel.value !== null ||
    settingsPanelOpen.value
  ) {
    return;
  }
  const activeEl = document.activeElement;
  if (
    activeEl &&
    accountWrapRef.value?.contains(activeEl) &&
    (activeEl.tagName === 'INPUT' || activeEl.tagName === 'TEXTAREA')
  ) {
    return;
  }
  clearAccountHoverTimer();
  accountHoverCloseTimer = window.setTimeout(() => {
    accountPopoverOpen.value = false;
    accountSubPanel.value = null;
    settingsPanelOpen.value = false;
    accountHoverCloseTimer = null;
  }, 160);
}

function handleAccountAvatarClick(): void {
  clearAccountHoverTimer();
  accountPopoverOpen.value = !accountPopoverOpen.value;
  if (!accountPopoverOpen.value) {
    accountSubPanel.value = null;
    settingsPanelOpen.value = false;
  }
}

function close(): void {
  clearAccountHoverTimer();
  accountPopoverOpen.value = false;
  accountSubPanel.value = null;
  settingsPanelOpen.value = false;
}

function isOpen(): boolean {
  return accountPopoverOpen.value;
}

function containsTarget(target: Node | null): boolean {
  return Boolean(
    accountWrapRef.value && target && accountWrapRef.value.contains(target),
  );
}

function toggleAccountSubPanel(panel: Exclude<AccountSubPanel, null>): void {
  accountSubPanel.value = accountSubPanel.value === panel ? null : panel;
}

function updateSettingsFlyoutTop(): void {
  const shell = popoverShellRef.value;
  const btn = settingsBtnRef.value;
  if (!shell || !btn) {
    settingsFlyoutTop.value = 0;
    return;
  }
  const shellRect = shell.getBoundingClientRect();
  const btnRect = btn.getBoundingClientRect();
  settingsFlyoutTop.value = Math.max(0, Math.round(btnRect.top - shellRect.top));
}

function toggleSettingsPanel(): void {
  if (!settingsPanelOpen.value) {
    updateSettingsFlyoutTop();
  }
  settingsPanelOpen.value = !settingsPanelOpen.value;
}

watch(
  [accountSubPanel, () => props.loggedIn, () => props.isGuest],
  () => {
    if (settingsPanelOpen.value) {
      void nextTick(updateSettingsFlyoutTop);
    }
  },
);

function handleRenameInput(ev: Event): void {
  const input = ev.target as HTMLInputElement | null;
  if (!input) return;
  emit('update:renameInput', input.value);
}

function triggerAvatarUpload(): void {
  if (!props.loggedIn || props.isUpdatingProfile) return;
  if (props.isGuest) {
    emit('toast', '游客账号不支持修改昵称和头像，请先注册正式账号');
    return;
  }
  isPickingAvatarFile.value = true;
  clearAccountHoverTimer();
  window.addEventListener(
    'focus',
    () => {
      window.setTimeout(() => {
        isPickingAvatarFile.value = false;
      }, 300);
    },
    { once: true },
  );
  avatarFileInputRef.value?.click();
}

function encodeCroppedAvatar(canvas: HTMLCanvasElement): string | null {
  const qualities = [0.82, 0.68, 0.55];
  for (const q of qualities) {
    let url = canvas.toDataURL('image/webp', q);
    if (!url.startsWith('data:image/webp;base64,')) {
      url = canvas.toDataURL('image/jpeg', q);
    }
    if (url.length <= MAX_AVATAR_DATA_URL_BYTES) {
      return url;
    }
  }
  const fallbackJpeg = canvas.toDataURL('image/jpeg', 0.45);
  return fallbackJpeg.length <= MAX_AVATAR_DATA_URL_BYTES ? fallbackJpeg : null;
}

function handleAvatarFileChange(ev: Event): void {
  isPickingAvatarFile.value = false;
  const input = ev.target as HTMLInputElement | null;
  const file = input?.files?.[0];
  if (input) {
    input.value = '';
  }
  if (!file || !props.loggedIn || props.isUpdatingProfile) return;

  const allowedTypes = new Set(['image/png', 'image/jpeg', 'image/webp']);
  if (!allowedTypes.has(file.type)) {
    emit('toast', '仅支持 PNG、JPG、WebP 格式图片');
    return;
  }
  if (file.size > MAX_AVATAR_UPLOAD_BYTES) {
    emit('toast', '头像图片大小不能超过 2MB');
    return;
  }

  const objectUrl = URL.createObjectURL(file);
  const img = new Image();
  img.onload = () => {
    URL.revokeObjectURL(objectUrl);
    try {
      const w = img.naturalWidth || img.width;
      const h = img.naturalHeight || img.height;
      if (w <= 0 || h <= 0) {
        emit('toast', '图片尺寸无效，请重新选择');
        return;
      }
      const side = Math.min(w, h);
      const sx = Math.floor((w - side) / 2);
      const sy = Math.floor((h - side) / 2);
      const canvas = document.createElement('canvas');
      canvas.width = AVATAR_CROP_SIZE;
      canvas.height = AVATAR_CROP_SIZE;
      const ctx = canvas.getContext('2d');
      if (!ctx) {
        emit('toast', '浏览器不支持图片裁剪');
        return;
      }
      ctx.imageSmoothingEnabled = true;
      ctx.imageSmoothingQuality = 'high';
      ctx.drawImage(
        img,
        sx,
        sy,
        side,
        side,
        0,
        0,
        AVATAR_CROP_SIZE,
        AVATAR_CROP_SIZE,
      );
      const dataUrl = encodeCroppedAvatar(canvas);
      if (!dataUrl) {
        emit('toast', '压缩后图片仍然过大，请换一张图片');
        return;
      }
      emit('upload-avatar', dataUrl);
    } catch {
      emit('toast', '处理头像图片失败，请重试');
    }
  };
  img.onerror = () => {
    URL.revokeObjectURL(objectUrl);
    emit('toast', '无法读取所选图片，请重新选择');
  };
  img.src = objectUrl;
}

onBeforeUnmount(() => {
  clearAccountHoverTimer();
});

defineExpose({
  containsTarget,
  close,
  isOpen,
});
</script>

<template>
  <!-- Circular user avatar + hover-zoom popover card (to the left of theme toggle) -->
  <div
    ref="accountWrapRef"
    class="nav-account-wrap"
    :class="{ open: accountPopoverOpen, 'settings-open': settingsPanelOpen }"
    @mouseenter="handleAccountMouseEnter"
    @mouseleave="handleAccountMouseLeave"
  >
    <button
      class="nav-avatar-btn"
      type="button"
      :class="{
        open: accountPopoverOpen,
        'settings-open': settingsPanelOpen,
        'is-guest': !loggedIn,
        'has-img': loggedIn,
      }"
      :title="loggedIn ? nickname : '登录账号'"
      :aria-label="loggedIn ? `个人账号：${nickname}` : '登录账号'"
      :aria-expanded="accountPopoverOpen"
      @click="handleAccountAvatarClick"
    >
      <img
        v-if="loggedIn"
        :src="avatarSrc"
        :alt="nickname"
        class="nav-avatar-img"
      />
      <span v-else class="nav-avatar-guest">登录</span>
    </button>

    <input
      ref="avatarFileInputRef"
      type="file"
      accept="image/png,image/jpeg,image/webp"
      class="sr-only-input"
      @change="handleAvatarFileChange"
    />

    <Transition name="account-pop">
      <div
        v-if="accountPopoverOpen"
        ref="popoverShellRef"
        class="account-popover-shell"
        :class="{ 'settings-open': settingsPanelOpen }"
      >
        <div
          class="account-popover"
          role="dialog"
          aria-label="个人账号卡片"
          @scroll="settingsPanelOpen && updateSettingsFlyoutTop()"
        >
        <template v-if="loggedIn">
          <div class="account-header">
            <div class="account-nickname">
              <span>{{ nickname }}</span>
              <span v-if="isGuest" class="account-guest-badge">游客</span>
            </div>
            <div v-if="!isGuest && username" class="account-username">
              @{{ username }}
            </div>
            <div class="account-meta-line">
              <span>棋力：<strong>{{ elo }}</strong></span>
              <span class="meta-sep">·</span>
              <span>积分：<strong>{{ points }}</strong></span>
            </div>
          </div>

          <div class="account-menu">
            <button
              class="account-menu-row"
              type="button"
              :class="{ expanded: accountSubPanel === 'ai-stats' }"
              @click="toggleAccountSubPanel('ai-stats')"
            >
              <span class="account-menu-left">
                <svg
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.7"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <rect x="4" y="6" width="16" height="12" rx="3" />
                  <line x1="12" y1="2" x2="12" y2="6" />
                  <circle cx="9.5" cy="12" r="1.2" />
                  <circle cx="14.5" cy="12" r="1.2" />
                </svg>
                <span>AI 战绩</span>
              </span>
              <span class="account-menu-chevron" aria-hidden="true">›</span>
            </button>

            <div
              v-if="accountSubPanel === 'ai-stats'"
              class="account-sub-panel"
            >
              <div class="account-stats-grid">
                <div class="account-stats-cell">
                  <strong>{{ aiTotalStats.wins }}</strong>
                  <span>总胜</span>
                </div>
                <div class="account-stats-cell">
                  <strong>{{ aiTotalStats.losses }}</strong>
                  <span>总负</span>
                </div>
                <div class="account-stats-cell">
                  <strong>{{ aiTotalStats.draws }}</strong>
                  <span>总和</span>
                </div>
              </div>
              <div class="account-stats-tiers">
                <div class="account-tier-row">
                  <span class="account-tier-name">入门</span>
                  <span class="account-tier-val">
                    {{ pveStats.easy.wins }} 胜 · {{ pveStats.easy.losses }} 负 · {{ pveStats.easy.draws }} 和
                  </span>
                </div>
                <div class="account-tier-row">
                  <span class="account-tier-name">进阶</span>
                  <span class="account-tier-val">
                    {{ pveStats.medium.wins }} 胜 · {{ pveStats.medium.losses }} 负 · {{ pveStats.medium.draws }} 和
                  </span>
                </div>
                <div class="account-tier-row">
                  <span class="account-tier-name">大师</span>
                  <span class="account-tier-val">
                    {{ pveStats.master.wins }} 胜 · {{ pveStats.master.losses }} 负 · {{ pveStats.master.draws }} 和
                  </span>
                </div>
              </div>
            </div>

            <button
              class="account-menu-row"
              type="button"
              :class="{ expanded: accountSubPanel === 'pvp-stats' }"
              @click="toggleAccountSubPanel('pvp-stats')"
            >
              <span class="account-menu-left">
                <svg
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.7"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
                  <circle cx="9" cy="7" r="4" />
                  <path d="M22 21v-2a4 4 0 0 0-3-3.87" />
                  <path d="M16 3.13a4 4 0 0 1 0 7.75" />
                </svg>
                <span>对战战绩</span>
              </span>
              <span class="account-menu-chevron" aria-hidden="true">›</span>
            </button>

            <div
              v-if="accountSubPanel === 'pvp-stats'"
              class="account-sub-panel"
            >
              <div class="account-stats-grid four-col">
                <div class="account-stats-cell">
                  <strong>{{ pvpStats.wins }}</strong>
                  <span>胜</span>
                </div>
                <div class="account-stats-cell">
                  <strong>{{ pvpStats.losses }}</strong>
                  <span>负</span>
                </div>
                <div class="account-stats-cell">
                  <strong>{{ pvpStats.draws }}</strong>
                  <span>和</span>
                </div>
                <div class="account-stats-cell">
                  <strong>{{ pvpWinRate }}</strong>
                  <span>胜率</span>
                </div>
              </div>
            </div>

            <template v-if="isGuest">
              <button
                class="account-menu-row account-upgrade-cta"
                type="button"
                @click="emit('open-auth', 'upgrade')"
              >
                <span class="account-menu-left">
                  <svg
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="1.7"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  >
                    <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
                    <circle cx="9" cy="7" r="4" />
                    <line x1="19" y1="8" x2="19" y2="14" />
                    <line x1="22" y1="11" x2="16" y2="11" />
                  </svg>
                  <span>注册正式账号（保留战绩与积分）</span>
                </span>
                <span class="account-menu-chevron" aria-hidden="true">›</span>
              </button>
            </template>

            <template v-else>
              <button
                class="account-menu-row"
                type="button"
                :disabled="isUpdatingProfile"
                @click="triggerAvatarUpload"
              >
                <span class="account-menu-left">
                  <svg
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="1.7"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  >
                    <rect x="3" y="3" width="18" height="18" rx="3" />
                    <circle cx="8.5" cy="8.5" r="1.5" />
                    <path d="M21 15l-5-5L5 21" />
                  </svg>
                  <span>修改头像</span>
                </span>
                <span class="account-menu-chevron" aria-hidden="true">›</span>
              </button>

              <button
                class="account-menu-row"
                type="button"
                :class="{ expanded: accountSubPanel === 'rename' }"
                @click="toggleAccountSubPanel('rename')"
              >
                <span class="account-menu-left">
                  <svg
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="1.7"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  >
                    <path d="M12 20h9" />
                    <path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4Z" />
                  </svg>
                  <span>修改昵称</span>
                </span>
                <span class="account-menu-right">
                  <span class="account-menu-hint">
                    {{
                      isInPlayingMatch
                        ? '对局中不可改'
                        : `剩余 ${remainingRenames} 次`
                    }}
                  </span>
                  <span class="account-menu-chevron" aria-hidden="true">›</span>
                </span>
              </button>

              <div
                v-if="accountSubPanel === 'rename'"
                class="account-sub-panel"
              >
                <div class="rename-row">
                  <input
                    :value="renameInput"
                    class="field-input"
                    maxlength="32"
                    placeholder="2~16 个字符"
                    :disabled="isUpdatingProfile"
                    @input="handleRenameInput"
                    @keyup.enter="emit('rename')"
                  />
                  <button
                    class="ghost-btn"
                    type="button"
                    :disabled="isUpdatingProfile"
                    @click="emit('rename')"
                  >
                    保存
                  </button>
                </div>
                <p class="account-rename-info">
                  剩余改名次数：{{ remainingRenames }} 次
                </p>
                <p v-if="isInPlayingMatch" class="account-rename-lock">
                  对局进行中暂不可改名
                </p>
              </div>
            </template>

            <div class="account-menu-divider" />

            <button
              ref="settingsBtnRef"
              class="account-menu-row"
              type="button"
              :class="{ 'settings-active': settingsPanelOpen }"
              :aria-expanded="settingsPanelOpen"
              @click="toggleSettingsPanel"
            >
              <span class="account-menu-left">
                <svg
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.7"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <circle cx="12" cy="12" r="3" />
                  <path
                    d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.604.852.997 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"
                  />
                </svg>
                <span>设置</span>
              </span>
              <span class="account-menu-chevron" aria-hidden="true">›</span>
            </button>

            <button
              class="account-menu-row"
              type="button"
              @click="emit('open-auth', 'login')"
            >
              <span class="account-menu-left">
                <svg
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.7"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <path d="M16 3h5v5" />
                  <path d="M4 20 21 3" />
                  <path d="M21 16v5h-5" />
                  <path d="M15 15l6 6" />
                  <path d="M4 4l5 5" />
                </svg>
                <span>切换账号</span>
              </span>
              <span class="account-menu-chevron" aria-hidden="true">›</span>
            </button>

            <button
              class="account-menu-row"
              type="button"
              @click="emit('logout')"
            >
              <span class="account-menu-left">
                <svg
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.7"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4" />
                  <polyline points="16 17 21 12 16 7" />
                  <line x1="21" y1="12" x2="9" y2="12" />
                </svg>
                <span>退出登录</span>
              </span>
              <span class="account-menu-chevron" aria-hidden="true">›</span>
            </button>
          </div>
        </template>

        <template v-else>
          <div class="account-header">
            <div class="account-nickname">棋友未登录</div>
            <div class="account-guest-sub">登录后同步棋力、战绩与自定义头像</div>
          </div>
          <div class="account-guest-form">
            <button
              class="solid-btn"
              type="button"
              @click="emit('open-auth', 'login')"
            >
              登录 / 注册
            </button>
            <button
              class="ghost-btn"
              type="button"
              @click="emit('quick-guest')"
            >
              以游客身份快速体验
            </button>
          </div>
          <div class="account-menu account-guest-settings-menu">
            <div class="account-menu-divider" />
            <button
              ref="settingsBtnRef"
              class="account-menu-row"
              type="button"
              :class="{ 'settings-active': settingsPanelOpen }"
              :aria-expanded="settingsPanelOpen"
              @click="toggleSettingsPanel"
            >
              <span class="account-menu-left">
                <svg
                  viewBox="0 0 24 24"
                  fill="none"
                  stroke="currentColor"
                  stroke-width="1.7"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                >
                  <circle cx="12" cy="12" r="3" />
                  <path
                    d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.604.852.997 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"
                  />
                </svg>
                <span>设置</span>
              </span>
              <span class="account-menu-chevron" aria-hidden="true">›</span>
            </button>
          </div>
        </template>
      </div>

      <Transition name="settings-fly">
        <div
          v-if="settingsPanelOpen"
          class="account-settings-flyout"
          :style="{ '--settings-top': `${settingsFlyoutTop}px` }"
          role="dialog"
          aria-label="偏好设置"
        >
          <div class="settings-flyout-header">
            <span>偏好设置</span>
            <button
              class="settings-flyout-close"
              type="button"
              aria-label="关闭设置"
              @click="settingsPanelOpen = false"
            >
              ×
            </button>
          </div>
          <div class="settings-flyout-list">
            <div class="settings-toggle-row">
              <span class="settings-toggle-title">对局时接收对方消息</span>
              <button
                class="settings-switch"
                :class="{ checked: receiveOpponentChat }"
                type="button"
                role="switch"
                :aria-checked="receiveOpponentChat"
                aria-label="对局时接收对方消息"
                @click="emit('update:receiveOpponentChat', !receiveOpponentChat)"
              >
                <span class="settings-switch-thumb" />
              </button>
            </div>

            <div class="settings-toggle-row">
              <span class="settings-toggle-title">下棋音效</span>
              <button
                class="settings-switch"
                :class="{ checked: soundEnabled }"
                type="button"
                role="switch"
                :aria-checked="soundEnabled"
                aria-label="下棋音效"
                @click="emit('update:soundEnabled', !soundEnabled)"
              >
                <span class="settings-switch-thumb" />
              </button>
            </div>
          </div>
        </div>
      </Transition>
    </div>
    </Transition>
  </div>
</template>

<style scoped>
/* Circular user avatar + hover-zoom popover (left of theme toggle) */
.nav-account-wrap {
  --popover-w: 296px;
  --settings-w: 244px;
  --settings-gap: 8px;
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  margin-right: 4px;
  z-index: 60;
}

/* Invisible hover bridge on unclipped parent between navbar avatar and popover card */
.nav-account-wrap.open::after {
  content: '';
  position: absolute;
  top: 32px;
  right: 0;
  width: var(--popover-w);
  height: 22px;
  z-index: 59;
}

.nav-avatar-btn {
  position: relative;
  z-index: 62;
  width: 34px;
  height: 34px;
  padding: 0;
  border-radius: 50%;
  border: 1.5px solid var(--border-strong);
  background: var(--bg-surface);
  color: var(--text-primary);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  cursor: pointer;
  transform-origin: center center;
  transition:
    transform 0.28s cubic-bezier(0.22, 1, 0.36, 1),
    box-shadow 0.28s ease,
    border-color 0.2s ease;
}

.nav-avatar-btn.has-img {
  border-color: var(--border-strong);
}

.nav-avatar-btn.is-guest {
  background: var(--bg-hover);
  border-style: dashed;
}

.nav-avatar-btn:hover:not(.open) {
  border-color: var(--text-secondary);
}

/* Smoothly zooms ~1.85x and glides down to sit half-overlapping the top center of the card */
.nav-avatar-btn.open {
  transform: translate(calc((var(--popover-w) - 34px) / -2), 34px) scale(1.85);
  border-color: var(--text-primary);
  box-shadow:
    0 0 0 2.5px var(--bg-surface),
    0 8px 22px rgba(0, 0, 0, 0.38);
}

.nav-avatar-btn.open.settings-open {
  transform: translate(
      calc((var(--popover-w) - 34px) / -2 - var(--settings-w) - var(--settings-gap)),
      34px
    )
    scale(1.85);
}

.nav-avatar-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.nav-avatar-guest {
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.02em;
  color: var(--text-secondary);
  user-select: none;
}

.account-popover-shell {
  position: absolute;
  top: 50px;
  right: 0;
  width: var(--popover-w);
  z-index: 60;
  transition: transform 0.24s cubic-bezier(0.22, 1, 0.36, 1);
}

.account-popover-shell.settings-open {
  transform: translateX(calc(-1 * (var(--settings-w) + var(--settings-gap))));
}

.account-popover {
  position: relative;
  width: var(--popover-w);
  max-height: calc(100vh - 76px);
  overflow-y: auto;
  padding: 44px 16px 14px 16px;
  box-sizing: border-box;
  border-radius: 12px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  box-shadow:
    0 18px 46px rgba(0, 0, 0, 0.42),
    0 2px 10px rgba(0, 0, 0, 0.22);
}

.account-settings-flyout {
  position: absolute;
  top: var(--settings-top, 0px);
  left: calc(100% + var(--settings-gap));
  width: var(--settings-w);
  padding: 12px 14px 14px 14px;
  box-sizing: border-box;
  border-radius: 12px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  box-shadow:
    0 18px 46px rgba(0, 0, 0, 0.42),
    0 2px 10px rgba(0, 0, 0, 0.22);
  z-index: 61;
  transition: top 0.16s cubic-bezier(0.22, 1, 0.36, 1);
}

.settings-fly-enter-active,
.settings-fly-leave-active {
  transition:
    opacity 0.18s ease,
    transform 0.22s cubic-bezier(0.22, 1, 0.36, 1);
}

.settings-fly-enter-from,
.settings-fly-leave-to {
  opacity: 0;
  transform: translateX(-10px) scale(0.97);
}

.settings-flyout-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-bottom: 10px;
  margin-bottom: 10px;
  border-bottom: 1px solid var(--border-subtle);
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
}

.settings-flyout-close {
  width: 24px;
  height: 24px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-muted);
  font-size: 16px;
  line-height: 1;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: background-color 0.14s ease, color 0.14s ease;
}

.settings-flyout-close:hover {
  background: var(--bg-hover);
  color: var(--text-primary);
}

.settings-flyout-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.settings-toggle-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.settings-toggle-title {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-primary);
  line-height: 1.3;
}

.settings-switch {
  position: relative;
  width: 38px;
  height: 22px;
  padding: 2px;
  border: 1px solid var(--border-strong);
  border-radius: 999px;
  background: var(--bg-input);
  cursor: pointer;
  flex-shrink: 0;
  transition:
    background-color 0.18s ease,
    border-color 0.18s ease;
}

.settings-switch.checked {
  background: var(--accent, #22c55e);
  border-color: transparent;
}

.settings-switch-thumb {
  display: block;
  width: 16px;
  height: 16px;
  border-radius: 50%;
  background: #ffffff;
  box-shadow: 0 1px 3px rgba(0, 0, 0, 0.32);
  transform: translateX(0);
  transition: transform 0.18s cubic-bezier(0.22, 1, 0.36, 1);
}

.settings-switch.checked .settings-switch-thumb {
  transform: translateX(16px);
}

.account-menu-row.settings-active {
  background: var(--bg-hover);
  color: var(--text-primary);
}

.account-guest-settings-menu {
  margin-top: 8px;
}

.account-pop-enter-active,
.account-pop-leave-active {
  transition:
    opacity 0.2s ease,
    transform 0.22s cubic-bezier(0.22, 1, 0.36, 1);
}

.account-pop-enter-from,
.account-pop-leave-to {
  opacity: 0;
  transform: translateY(-6px) scale(0.97);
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

.account-header {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 6px;
}

.account-nickname {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  font-size: 16px;
  font-weight: 600;
  color: var(--text-primary);
  line-height: 1.25;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.account-username {
  font-size: 12px;
  font-weight: 400;
  color: var(--text-muted);
  line-height: 1.2;
  margin-top: -2px;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.account-guest-badge {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 500;
  color: var(--accent);
  background: color-mix(in srgb, var(--accent) 14%, transparent);
  border: 1px solid color-mix(in srgb, var(--accent) 32%, transparent);
  flex-shrink: 0;
}

.account-upgrade-cta {
  color: var(--accent);
  font-weight: 500;
}

.account-meta-line {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  font-size: 12px;
  color: var(--text-secondary);
  font-variant-numeric: tabular-nums;
}

.account-meta-line strong {
  color: var(--text-primary);
  font-weight: 600;
}

.account-meta-line .meta-sep {
  opacity: 0.45;
}

.account-stats-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 6px;
  text-align: center;
}

.account-stats-grid.four-col {
  grid-template-columns: repeat(4, 1fr);
}

.account-stats-cell {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
  padding: 4px 2px;
}

.account-stats-cell strong {
  font-size: 15px;
  font-weight: 700;
  color: var(--text-primary);
  font-variant-numeric: tabular-nums;
  line-height: 1.2;
}

.account-stats-cell span {
  font-size: 11px;
  color: var(--text-muted);
}

.account-stats-tiers {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding-top: 6px;
  border-top: 1px solid var(--border-subtle);
}

.account-tier-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 11.5px;
}

.account-tier-name {
  color: var(--text-secondary);
  font-weight: 500;
}

.account-tier-val {
  color: var(--text-primary);
  font-variant-numeric: tabular-nums;
}

.account-rename-info {
  margin: 6px 0 0;
  font-size: 11.5px;
  line-height: 1.45;
  color: var(--text-muted);
}

.account-rename-lock {
  margin: 0;
  font-size: 11.5px;
  color: var(--text-muted);
}

.account-menu {
  margin-top: 10px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.account-menu-row {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 9px 10px;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--text-primary);
  font-size: 13px;
  cursor: pointer;
  transition: background-color 0.14s ease;
}

.account-menu-row:hover,
.account-menu-row.expanded {
  background: var(--bg-hover);
}

.account-menu-left {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.account-menu-left svg {
  width: 16px;
  height: 16px;
  color: var(--text-secondary);
  flex-shrink: 0;
}

.account-menu-right {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.account-menu-hint {
  font-size: 11px;
  color: var(--text-muted);
}

.account-menu-chevron {
  font-size: 16px;
  line-height: 1;
  color: var(--text-muted);
  transition: transform 0.16s ease;
}

.account-menu-row.expanded .account-menu-chevron {
  transform: rotate(90deg);
}

.account-menu-divider {
  height: 1px;
  margin: 6px 4px;
  background: var(--border-subtle);
}

.account-sub-panel {
  margin: 2px 0 6px 0;
  padding: 10px;
  border-radius: 8px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.account-guest-sub {
  font-size: 12px;
  color: var(--text-muted);
}

.account-guest-form {
  margin-top: 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.rename-row {
  display: flex;
  align-items: center;
  gap: 6px;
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

.rename-row .field-input {
  flex: 1;
  height: 30px;
  font-size: 12px;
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

@media (max-width: 780px) {
  .nav-account-wrap {
    --popover-w: min(296px, calc(100vw - 20px));
  }
  .account-popover-shell {
    top: 48px;
  }
}

@media (max-width: 640px) {
  .nav-avatar-btn.open.settings-open {
    transform: translate(calc((var(--popover-w) - 34px) / -2), 34px) scale(1.85);
  }
  .account-popover-shell.settings-open {
    transform: none;
  }
  .account-settings-flyout {
    position: static;
    width: 100%;
    margin-top: 8px;
  }
}
</style>
