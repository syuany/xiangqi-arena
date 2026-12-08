<script setup lang="ts">
import readyStampUrl from '../assets/stamps/ready-stamp.webp';

withDefaults(
  defineProps<{
    ariaLabel?: string;
  }>(),
  {
    ariaLabel: '已准备',
  },
);
</script>

<template>
  <div
    class="ready-stamp"
    :aria-label="ariaLabel"
    role="status"
  >
    <img
      class="ready-stamp-img"
      :src="readyStampUrl"
      alt=""
      width="148"
      height="47"
      decoding="async"
      draggable="false"
    />
  </div>
</template>

<style scoped>
.ready-stamp {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 148px;
  height: 47px;
  transform: rotate(-7.5deg);
  will-change: transform, opacity;
  user-select: none;
  pointer-events: none;
}

.ready-stamp-img {
  width: 100%;
  height: 100%;
  display: block;
  object-fit: contain;
}
</style>
