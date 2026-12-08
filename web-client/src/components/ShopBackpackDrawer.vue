<script setup lang="ts">
import { computed, ref } from 'vue';
import { getSkinPreviewImageUrl } from '../game/boardRenderer';
import {
  SkinCategory,
  type SkinCategoryValue,
  type SkinItem,
} from '../game/types';
import ShopItemPreviewModal from './ShopItemPreviewModal.vue';

const props = defineProps<{
  mode: 'shop' | 'backpack';
  loggedIn: boolean;
  myPoints: number;
  isUsingItem: boolean;
  shopCategory: SkinCategoryValue;
  backpackCategory: SkinCategoryValue;
  visibleShopItems: readonly SkinItem[];
  visibleBackpackItems: readonly SkinItem[];
  equippedBoardSkinId: number;
  equippedPieceSkinId: number;
}>();

const emit = defineEmits<{
  (e: 'refresh'): void;
  (e: 'update:shopCategory', category: SkinCategoryValue): void;
  (e: 'update:backpackCategory', category: SkinCategoryValue): void;
  (e: 'buy-skin', skinId: number): void;
  (e: 'equip-skin', skinId: number): void;
  (e: 'use-item', skinId: number): void;
}>();

const previewSkinId = ref<number | null>(null);

const activeList = computed<readonly SkinItem[]>(() =>
  props.mode === 'shop' ? props.visibleShopItems : props.visibleBackpackItems,
);

const previewItem = computed<SkinItem | null>(() => {
  if (previewSkinId.value === null) return null;
  return (
    activeList.value.find((entry) => entry.skin_id === previewSkinId.value) ??
    null
  );
});

const previewSameCategoryItems = computed<readonly SkinItem[]>(() => {
  if (!previewItem.value) return [];
  const cat = previewItem.value.category;
  return activeList.value.filter((entry) => entry.category === cat);
});

function openPreview(item: SkinItem): void {
  previewSkinId.value = item.skin_id;
}

function closePreview(): void {
  previewSkinId.value = null;
}

function cyclePreview(delta: -1 | 1): void {
  const list = previewSameCategoryItems.value;
  if (list.length <= 1 || previewSkinId.value === null) return;
  const idx = list.findIndex((entry) => entry.skin_id === previewSkinId.value);
  if (idx < 0) return;
  const nextIdx = (idx + delta + list.length) % list.length;
  const next = list[nextIdx];
  if (next) {
    previewSkinId.value = next.skin_id;
  }
}
</script>

<template>
  <!-- Shop drawer -->
  <div v-if="mode === 'shop'" class="drawer-body">
    <div class="drawer-toolbar">
      <span class="muted-text">积分：<strong>{{ myPoints }}</strong></span>
      <button class="ghost-btn" :disabled="!loggedIn" @click="emit('refresh')">
        刷新
      </button>
    </div>

    <div class="segmented">
      <button
        class="seg-btn"
        :class="{ active: shopCategory === SkinCategory.UNSPECIFIED }"
        @click="emit('update:shopCategory', SkinCategory.UNSPECIFIED)"
      >
        全部
      </button>
      <button
        class="seg-btn"
        :class="{ active: shopCategory === SkinCategory.PIECE }"
        @click="emit('update:shopCategory', SkinCategory.PIECE)"
      >
        棋子
      </button>
      <button
        class="seg-btn"
        :class="{ active: shopCategory === SkinCategory.BOARD }"
        @click="emit('update:shopCategory', SkinCategory.BOARD)"
      >
        棋盘
      </button>
      <button
        class="seg-btn"
        :class="{ active: shopCategory === SkinCategory.ITEM }"
        @click="emit('update:shopCategory', SkinCategory.ITEM)"
      >
        道具
      </button>
    </div>

    <div v-if="visibleShopItems.length === 0" class="drawer-empty-state">
      空
    </div>

    <div v-else class="shop-list">
      <div
        v-for="item in visibleShopItems"
        :key="item.skin_id"
        class="shop-row"
      >
        <button
          type="button"
          class="shop-thumb-btn"
          :class="{ round: item.category === SkinCategory.PIECE }"
          :title="`预览 ${item.name}`"
          :aria-label="`预览 ${item.name}`"
          @click="openPreview(item)"
        >
          <div
            v-if="item.category === SkinCategory.ITEM"
            class="shop-thumb item-thumb"
            aria-hidden="true"
          >
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.6"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <rect x="3" y="5" width="18" height="14" rx="2.5" />
              <path d="M7 10h6" />
              <path d="M7 14h4" />
              <path d="M15.5 13.5l2-2 1.5 1.5-2 2-2 .5.5-2z" />
            </svg>
          </div>
          <img
            v-else
            :src="getSkinPreviewImageUrl(item.skin_id)"
            :alt="item.name"
            class="shop-thumb"
            :class="{ round: item.category === SkinCategory.PIECE }"
          />
        </button>
        <div class="shop-info">
          <div class="shop-name-row">
            <span class="shop-name">{{ item.name }}</span>
          </div>
          <div class="shop-price">
            {{ item.price_points === 0 ? '免费' : `${item.price_points} 积分` }}
          </div>
          <div v-if="item.description" class="shop-desc">
            {{ item.description }}
          </div>
        </div>
        <div class="shop-action">
          <span
            v-if="!item.consumable && item.owned"
            class="owned-status-text"
          >
            已拥有
          </span>
          <button
            v-else
            class="solid-btn compact"
            :disabled="myPoints < item.price_points"
            @click="emit('buy-skin', item.skin_id)"
          >
            兑换
          </button>
        </div>
      </div>
    </div>
  </div>

  <!-- Backpack drawer -->
  <div v-else class="drawer-body">
    <div class="drawer-toolbar">
      <span class="muted-text">
        已拥有：<strong>{{ visibleBackpackItems.length }}</strong>
      </span>
      <button class="ghost-btn" :disabled="!loggedIn" @click="emit('refresh')">
        刷新
      </button>
    </div>

    <div class="segmented">
      <button
        class="seg-btn"
        :class="{ active: backpackCategory === SkinCategory.PIECE }"
        @click="emit('update:backpackCategory', SkinCategory.PIECE)"
      >
        棋子
      </button>
      <button
        class="seg-btn"
        :class="{ active: backpackCategory === SkinCategory.BOARD }"
        @click="emit('update:backpackCategory', SkinCategory.BOARD)"
      >
        棋盘
      </button>
      <button
        class="seg-btn"
        :class="{ active: backpackCategory === SkinCategory.ITEM }"
        @click="emit('update:backpackCategory', SkinCategory.ITEM)"
      >
        道具
      </button>
    </div>

    <div v-if="visibleBackpackItems.length === 0" class="drawer-empty-state">
      空
    </div>

    <div v-else class="shop-list">
      <div
        v-for="item in visibleBackpackItems"
        :key="item.skin_id"
        class="shop-row"
        :class="{ equipped: !item.consumable && item.equipped }"
      >
        <button
          type="button"
          class="shop-thumb-btn"
          :class="{ round: item.category === SkinCategory.PIECE }"
          :title="`预览 ${item.name}`"
          :aria-label="`预览 ${item.name}`"
          @click="openPreview(item)"
        >
          <div
            v-if="item.category === SkinCategory.ITEM"
            class="shop-thumb item-thumb"
            aria-hidden="true"
          >
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.6"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <rect x="3" y="5" width="18" height="14" rx="2.5" />
              <path d="M7 10h6" />
              <path d="M7 14h4" />
              <path d="M15.5 13.5l2-2 1.5 1.5-2 2-2 .5.5-2z" />
            </svg>
          </div>
          <img
            v-else
            :src="getSkinPreviewImageUrl(item.skin_id)"
            :alt="item.name"
            class="shop-thumb"
            :class="{ round: item.category === SkinCategory.PIECE }"
          />
        </button>
        <div class="shop-info">
          <div class="shop-name-row">
            <span class="shop-name">{{ item.name }}</span>
            <span v-if="item.consumable" class="shop-owned-badge">
              ×{{ item.owned_count }}
            </span>
          </div>
          <div v-if="item.description" class="shop-desc">
            {{ item.description }}
          </div>
        </div>
        <div class="shop-action">
          <button
            v-if="item.consumable"
            class="ghost-btn"
            :disabled="isUsingItem"
            @click="emit('use-item', item.skin_id)"
          >
            使用
          </button>
          <span v-else-if="item.equipped" class="equipped-text">使用中</span>
          <button
            v-else
            class="ghost-btn"
            @click="emit('equip-skin', item.skin_id)"
          >
            使用
          </button>
        </div>
      </div>
    </div>
  </div>

  <ShopItemPreviewModal
    :item="previewItem"
    :mode="mode"
    :my-points="myPoints"
    :is-using-item="isUsingItem"
    :equipped-board-skin-id="equippedBoardSkinId"
    :equipped-piece-skin-id="equippedPieceSkinId"
    :can-cycle="previewSameCategoryItems.length > 1"
    @close="closePreview"
    @prev="cyclePreview(-1)"
    @next="cyclePreview(1)"
    @buy-skin="emit('buy-skin', $event)"
    @equip-skin="emit('equip-skin', $event)"
    @use-item="emit('use-item', $event)"
  />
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

.drawer-empty-state {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 180px;
  font-size: 14px;
  color: var(--text-muted);
  letter-spacing: 0.08em;
  user-select: none;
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

.solid-btn.compact {
  height: 30px;
  padding: 0 12px;
  font-family: 'XiangqiZhuokai', 'STKaiti', 'KaiTi', 'Kaiti SC', serif;
  font-size: 15px;
  letter-spacing: 0.1em;
  text-indent: 0.1em;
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

.segmented {
  display: flex;
  gap: 4px;
  padding: 3px;
  border-radius: 7px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
}

.seg-btn {
  flex: 1;
  height: 26px;
  border: none;
  border-radius: 5px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  cursor: pointer;
}

.seg-btn.active {
  background: var(--bg-active);
  color: var(--text-primary);
  font-weight: 500;
}

.seg-btn:disabled {
  opacity: 0.35;
  cursor: not-allowed;
}

.shop-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.shop-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 10px;
  border-radius: 8px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
}

.shop-row.equipped {
  border-color: var(--border-strong);
}

.shop-thumb-btn {
  padding: 0;
  margin: 0;
  border: none;
  background: transparent;
  border-radius: 6px;
  cursor: pointer;
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  position: relative;
  overflow: hidden;
  transition: transform 0.16s ease, box-shadow 0.16s ease;
}

.shop-thumb-btn.round {
  border-radius: 50%;
}

.shop-thumb-btn:hover {
  transform: scale(1.07);
  box-shadow: 0 0 0 1.5px rgba(255, 255, 255, 0.28);
}

.shop-thumb {
  width: 40px;
  height: 44px;
  object-fit: cover;
  border-radius: 4px;
  display: block;
  flex-shrink: 0;
}

.shop-thumb.round {
  width: 40px;
  height: 40px;
  object-fit: contain;
  border-radius: 50%;
}

.shop-thumb.item-thumb {
  width: 40px;
  height: 40px;
  border-radius: 8px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: var(--bg-hover);
  border: 1px solid var(--border-subtle);
  color: var(--text-primary);
}

.shop-thumb.item-thumb svg {
  width: 22px;
  height: 22px;
}

.shop-info {
  flex: 1;
  min-width: 0;
}

.shop-name-row {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.shop-name {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-primary);
}

.shop-owned-badge {
  display: inline-flex;
  align-items: center;
  padding: 1px 6px;
  border-radius: 999px;
  font-size: 10.5px;
  font-weight: 500;
  color: var(--text-secondary);
  background: var(--bg-hover);
  border: 1px solid var(--border-subtle);
  white-space: nowrap;
}

.shop-price {
  font-size: 11px;
  color: var(--text-muted);
  margin-top: 2px;
}

.shop-desc {
  font-size: 11px;
  line-height: 1.4;
  color: var(--text-muted);
  margin-top: 2px;
}

.shop-action {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  flex-shrink: 0;
  width: 72px;
}

.shop-action .ghost-btn,
.shop-action .solid-btn.compact,
.shop-action .equipped-text,
.shop-action .owned-status-text {
  width: 72px;
  height: 28px;
  padding: 0;
  box-sizing: border-box;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  text-align: center;
}

.shop-action .ghost-btn {
  font-family: 'XiangqiZhuokai', 'STKaiti', 'KaiTi', 'Kaiti SC', serif;
  font-size: 14.5px;
  letter-spacing: 0.1em;
  text-indent: 0.1em;
}

.equipped-text {
  font-size: 12px;
  color: var(--text-secondary);
  white-space: nowrap;
}

.owned-status-text {
  font-size: 12px;
  color: var(--text-muted);
  white-space: nowrap;
  user-select: none;
}
</style>
