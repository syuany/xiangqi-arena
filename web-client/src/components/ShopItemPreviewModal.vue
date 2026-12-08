<script setup lang="ts">
import { computed, onBeforeUnmount, watch } from 'vue';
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

interface SampleBoardPiece {
  readonly id: string;
  readonly side: SideValue;
  readonly pieceType: PieceTypeValue;
  readonly isHidden: boolean;
  readonly leftPct: number;
  readonly topPct: number;
}

const PREVIEW_PIECE_TYPES: readonly {
  readonly type: PieceTypeValue;
  readonly hidden: boolean;
  readonly redLabel: string;
  readonly blackLabel: string;
}[] = [
  { type: PieceType.HIDDEN, hidden: true, redLabel: '红暗', blackLabel: '黑暗' },
  { type: PieceType.GENERAL, hidden: false, redLabel: '帅', blackLabel: '将' },
  { type: PieceType.ADVISOR, hidden: false, redLabel: '仕', blackLabel: '士' },
  { type: PieceType.ELEPHANT, hidden: false, redLabel: '相', blackLabel: '象' },
  { type: PieceType.HORSE, hidden: false, redLabel: '马', blackLabel: '马' },
  { type: PieceType.CHARIOT, hidden: false, redLabel: '车', blackLabel: '车' },
  { type: PieceType.CANNON, hidden: false, redLabel: '炮', blackLabel: '炮' },
  { type: PieceType.SOLDIER, hidden: false, redLabel: '兵', blackLabel: '卒' },
];

// Representative board-grid intersections so board previews show real piece contrast.
const BOARD_SAMPLE_PIECES: readonly SampleBoardPiece[] = [
  { id: 'b-gen', side: Side.BLACK, pieceType: PieceType.GENERAL, isHidden: false, leftPct: 50, topPct: 10 },
  { id: 'b-ch', side: Side.BLACK, pieceType: PieceType.CHARIOT, isHidden: false, leftPct: 19, topPct: 20 },
  { id: 'b-can', side: Side.BLACK, pieceType: PieceType.CANNON, isHidden: false, leftPct: 79, topPct: 29 },
  { id: 'b-hid', side: Side.BLACK, pieceType: PieceType.HIDDEN, isHidden: true, leftPct: 39, topPct: 38 },
  { id: 'r-hid', side: Side.RED, pieceType: PieceType.HIDDEN, isHidden: true, leftPct: 60, topPct: 62 },
  { id: 'r-can', side: Side.RED, pieceType: PieceType.CANNON, isHidden: false, leftPct: 21, topPct: 71 },
  { id: 'r-ch', side: Side.RED, pieceType: PieceType.CHARIOT, isHidden: false, leftPct: 81, topPct: 80 },
  { id: 'r-gen', side: Side.RED, pieceType: PieceType.GENERAL, isHidden: false, leftPct: 50, topPct: 90 },
];

const props = defineProps<{
  item: SkinItem | null;
  mode: 'shop' | 'backpack';
  myPoints: number;
  isUsingItem: boolean;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'buy-skin', skinId: number): void;
  (e: 'equip-skin', skinId: number): void;
  (e: 'use-item', skinId: number): void;
}>();

const categoryLabel = computed(() => {
  if (!props.item) return '';
  if (props.item.category === SkinCategory.BOARD) return '棋盘皮肤';
  if (props.item.category === SkinCategory.PIECE) return '棋子皮肤';
  return '道具';
});

const boardPreviewUrl = computed(() => {
  if (!props.item) return '';
  const boardId =
    props.item.category === SkinCategory.BOARD
      ? props.item.skin_id
      : DEFAULT_BOARD_SKIN_ID;
  return getBoardAssetUrl(boardId);
});

function handleKeydown(ev: KeyboardEvent): void {
  if (ev.key === 'Escape' && props.item) {
    emit('close');
  }
}

watch(
  () => props.item !== null,
  (open) => {
    if (open) {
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
            <button
              class="skin-preview-close"
              type="button"
              aria-label="关闭预览"
              @click="emit('close')"
            >
              ×
            </button>
          </header>

          <!-- Board skin preview with sample pieces overlaid -->
          <div
            v-if="item.category === SkinCategory.BOARD"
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
                v-for="sample in BOARD_SAMPLE_PIECES"
                :key="sample.id"
                :src="
                  getPieceAssetUrl(
                    DEFAULT_PIECE_SKIN_ID,
                    sample.side,
                    sample.pieceType,
                    sample.isHidden,
                  )
                "
                alt=""
                class="board-sample-piece"
                :style="{
                  left: `${sample.leftPct}%`,
                  top: `${sample.topPct}%`,
                }"
                draggable="false"
              />
            </div>
          </div>

          <!-- Piece skin preview: full 16-piece Red & Black showcase on board texture -->
          <div
            v-else-if="item.category === SkinCategory.PIECE"
            class="skin-preview-stage piece-stage"
            :style="{ backgroundImage: `url(${boardPreviewUrl})` }"
          >
            <div class="piece-stage-scrim">
              <div class="piece-side-group">
                <div class="piece-side-label red">红方棋子</div>
                <div class="piece-grid">
                  <div
                    v-for="entry in PREVIEW_PIECE_TYPES"
                    :key="`r-${entry.type}`"
                    class="piece-cell"
                    :title="entry.redLabel"
                  >
                    <img
                      :src="
                        getPieceAssetUrl(
                          item.skin_id,
                          Side.RED,
                          entry.type,
                          entry.hidden,
                        )
                      "
                      :alt="entry.redLabel"
                      class="piece-sprite"
                      draggable="false"
                    />
                  </div>
                </div>
              </div>

              <div class="piece-side-group">
                <div class="piece-side-label black">黑方棋子</div>
                <div class="piece-grid">
                  <div
                    v-for="entry in PREVIEW_PIECE_TYPES"
                    :key="`b-${entry.type}`"
                    class="piece-cell"
                    :title="entry.blackLabel"
                  >
                    <img
                      :src="
                        getPieceAssetUrl(
                          item.skin_id,
                          Side.BLACK,
                          entry.type,
                          entry.hidden,
                        )
                      "
                      :alt="entry.blackLabel"
                      class="piece-sprite"
                      draggable="false"
                    />
                  </div>
                </div>
              </div>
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
              <p v-if="item.description && item.category !== SkinCategory.ITEM" class="skin-preview-sub">
                {{ item.description }}
              </p>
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
  max-height: 90vh;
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
  padding: 16px 18px 12px;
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
}

.skin-preview-tag {
  font-size: 11px;
  padding: 2px 8px;
  border-radius: 999px;
  background: rgba(255, 255, 255, 0.08);
  color: #b4b9c4;
  white-space: nowrap;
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
  padding: 18px;
}

.board-stage {
  display: flex;
  justify-content: center;
  background: rgba(10, 12, 16, 0.5);
}

.board-preview-frame {
  position: relative;
  width: min(300px, 76vw);
  aspect-ratio: 9 / 10;
  border-radius: 10px;
  overflow: hidden;
  box-shadow: 0 12px 32px rgba(0, 0, 0, 0.45);
}

.board-preview-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.board-sample-piece {
  position: absolute;
  width: 11.2%;
  aspect-ratio: 1 / 1;
  transform: translate(-50%, -50%);
  filter: drop-shadow(0 2px 4px rgba(0, 0, 0, 0.42));
  pointer-events: none;
}

.piece-stage {
  padding: 0;
  background-size: cover;
  background-position: center;
}

.piece-stage-scrim {
  padding: 18px;
  background: rgba(14, 16, 22, 0.42);
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.piece-side-group {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.piece-side-label {
  font-size: 12px;
  font-weight: 600;
  letter-spacing: 0.08em;
  text-shadow: 0 1px 3px rgba(0, 0, 0, 0.7);
}

.piece-side-label.red {
  color: #ffd7cf;
}

.piece-side-label.black {
  color: #dce4f0;
}

.piece-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}

.piece-cell {
  aspect-ratio: 1 / 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 4px;
  border-radius: 10px;
  background: rgba(12, 14, 18, 0.28);
}

.piece-sprite {
  width: 88%;
  height: 88%;
  object-fit: contain;
  display: block;
  filter: drop-shadow(0 3px 6px rgba(0, 0, 0, 0.45));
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
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 14px 18px 16px;
  border-top: 1px solid rgba(255, 255, 255, 0.08);
}

.skin-preview-meta {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.skin-preview-price {
  font-size: 14px;
  font-weight: 600;
  color: #f3f1ec;
}

.skin-preview-sub {
  margin: 0;
  font-size: 12px;
  color: #9a9ea8;
  line-height: 1.4;
}

.skin-preview-actions {
  flex-shrink: 0;
}

.skin-preview-cta {
  height: 36px;
  min-width: 84px;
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
