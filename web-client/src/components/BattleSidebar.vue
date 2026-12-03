<script setup lang="ts">
export type SidebarTab =
  | 'create'
  | 'join'
  | 'rank'
  | 'replay'
  | 'shop'
  | 'backpack';

defineProps<{
  roomDialogMode: 'create' | 'join' | null;
  activeDrawer: SidebarTab | null;
  hasActiveReplay: boolean;
  hasBattleWallpaper: boolean;
}>();

const emit = defineEmits<{
  (e: 'select', tab: SidebarTab): void;
}>();
</script>

<template>
  <!-- Transparent monochrome vector outer right sidebar -->
  <nav
    class="vector-sidebar"
    :class="{ 'has-battle-wallpaper': hasBattleWallpaper }"
    aria-label="功能侧栏"
  >
    <button
      class="rail-item"
      :class="{ active: roomDialogMode === 'create' }"
      @click="emit('select', 'create')"
    >
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="1.6"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <rect x="4" y="4" width="16" height="16" rx="3" />
        <line x1="12" y1="8" x2="12" y2="16" />
        <line x1="8" y1="12" x2="16" y2="12" />
      </svg>
      <span>建房</span>
    </button>

    <button
      class="rail-item"
      :class="{ active: roomDialogMode === 'join' }"
      @click="emit('select', 'join')"
    >
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="1.6"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <path d="M15 3h4a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-4" />
        <polyline points="10 17 15 12 10 7" />
        <line x1="15" y1="12" x2="3" y2="12" />
      </svg>
      <span>进房</span>
    </button>

    <button
      class="rail-item"
      :class="{ active: activeDrawer === 'rank' }"
      @click="emit('select', 'rank')"
    >
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="1.6"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <rect x="4" y="13" width="4" height="7" rx="1" />
        <rect x="10" y="6" width="4" height="14" rx="1" />
        <rect x="16" y="10" width="4" height="10" rx="1" />
      </svg>
      <span>排行</span>
    </button>

    <button
      class="rail-item"
      :class="{ active: activeDrawer === 'replay' || hasActiveReplay }"
      @click="emit('select', 'replay')"
    >
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="1.6"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <path d="M3 12a9 9 0 1 0 3-6.7L3 8" />
        <path d="M3 3v5h5" />
        <polyline points="12 7 12 12 15.5 14" />
      </svg>
      <span>复盘</span>
    </button>

    <button
      class="rail-item"
      :class="{ active: activeDrawer === 'shop' }"
      @click="emit('select', 'shop')"
    >
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="1.6"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <path d="M6 2L3 6v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2V6l-3-4z" />
        <line x1="3" y1="6" x2="21" y2="6" />
        <path d="M16 10a4 4 0 0 1-8 0" />
      </svg>
      <span>商城</span>
    </button>

    <button
      class="rail-item"
      :class="{ active: activeDrawer === 'backpack' }"
      @click="emit('select', 'backpack')"
    >
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="1.6"
        stroke-linecap="round"
        stroke-linejoin="round"
      >
        <path d="M9 6V5a3 3 0 0 1 6 0v1" />
        <rect x="4" y="6" width="16" height="15" rx="3" />
        <path d="M4 12h16" />
        <path d="M9 12v3a1 1 0 0 0 1 1h4a1 1 0 0 0 1-1v-3" />
      </svg>
      <span>背包</span>
    </button>
  </nav>
</template>

<style scoped>
/* Transparent monochrome vector outer right sidebar */
.vector-sidebar {
  position: fixed;
  right: 12px;
  top: 50%;
  transform: translateY(-50%);
  display: flex;
  flex-direction: column;
  gap: 8px;
  background: transparent;
  border: none;
  box-shadow: none;
  z-index: 30;
}

.rail-item {
  width: 48px;
  padding: 7px 4px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 3px;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--icon-color);
  font-size: 11px;
  cursor: pointer;
  transition: color 0.15s ease, background-color 0.15s ease;
}

.rail-item svg {
  width: 20px;
  height: 20px;
}

.rail-item:hover {
  color: var(--icon-hover);
  background: var(--bg-hover);
}

.rail-item.active {
  color: var(--icon-hover);
  background: var(--bg-active);
}

.vector-sidebar.has-battle-wallpaper .rail-item {
  text-shadow: 0 1px 3px rgba(0, 0, 0, 0.78), 0 0 8px rgba(0, 0, 0, 0.45);
}

.vector-sidebar.has-battle-wallpaper .rail-item svg {
  filter: drop-shadow(0 1px 2px rgba(0, 0, 0, 0.72));
}

@media (max-width: 780px) {
  /* Mobile bottom dock for right sidebar */
  .vector-sidebar {
    position: fixed;
    left: 0;
    right: 0;
    top: auto;
    bottom: 0;
    transform: none;
    flex-direction: row;
    justify-content: space-around;
    align-items: center;
    gap: 2px;
    padding: 4px 6px calc(4px + env(safe-area-inset-bottom, 0px));
    background: var(--bg-nav);
    border-top: 1px solid var(--border-subtle);
    backdrop-filter: blur(12px);
    z-index: 35;
  }
  .rail-item {
    flex: 1;
    width: auto;
    padding: 5px 2px;
    font-size: 10px;
    gap: 2px;
  }
  .rail-item svg {
    width: 18px;
    height: 18px;
  }
}
</style>
