<script setup lang="ts">
import { type LeaderboardEntry } from '../game/types';

defineProps<{
  entries: readonly LeaderboardEntry[];
  selfRank: number;
  myUid: number;
  loggedIn: boolean;
}>();

const emit = defineEmits<{
  (e: 'refresh'): void;
}>();
</script>

<template>
  <div class="drawer-body">
    <div class="drawer-toolbar">
      <span class="muted-text">
        {{ selfRank > 0 ? `我的排名：第 ${selfRank} 名` : '实时榜单' }}
      </span>
      <button
        class="ghost-btn"
        :disabled="!loggedIn"
        @click="emit('refresh')"
      >
        刷新
      </button>
    </div>
    <table class="rank-table">
      <thead>
        <tr>
          <th>#</th>
          <th>棋手</th>
          <th>棋力</th>
        </tr>
      </thead>
      <tbody>
        <tr v-if="!entries.length">
          <td colspan="3" class="empty-cell">暂无数据</td>
        </tr>
        <tr
          v-for="entry in entries"
          :key="entry.uid"
          :class="{ self: entry.uid === myUid }"
        >
          <td>{{ entry.rank }}</td>
          <td>{{ entry.nickname }}</td>
          <td><strong>{{ entry.elo }}</strong></td>
        </tr>
      </tbody>
    </table>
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

.rank-table {
  width: 100%;
  border-collapse: collapse;
  font-size: 12px;
}

.rank-table th,
.rank-table td {
  padding: 7px 6px;
  text-align: left;
  border-bottom: 1px solid var(--border-subtle);
}

.rank-table th {
  color: var(--text-muted);
  font-weight: 500;
}

.rank-table tr.self {
  background: var(--bg-hover);
}

.empty-cell {
  text-align: center;
  color: var(--text-muted);
  padding: 18px 0;
  font-size: 12px;
}
</style>
