<script setup lang="ts">
defineProps<{
  mode: 'xiangqi' | 'banqi';
}>();

const emit = defineEmits<{
  (e: 'enter-jieqi'): void;
  (e: 'go-home'): void;
  (e: 'backdrop-click'): void;
}>();
</script>

<template>
  <section class="jieqi-lobby-stage" @click.self="emit('backdrop-click')">
    <div class="coming-soon-lobby">
      <span class="coming-soon-pill">敬请期待</span>
      <h1 class="jieqi-lobby-title">
        {{ mode === 'xiangqi' ? '中国象棋' : '翻翻棋' }}
      </h1>
      <p class="coming-soon-desc">
        {{
          mode === 'xiangqi'
            ? '传统明子象棋玩法正在打磨中，将支持在线排位、人机对弈与复盘分析。'
            : '轻快翻翻棋玩法正在开发中，敬请期待后续版本开放。'
        }}
      </p>
      <div class="coming-soon-actions">
        <button
          class="jieqi-card-cta primary"
          type="button"
          @click="emit('enter-jieqi')"
        >
          前往揭棋大厅
        </button>
        <button
          class="jieqi-card-cta"
          type="button"
          @click="emit('go-home')"
        >
          返回首页
        </button>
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

.jieqi-lobby-stage {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 36px 80px 56px 28px;
}

.jieqi-lobby-title {
  margin: 0;
  font-family: 'XiangqiNotoSerif', 'Songti SC', 'SimSun', serif;
  font-size: 28px;
  font-weight: 600;
  letter-spacing: 0.1em;
  color: var(--text-primary);
}

.coming-soon-lobby {
  width: min(460px, 100%);
  padding: 36px 28px;
  border-radius: 16px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  text-align: center;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 14px;
}

.coming-soon-pill {
  font-size: 11px;
  letter-spacing: 0.1em;
  padding: 3px 12px;
  border-radius: 999px;
  background: var(--bg-hover);
  border: 1px solid var(--border-subtle);
  color: var(--text-secondary);
}

.coming-soon-desc {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.65;
  color: var(--text-secondary);
}

.coming-soon-actions {
  margin-top: 8px;
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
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

.coming-soon-actions .jieqi-card-cta {
  width: auto;
  min-width: 124px;
  padding: 0 20px;
}

@media (max-width: 780px) {
  .jieqi-lobby-stage {
    padding: 20px 14px 86px 14px;
    align-items: flex-start;
  }
}
</style>
