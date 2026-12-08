<script setup lang="ts">
import { useId } from 'vue';

withDefaults(
  defineProps<{
    label?: string;
    ariaLabel?: string;
  }>(),
  {
    label: '已准备',
    ariaLabel: undefined,
  },
);

const uid = useId();
const inkMaskId = `stamp-ink-mask-${uid}`;
const chalkMaskId = `stamp-chalk-mask-${uid}`;
const inkFilterId = `stamp-ink-filter-${uid}`;
const chalkFilterId = `stamp-chalk-filter-${uid}`;
const edgeFilterId = `stamp-edge-filter-${uid}`;
</script>

<template>
  <div
    class="ready-stamp"
    :aria-label="ariaLabel ?? label"
    role="status"
  >
    <svg
      class="ready-stamp-svg"
      viewBox="0 0 160 56"
      xmlns="http://www.w3.org/2000/svg"
      aria-hidden="true"
    >
      <defs>
        <!-- Procedural dry-ink grain mask: punches organic speckles & worn patches -->
        <filter :id="inkFilterId" x="-5%" y="-5%" width="110%" height="110%">
          <feTurbulence
            type="fractalNoise"
            baseFrequency="0.16 0.22"
            numOctaves="3"
            seed="11"
            result="rawNoise"
          />
          <feColorMatrix
            in="rawNoise"
            type="matrix"
            values="0 0 0 0 1
                    0 0 0 0 1
                    0 0 0 0 1
                    1.35 0 0 0 -0.18"
            result="alphaGrain"
          />
          <feComponentTransfer in="alphaGrain" result="clampedGrain">
            <feFuncA type="gamma" amplitude="1.15" exponent="0.85" offset="0.18" />
          </feComponentTransfer>
        </filter>

        <!-- Secondary softer chalky-white patina for faded / weathered cinnabar ink -->
        <filter :id="chalkFilterId" x="0%" y="0%" width="100%" height="100%">
          <feTurbulence
            type="fractalNoise"
            baseFrequency="0.09 0.14"
            numOctaves="3"
            seed="27"
            result="chalkNoise"
          />
          <feColorMatrix
            in="chalkNoise"
            type="matrix"
            values="0 0 0 0 1
                    0 0 0 0 1
                    0 0 0 0 1
                    1.2 0 0 0 -0.35"
          />
        </filter>

        <!-- Subtle physical stamp edge irregularity -->
        <filter :id="edgeFilterId" x="-4%" y="-6%" width="108%" height="112%">
          <feTurbulence
            type="turbulence"
            baseFrequency="0.08"
            numOctaves="2"
            seed="5"
            result="edgeNoise"
          />
          <feDisplacementMap
            in="SourceGraphic"
            in2="edgeNoise"
            scale="1.3"
            xChannelSelector="R"
            yChannelSelector="G"
          />
        </filter>

        <mask :id="inkMaskId" maskUnits="userSpaceOnUse" x="0" y="0" width="160" height="56">
          <rect x="0" y="0" width="160" height="56" fill="#ffffff" :filter="`url(#${inkFilterId})`" />
        </mask>

        <mask :id="chalkMaskId" maskUnits="userSpaceOnUse" x="0" y="0" width="160" height="56">
          <rect x="0" y="0" width="160" height="56" fill="#ffffff" :filter="`url(#${chalkFilterId})`" />
        </mask>
      </defs>

      <g :mask="`url(#${inkMaskId})`">
        <!-- Double rectangular cinnabar seal frame with subtle organic edge -->
        <g :filter="`url(#${edgeFilterId})`">
          <rect
            x="3"
            y="3"
            width="154"
            height="50"
            rx="3.5"
            fill="none"
            stroke="#d83c32"
            stroke-width="2.4"
          />
          <rect
            x="7.5"
            y="7.5"
            width="145"
            height="41"
            rx="1.8"
            fill="#d4382e"
          />
        </g>

        <!-- Chalky faded ink wash (发白做旧印泥层) -->
        <rect
          x="7.5"
          y="7.5"
          width="145"
          height="41"
          rx="1.8"
          fill="#fff5ea"
          fill-opacity="0.28"
          :mask="`url(#${chalkMaskId})`"
        />

        <!-- Full-bleed bold brush calligraphy knockout text -->
        <text
          x="80"
          y="29.5"
          class="ready-stamp-text"
          text-anchor="middle"
          dominant-baseline="central"
          textLength="126"
          lengthAdjust="spacing"
        >
          {{ label }}
        </text>
      </g>
    </svg>
  </div>
</template>

<style scoped>
.ready-stamp {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 146px;
  height: 51px;
  opacity: 0.84;
  transform: rotate(-7.5deg);
  user-select: none;
  pointer-events: none;
  filter: drop-shadow(0 2px 5px rgba(110, 20, 14, 0.2));
}

.ready-stamp-svg {
  width: 100%;
  height: 100%;
  display: block;
  overflow: visible;
}

.ready-stamp-text {
  fill: #fdf5eb;
  fill-opacity: 0.92;
  font-family: 'XiangqiMaShanZheng', 'XiangqiZhuokai', 'STKaiti', 'KaiTi', cursive, serif;
  font-size: 38px;
  font-weight: 400;
  letter-spacing: 0.04em;
}
</style>
