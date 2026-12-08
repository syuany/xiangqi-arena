<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue';
import {
  getBoardAssetUrl,
  getPieceAssetUrl,
} from '../game/boardRenderer';
import {
  DEFAULT_BOARD_SKIN_ID,
  DEFAULT_PIECE_SKIN_ID,
  PieceType,
  type PieceTypeValue,
  Side,
  type SideValue,
  SkinCategory,
  type SkinItem,
} from '../game/types';

interface InitialBoardPiece {
  readonly id: string;
  readonly side: SideValue;
  readonly pieceType: PieceTypeValue;
  readonly row: number;
  readonly col: number;
}

// Exact grid intersection coordinates matching boardRenderer.ts (540x600 with 48px padding).
const BOARD_BASE_W = 540;
const BOARD_BASE_H = 600;
const BOARD_PAD = 48;
const CELL_STEP_X = (BOARD_BASE_W - BOARD_PAD * 2) / 8;
const CELL_STEP_Y = (BOARD_BASE_H - BOARD_PAD * 2) / 9;

function colToLeftPct(col: number): number {
  return ((BOARD_PAD + col * CELL_STEP_X) / BOARD_BASE_W) * 100;
}

function rowToTopPct(row: number): number {
  return ((BOARD_PAD + row * CELL_STEP_Y) / BOARD_BASE_H) * 100;
}

const BACK_RANK_TYPES: readonly PieceTypeValue[] = [
  PieceType.CHARIOT,
  PieceType.HORSE,
  PieceType.ELEPHANT,
  PieceType.ADVISOR,
  PieceType.GENERAL,
  PieceType.ADVISOR,
  PieceType.ELEPHANT,
  PieceType.HORSE,
  PieceType.CHARIOT,
];

const SOLDIER_COLS: readonly number[] = [0, 2, 4, 6, 8];
const CANNON_COLS: readonly number[] = [1, 7];

function buildInitialPieces(): InitialBoardPiece[] {
  const list: InitialBoardPiece[] = [];
  BACK_RANK_TYPES.forEach((pieceType, col) => {
    list.push({ id: `b-0-${col}`, side: Side.BLACK, pieceType, row: 0, col });
    list.push({ id: `r-9-${col}`, side: Side.RED, pieceType, row: 9, col });
  });
  CANNON_COLS.forEach((col) => {
    list.push({ id: `b-2-${col}`, side: Side.BLACK, pieceType: PieceType.CANNON, row: 2, col });
    list.push({ id: `r-7-${col}`, side: Side.RED, pieceType: PieceType.CANNON, row: 7, col });
  });
  SOLDIER_COLS.forEach((col) => {
    list.push({ id: `b-3-${col}`, side: Side.BLACK, pieceType: PieceType.SOLDIER, row: 3, col });
    list.push({ id: `r-6-${col}`, side: Side.RED, pieceType: PieceType.SOLDIER, row: 6, col });
  });
  return list;
}

const INITIAL_BOARD_PIECES: readonly InitialBoardPiece[] = buildInitialPieces();

const props = defineProps<{
  item: SkinItem | null;
  mode: 'shop' | 'backpack';
  myPoints: number;
  isUsingItem: boolean;
  equippedBoardSkinId: number;
  equippedPieceSkinId: number;
  canCycle: boolean;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'prev'): void;
  (e: 'next'): void;
  (e: 'buy-skin', skinId: number): void;
  (e: 'equip-skin', skinId: number): void;
  (e: 'use-item', skinId: number): void;
}>();

// Piece preview mode: 'revealed' = standard Xiangqi initial setup, 'hidden' = Jieqi initial setup.
const pieceDisplayMode = ref<'revealed' | 'hidden'>('revealed');

const isBoardOrPiece = computed(
  () =>
    props.item !== null &&
    (props.item.category === SkinCategory.BOARD ||
      props.item.category === SkinCategory.PIECE),
);

const isPiecePreview = computed(
  () => props.item !== null && props.item.category === SkinCategory.PIECE,
);

const categoryLabel = computed(() => {
  if (!props.item) return '';
  if (props.item.category === SkinCategory.BOARD) return '棋盘皮肤';
  if (props.item.category === SkinCategory.PIECE) return '棋子皮肤';
  return '道具';
});

const effectiveBoardSkinId = computed(() => {
  if (!props.item) return DEFAULT_BOARD_SKIN_ID;
  if (props.item.category === SkinCategory.BOARD) {
    return props.item.skin_id;
  }
  return props.equippedBoardSkinId || DEFAULT_BOARD_SKIN_ID;
});

const effectivePieceSkinId = computed(() => {
  if (!props.item) return DEFAULT_PIECE_SKIN_ID;
  if (props.item.category === SkinCategory.PIECE) {
    return props.item.skin_id;
  }
  return props.equippedPieceSkinId || DEFAULT_PIECE_SKIN_ID;
});

const boardPreviewUrl = computed(() =>
  getBoardAssetUrl(effectiveBoardSkinId.value),
);

function getPieceSpriteUrl(piece: InitialBoardPiece): string {
  const showHidden =
    isPiecePreview.value &&
    pieceDisplayMode.value === 'hidden' &&
    piece.pieceType !== PieceType.GENERAL;
  return getPieceAssetUrl(
    effectivePieceSkinId.value,
    piece.side,
    showHidden ? PieceType.HIDDEN : piece.pieceType,
    showHidden,
  );
}

function togglePieceDisplayMode(): void {
  pieceDisplayMode.value =
    pieceDisplayMode.value === 'revealed' ? 'hidden' : 'revealed';
}

function handleKeydown(ev: KeyboardEvent): void {
  if (!props.item) return;
  if (ev.key === 'Escape') {
    emit('close');
  } else if (ev.key === 'ArrowLeft' && props.canCycle) {
    ev.preventDefault();
    emit('prev');
  } else if (ev.key === 'ArrowRight' && props.canCycle) {
    ev.preventDefault();
    emit('next');
  }
}

watch(
  () => props.item !== null,
  (open, wasOpen) => {
    if (open) {
      if (!wasOpen) {
        pieceDisplayMode.value = 'revealed';
      }
      window.addEventListener('keydown', handleKeydown);
    } else {
      window.removeEventListener('keydown', handleKeydown);
    }
  },
  { immediate: true },
);

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleKeydown);
});
</script>

<template>
  <Teleport to="body">
    <Transition name="preview-fade">
      <div
        v-if="item"
        class="skin-preview-backdrop"
        role="dialog"
        aria-modal="true"
        :aria-label="`${item.name} 预览`"
        @click.self="emit('close')"
      >
        <div class="skin-preview-dialog">
          <header class="skin-preview-header">
            <div class="skin-preview-heading">
              <h3 class="skin-preview-title">{{ item.name }}</h3>
              <span class="skin-preview-tag">{{ categoryLabel }}</span>
            </div>

            <div class="skin-preview-header-right">
              <button
                v-if="isPiecePreview"
                type="button"
                class="piece-mode-toggle"
                :title="
                  pieceDisplayMode === 'revealed'
                    ? '当前：象棋初始明子，点击切换揭棋初始暗子'
                    : '当前：揭棋初始暗子，点击切换象棋初始明子'
                "
                @click="togglePieceDisplayMode"
              >
                <span :class="{ active: pieceDisplayMode === 'revealed' }">明</span>
                <span class="piece-mode-sep">/</span>
                <span :class="{ active: pieceDisplayMode === 'hidden' }">暗</span>
              </button>

              <button
                class="skin-preview-close"
                type="button"
                aria-label="关闭预览"
                @click="emit('close')"
              >
                ×
              </button>
            </div>
          </header>

          <!-- Unified full 32-piece board stage for both board & piece skins -->
          <div
            v-if="isBoardOrPiece"
            class="skin-preview-stage board-stage"
          >
            <div class="board-preview-frame">
              <img
                :src="boardPreviewUrl"
                :alt="item.name"
                class="board-preview-img"
                draggable="false"
              />
              <img
                v-for="piece in INITIAL_BOARD_PIECES"
                :key="piece.id"
                :src="getPieceSpriteUrl(piece)"
                alt=""
                class="board-sample-piece"
                :style="{
                  left: `${colToLeftPct(piece.col)}%`,
                  top: `${rowToTopPct(piece.row)}%`,
                }"
                draggable="false"
              />
            </div>
          </div>

          <!-- Consumable / item preview -->
          <div v-else class="skin-preview-stage item-stage">
            <div class="item-preview-emblem" aria-hidden="true">
              <svg
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.5"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <rect x="3" y="5" width="18" height="14" rx="2.5" />
                <path d="M7 10h6" />
                <path d="M7 14h4" />
                <path d="M15.5 13.5l2-2 1.5 1.5-2 2-2 .5.5-2z" />
              </svg>
            </div>
            <p v-if="item.description" class="item-preview-desc">
              {{ item.description }}
            </p>
          </div>

          <footer class="skin-preview-footer">
            <div class="skin-preview-meta">
              <template v-if="mode === 'shop'">
                <span class="skin-preview-price">
                  {{ item.price_points === 0 ? '免费' : `${item.price_points} 积分` }}
                </span>
              </template>
              <template v-else-if="item.consumable">
                <span class="skin-preview-price">持有 ×{{ item.owned_count }}</span>
              </template>
              <span v-else class="skin-preview-price">已拥有</span>
            </div>

            <div v-if="canCycle" class="skin-preview-nav">
              <button
                type="button"
                class="skin-nav-tri-btn"
                title="上一个（←）"
                aria-label="上一个同品类物品"
                @click="emit('prev')"
              >
                <svg viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
                  <polygon points="11,2.5 3.5,8 11,13.5" />
                </svg>
              </button>
              <button
                type="button"
                class="skin-nav-tri-btn"
                title="下一个（→）"
                aria-label="下一个同品类物品"
                @click="emit('next')"
              >
                <svg viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
                  <polygon points="5,2.5 12.5,8 5,13.5" />
                </svg>
              </button>
            </div>

            <div class="skin-preview-actions">
              <template v-if="mode === 'shop'">
                <span
                  v-if="!item.consumable && item.owned"
                  class="skin-preview-status"
                >
                  已拥有
                </span>
                <button
                  v-else
                  type="button"
                  class="skin-preview-cta"
                  :disabled="myPoints < item.price_points"
                  @click="emit('buy-skin', item.skin_id)"
                >
                  兑换
                </button>
              </template>
              <template v-else>
                <button
                  v-if="item.consumable"
                  type="button"
                  class="skin-preview-cta"
                  :disabled="isUsingItem"
                  @click="emit('use-item', item.skin_id)"
                >
                  使用
                </button>
                <span v-else-if="item.equipped" class="skin-preview-status active">
                  使用中
                </span>
                <button
                  v-else
                  type="button"
                  class="skin-preview-cta"
                  @click="emit('equip-skin', item.skin_id)"
                >
                  使用
                </button>
              </template>
            </div>
          </footer>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.skin-preview-backdrop {
  position: fixed;
  inset: 0;
  z-index: 160;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 20px;
  background: rgba(8, 10, 14, 0.72);
  backdrop-filter: blur(12px);
  -webkit-backdrop-filter: blur(12px);
}

.skin-preview-dialog {
  width: min(460px, 94vw);
  max-height: 92vh;
  overflow-y: auto;
  border-radius: 16px;
  background: rgba(18, 20, 26, 0.96);
  border: 1px solid rgba(255, 255, 255, 0.12);
  box-shadow: 0 24px 60px rgba(0, 0, 0, 0.56);
  color: #f3f1ec;
  display: flex;
  flex-direction: column;
}

.skin-preview-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 14px 16px 12px;
  border-bottom: 1px solid rgba(255, 255, 255, 0.08);
}

.skin-preview-heading {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.skin-preview-title {
  margin: 0;
  font-size: 16px;
  font-weight: 600;
  letter-spacing: 0.04em;
  color: #f6f4ef;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.skin-preview-tag {
  font-size: 11px;
  padding: 2px 8px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.08);
  color: #b4b9c4;
  white-space: nowrap;
}

.skin-preview-header-right {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.piece-mode-toggle {
  height: 28px;
  padding: 0 11px;
  border-radius: 999px;
  border: 1px solid rgba(255, 255, 255, 0.16);
  background: rgba(255, 255, 255, 0.06);
  color: #8b909c;
  font-size: 12.5px;
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  cursor: pointer;
  transition: background-color 0.14s ease, border-color 0.14s ease;
}

.piece-mode-toggle:hover {
  background: rgba(255, 255, 255, 0.12);
  border-color: rgba(255, 255, 255, 0.28);
}

.piece-mode-toggle .active {
  color: #f6f4ef;
  font-weight: 600;
}

.piece-mode-sep {
  opacity: 0.45;
  font-size: 11px;
}

.skin-preview-close {
  width: 28px;
  height: 28px;
  border: none;
  border-radius: 7px;
  background: transparent;
  color: #9a9ea8;
  font-size: 20px;
  line-height: 1;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  transition: background-color 0.14s ease, color 0.14s ease;
}

.skin-preview-close:hover {
  background: rgba(255, 255, 255, 0.1);
  color: #ffffff;
}

.skin-preview-stage {
  padding: 16px;
}

.board-stage {
  display: flex;
  justify-content: center;
  background: rgba(10, 12, 16, 0.52);
}

.board-preview-frame {
  position: relative;
  width: min(336px, 82vw);
  aspect-ratio: 9 / 10;
  border-radius: 10px;
  overflow: hidden;
  box-shadow: 0 14px 36px rgba(0, 0, 0, 0.48);
}

.board-preview-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.board-sample-piece {
  position: absolute;
  width: 9.7%;
  aspect-ratio: 1 / 1;
  transform: translate(-50%, -50%);
  filter: drop-shadow(0 2px 3px rgba(0, 0, 0, 0.38));
  pointer-events: none;
}

.item-stage {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  padding: 28px 20px;
  background: rgba(10, 12, 16, 0.42);
}

.item-preview-emblem {
  width: 72px;
  height: 72px;
  border-radius: 16px;
  border: 1px solid rgba(255, 255, 255, 0.14);
  background: rgba(255, 255, 255, 0.06);
  display: flex;
  align-items: center;
  justify-content: center;
  color: #f3f1ec;
}

.item-preview-emblem svg {
  width: 36px;
  height: 36px;
}

.item-preview-desc {
  margin: 0;
  font-size: 13px;
  color: #b4b9c4;
  text-align: center;
  line-height: 1.5;
}

.skin-preview-footer {
  display: grid;
  grid-template-columns: 1fr auto 1fr;
  align-items: center;
  gap: 10px;
  padding: 13px 16px 15px;
  border-top: 1px solid rgba(255, 255, 255, 0.08);
}

.skin-preview-meta {
  min-width: 0;
  display: flex;
  align-items: center;
}

.skin-preview-price {
  font-size: 14px;
  font-weight: 600;
  color: #f3f1ec;
  white-space: nowrap;
}

.skin-preview-nav {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 14px;
}

.skin-nav-tri-btn {
  width: 32px;
  height: 32px;
  padding: 0;
  border-radius: 50%;
  border: 1px solid rgba(255, 255, 255, 0.14);
  background: rgba(255, 255, 255, 0.06);
  color: #e4e5e7;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  transition: background-color 0.14s ease, border-color 0.14s ease, transform 0.12s ease, color 0.14s ease;
}

.skin-nav-tri-btn:hover {
  background: rgba(255, 255, 255, 0.14);
  border-color: rgba(255, 255, 255, 0.28);
  color: #ffffff;
}

.skin-nav-tri-btn:active {
  transform: scale(0.92);
}

.skin-nav-tri-btn svg {
  width: 14px;
  height: 14px;
  display: block;
}

.skin-preview-actions {
  grid-column: 3;
  display: flex;
  justify-content: flex-end;
  flex-shrink: 0;
}

.skin-preview-cta {
  height: 34px;
  min-width: 80px;
  padding: 0 18px;
  border-radius: 999px;
  border: 1px solid rgba(255, 255, 255, 0.2);
  background: #f2efe9;
  color: #14161b;
  font-family: 'XiangqiZhuokai', 'STKaiti', 'KaiTi', 'Kaiti SC', serif;
  font-size: 16px;
  font-weight: 600;
  letter-spacing: 0.14em;
  text-indent: 0.14em;
  cursor: pointer;
  transition: opacity 0.14s ease, transform 0.12s ease;
}

.skin-preview-cta:hover:not(:disabled) {
  opacity: 0.92;
}

.skin-preview-cta:active:not(:disabled) {
  transform: scale(0.96);
}

.skin-preview-cta:disabled {
  opacity: 0.38;
  cursor: not-allowed;
}

.skin-preview-status {
  display: inline-block;
  font-size: 13px;
  font-weight: 500;
  color: #9a9ea8;
  padding: 0 8px;
}

.skin-preview-status.active {
  color: #e2c896;
}

.preview-fade-enter-active,
.preview-fade-leave-active {
  transition: opacity 0.16s ease;
}

.preview-fade-enter-from,
.preview-fade-leave-to {
  opacity: 0;
}
</style>
