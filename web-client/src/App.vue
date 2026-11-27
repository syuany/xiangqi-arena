<script setup lang="ts">
import { onMounted, ref } from 'vue';
import { BoardRenderer } from './game/boardRenderer';

const canvasRef = ref<HTMLCanvasElement | null>(null);
const statusText = ref('等待连接 Gateway (ws://localhost:8080/ws)');

onMounted(() => {
  if (canvasRef.value) {
    const renderer = new BoardRenderer(canvasRef.value);
    renderer.drawEmptyBoard();
  }
});
</script>

<template>
  <main class="arena-shell">
    <header>
      <h1>Xiangqi Arena · 揭棋 / 象棋竞技平台</h1>
      <p>{{ statusText }}</p>
    </header>
    <section class="board-stage">
      <canvas ref="canvasRef" width="540" height="600" />
    </section>
  </main>
</template>

<style scoped>
.arena-shell {
  font-family: system-ui, -apple-system, sans-serif;
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 24px;
  gap: 16px;
}
.board-stage canvas {
  border: 2px solid #5c3a21;
  border-radius: 6px;
  background: #f4d39c;
}
</style>
