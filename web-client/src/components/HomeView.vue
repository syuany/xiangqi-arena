<script setup lang="ts">
defineProps<{
  isPreloadingAssets: boolean;
}>();

const emit = defineEmits<{
  (e: 'enter-xiangqi'): void;
  (e: 'enter-jieqi'): void;
  (e: 'enter-banqi'): void;
  (e: 'quick-pve'): void;
  (e: 'backdrop-click'): void;
}>();
</script>

<template>
  <section class="home-stage" @click.self="emit('backdrop-click')">
    <div class="home-aurora-ribs" aria-hidden="true" />
    <div class="home-flagship">
      <div class="home-center-hero">
        <h1 class="home-flagship-title">Xiangqi Arena</h1>
        <p class="home-flagship-slogan">多棋类在线对弈平台</p>

        <div class="home-modes-grid">
          <!-- 象棋（敬请期待） -->
          <button
            type="button"
            class="home-mode-card is-soon"
            @click="emit('enter-xiangqi')"
          >
            <div class="home-mode-head">
              <span class="home-mode-name">象棋</span>
              <span class="home-mode-badge soon">敬请期待</span>
            </div>
            <p class="home-mode-desc">经典楚河汉界，明子对弈</p>
            <span class="home-mode-action">即将上线</span>
          </button>

          <!-- 揭棋 -->
          <button
            type="button"
            class="home-mode-card is-active"
            @click="emit('enter-jieqi')"
          >
            <div class="home-mode-head">
              <span class="home-mode-name">揭棋</span>
            </div>
            <span class="home-mode-action primary">进入揭棋 ›</span>
          </button>

          <!-- 翻翻棋（敬请期待） -->
          <button
            type="button"
            class="home-mode-card is-soon"
            @click="emit('enter-banqi')"
          >
            <div class="home-mode-head">
              <span class="home-mode-name">翻翻棋</span>
              <span class="home-mode-badge soon">敬请期待</span>
            </div>
            <p class="home-mode-desc">半盘翻子，轻快节奏对局</p>
            <span class="home-mode-action">即将上线</span>
          </button>
        </div>

        <div class="home-sub-meta">
          <button
            class="home-quick-link"
            type="button"
            :disabled="isPreloadingAssets"
            @click="emit('quick-pve')"
          >
            快速揭棋人机对弈 ›
          </button>
        </div>
      </div>

      <footer class="home-bottom-strip">
        <div class="home-pillars">
          <span class="home-pillar">人机切磋</span>
          <span class="home-pillar-sep">·</span>
          <span class="home-pillar">实时匹配</span>
          <span class="home-pillar-sep">·</span>
          <span class="home-pillar">好友约战</span>
          <span class="home-pillar-sep">·</span>
          <span class="home-pillar">复盘分析</span>
        </div>
        <div class="home-footnote">传统棋艺 · 在线对弈</div>
      </footer>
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

/* Flagship minimalist homepage (inspired by ref/5.png & ref/6.png) */
.home-stage {
  flex: 1;
  display: flex;
  align-items: stretch;
  justify-content: center;
  padding: 28px 64px 28px 28px;
  position: relative;
  overflow: hidden;
  background:
    radial-gradient(960px 540px at 22% 24%, rgba(58, 108, 128, 0.28), transparent 68%),
    radial-gradient(820px 520px at 78% 28%, rgba(84, 72, 134, 0.24), transparent 66%),
    radial-gradient(900px 460px at 52% 92%, rgba(196, 150, 96, 0.18), transparent 70%),
    linear-gradient(180deg, #10141c 0%, #151924 52%, #19181e 100%);
}

/* Soft vertical fluted glass light-pillars (ref/5.png aesthetic) */
.home-aurora-ribs {
  position: absolute;
  inset: 0;
  pointer-events: none;
  background-image: repeating-linear-gradient(
    90deg,
    rgba(255, 255, 255, 0.045) 0px,
    rgba(255, 255, 255, 0.01) 18px,
    rgba(0, 0, 0, 0.06) 34px,
    rgba(255, 255, 255, 0.03) 48px
  );
  mask-image: linear-gradient(180deg, rgba(0, 0, 0, 0.82) 0%, rgba(0, 0, 0, 0.95) 60%, rgba(0, 0, 0, 0.5) 100%);
}

.home-flagship {
  position: relative;
  z-index: 1;
  width: min(860px, 100%);
  min-height: calc(100vh - 108px);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: space-between;
  text-align: center;
  padding: 24px 0 8px 0;
}

.home-center-hero {
  margin: auto 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 18px;
}

.home-flagship-title {
  margin: 0;
  font-size: clamp(44px, 6.8vw, 72px);
  font-weight: 500;
  letter-spacing: 0.14em;
  line-height: 1.1;
  color: var(--text-primary);
  text-shadow: 0 6px 32px rgba(0, 0, 0, 0.28);
}

.home-flagship-slogan {
  margin: 0 0 10px 0;
  font-size: clamp(15px, 2vw, 20px);
  font-weight: 400;
  letter-spacing: 0.24em;
  color: var(--text-secondary);
}

.home-modes-grid {
  width: min(760px, 100%);
  margin-top: 10px;
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
}

.home-mode-card {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  padding: 20px 18px;
  border-radius: 14px;
  border: 1px solid var(--border-subtle);
  background: rgba(255, 255, 255, 0.045);
  backdrop-filter: blur(10px);
  color: var(--text-primary);
  text-align: left;
  cursor: pointer;
  transition:
    transform 0.2s cubic-bezier(0.22, 1, 0.36, 1),
    border-color 0.18s ease,
    background-color 0.18s ease,
    box-shadow 0.2s ease;
}

.home-mode-card.is-active {
  border-color: rgba(255, 255, 255, 0.34);
  background: rgba(255, 255, 255, 0.09);
  box-shadow: 0 14px 34px rgba(0, 0, 0, 0.24);
}

.home-mode-card.is-active:hover {
  transform: translateY(-3px);
  border-color: rgba(255, 255, 255, 0.58);
}

.home-mode-card.is-soon {
  opacity: 0.76;
}

.home-mode-card.is-soon:hover {
  opacity: 0.92;
  transform: translateY(-1px);
  border-color: var(--border-strong);
}

.home-mode-head {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.home-mode-name {
  font-family: 'XiangqiNotoSerif', 'Songti SC', 'SimSun', serif;
  font-size: 20px;
  font-weight: 600;
  letter-spacing: 0.06em;
  color: var(--text-primary);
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

.home-mode-desc {
  margin: 0;
  font-size: 13px;
  line-height: 1.5;
  color: var(--text-secondary);
}

.home-mode-action {
  margin-top: auto;
  padding-top: 4px;
  font-size: 12.5px;
  font-weight: 500;
  color: var(--text-muted);
}

.home-mode-action.primary {
  color: var(--text-primary);
}

.home-sub-meta {
  margin-top: 4px;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 12.5px;
  letter-spacing: 0.06em;
  color: var(--text-muted);
}

.home-quick-link {
  border: none;
  background: transparent;
  padding: 2px 4px;
  color: var(--text-secondary);
  font-size: 12.5px;
  letter-spacing: 0.04em;
  cursor: pointer;
  transition: color 0.15s ease;
}

.home-quick-link:hover:not(:disabled) {
  color: var(--text-primary);
}

.home-quick-link:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.home-bottom-strip {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  padding-top: 20px;
}

.home-pillars {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  justify-content: center;
  gap: 10px;
  padding: 7px 18px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.05);
  border: 1px solid var(--border-subtle);
  backdrop-filter: blur(8px);
  font-size: 12px;
  letter-spacing: 0.08em;
  color: var(--text-secondary);
}

.home-pillar-sep {
  opacity: 0.35;
}

.home-footnote {
  font-size: 11px;
  letter-spacing: 0.08em;
  color: var(--text-muted);
  opacity: 0.85;
}

@media (max-width: 780px) {
  .home-stage {
    padding: 20px 16px 84px 16px;
  }
  .home-modes-grid {
    grid-template-columns: 1fr;
    gap: 10px;
  }
}
</style>
