<script setup lang="ts">
defineProps<{
  visible: boolean;
  failed: boolean;
  percent: number;
}>();

const emit = defineEmits<{
  (e: 'retry'): void;
  (e: 'dismiss'): void;
}>();
</script>

<template>
  <!-- Full-screen ultra-minimalist frosted-glass asset preloader overlay -->
  <Transition name="preload-fade">
    <div
      v-if="visible"
      class="preload-overlay"
      role="status"
      aria-live="polite"
    >
      <div class="preload-minimal">
        <template v-if="failed">
          <div class="preload-error-text">部分资源加载失败，请检查网络后重试</div>
          <div class="preload-actions">
            <button
              type="button"
              class="preload-btn primary"
              @click="emit('retry')"
            >
              重试
            </button>
            <button
              type="button"
              class="preload-btn"
              @click="emit('dismiss')"
            >
              返回大厅
            </button>
          </div>
        </template>
        <template v-else>
          <div class="preload-label">加载中...</div>
          <div class="preload-track">
            <div
              class="preload-fill"
              :style="{ width: `${percent}%` }"
            />
          </div>
          <div class="preload-percent">{{ percent }}%</div>
        </template>
      </div>
    </div>
  </Transition>
</template>

<style scoped>
/* Full-screen ultra-minimalist frosted-glass asset preloader overlay */
.preload-overlay {
  position: fixed;
  inset: 0;
  z-index: 90;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  background: rgba(12, 13, 16, 0.54);
  backdrop-filter: blur(18px);
  -webkit-backdrop-filter: blur(18px);
}

.preload-minimal {
  width: min(260px, 78vw);
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
}

.preload-label {
  font-size: 13px;
  font-weight: 500;
  letter-spacing: 0.08em;
  color: var(--text-primary);
  text-align: center;
  opacity: 0.9;
}

.preload-track {
  width: 100%;
  height: 3px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.14);
  overflow: hidden;
}

.preload-fill {
  height: 100%;
  border-radius: 999px;
  background: #ffffff;
  transition: width 0.16s ease-out;
}

.preload-error-text {
  font-size: 13.5px;
  font-weight: 500;
  line-height: 1.5;
  color: var(--text-primary);
  text-align: center;
}

.preload-actions {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  margin-top: 4px;
}

.preload-btn {
  min-width: 88px;
  height: 36px;
  padding: 0 16px;
  border-radius: 8px;
  border: 1px solid var(--border-strong);
  background: var(--bg-surface);
  color: var(--text-primary);
  font-family: 'XiangqiZhuokai', 'STKaiti', 'KaiTi', 'Kaiti SC', serif;
  font-size: 16px;
  font-weight: 500;
  letter-spacing: 0.12em;
  text-indent: 0.12em;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, opacity 0.15s ease;
}

.preload-btn:hover {
  background: var(--bg-hover);
}

.preload-btn.primary {
  background: var(--solid-bg);
  border-color: var(--solid-bg);
  color: var(--solid-text);
}

.preload-btn.primary:hover {
  opacity: 0.9;
}

.preload-percent {
  font-size: 13px;
  font-weight: 500;
  letter-spacing: 0.08em;
  color: var(--text-primary);
  font-variant-numeric: tabular-nums;
  opacity: 0.88;
}

.preload-fade-enter-active,
.preload-fade-leave-active {
  transition: opacity 0.24s ease;
}

.preload-fade-enter-from,
.preload-fade-leave-to {
  opacity: 0;
}
</style>
