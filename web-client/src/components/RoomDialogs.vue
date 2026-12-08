<script setup lang="ts">
/** Time-control preset option shown in the create-room sidebar popover. */
export interface RoomDialogTimePreset {
  readonly id: string;
  readonly label: string;
  readonly desc: string;
}

defineProps<{
  mode: 'create' | 'join' | null;
  presets: readonly RoomDialogTimePreset[];
  selectedPresetId: string;
  disabled: boolean;
}>();

const joinRoomId = defineModel<string>('joinRoomId', { required: true });

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'update:selectedPresetId', id: string): void;
  (e: 'create-room'): void;
  (e: 'join-room'): void;
}>();
</script>

<template>
  <div
    v-if="mode"
    class="room-popover-backdrop"
    aria-hidden="true"
    @click="emit('close')"
  />

  <Transition name="popover-slide">
    <aside
      v-if="mode"
      :key="mode"
      class="room-popover"
      :class="`mode-${mode}`"
      role="dialog"
      aria-modal="false"
      :aria-label="mode === 'create' ? '创建房间' : '加入房间'"
    >
      <div class="room-popover-header">
        <span class="room-popover-title">
          {{ mode === 'create' ? '创建房间' : '加入房间' }}
        </span>
        <button
          class="drawer-close"
          type="button"
          aria-label="关闭弹窗"
          @click="emit('close')"
        >
          ×
        </button>
      </div>

      <div v-if="mode === 'create'" class="room-popover-body">
        <div class="room-popover-presets" role="group" aria-label="局时步时预设">
          <button
            v-for="preset in presets"
            :key="`dlg-${preset.id}`"
            type="button"
            class="room-popover-preset-btn"
            :class="{ active: selectedPresetId === preset.id }"
            @click="emit('update:selectedPresetId', preset.id)"
          >
            <span>{{ preset.label }}</span>
            <small>{{ preset.desc }}</small>
          </button>
        </div>
        <div class="room-popover-actions">
          <button
            class="ghost-btn"
            type="button"
            @click="emit('close')"
          >
            取消
          </button>
          <button
            class="solid-btn"
            type="button"
            :disabled="disabled"
            @click="emit('create-room')"
          >
            创建房间
          </button>
        </div>
      </div>

      <div v-else class="room-popover-body">
        <p class="room-popover-desc">
          输入好友分享的 6 位数字房间号即可入座。
        </p>
        <input
          v-model="joinRoomId"
          class="field-input room-code-input"
          inputmode="numeric"
          maxlength="6"
          placeholder="输入 6 位房间号"
          @keyup.enter="emit('join-room')"
        />
        <div class="room-popover-actions">
          <button
            class="ghost-btn"
            type="button"
            @click="emit('close')"
          >
            取消
          </button>
          <button
            class="solid-btn"
            type="button"
            :disabled="disabled"
            @click="emit('join-room')"
          >
            加入房间
          </button>
        </div>
      </div>
    </aside>
  </Transition>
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

.drawer-close {
  width: 24px;
  height: 24px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 17px;
  line-height: 1;
  cursor: pointer;
}

.drawer-close:hover {
  color: var(--text-primary);
  background: var(--bg-hover);
}

.field-input {
  width: 100%;
  min-width: 0;
  box-sizing: border-box;
  height: 34px;
  padding: 0 10px;
  border-radius: 6px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-input);
  color: var(--text-primary);
  font-size: 13px;
  outline: none;
}

.field-input:focus {
  border-color: var(--border-strong);
}

.solid-btn {
  height: 30px;
  padding: 0 12px;
  border-radius: 6px;
  border: none;
  background: var(--solid-bg);
  color: var(--solid-text);
  font-size: 12.5px;
  font-weight: 500;
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
}

.solid-btn:disabled {
  opacity: 0.35;
  cursor: not-allowed;
}

.ghost-btn {
  height: 30px;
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

/* Transparent click-outside layer seated beneath the right sidebar (z-index 30) */
.room-popover-backdrop {
  position: fixed;
  inset: 0;
  z-index: 24;
  background: transparent;
}

/* Compact translucent glass popover anchored beside the right sidebar */
.room-popover {
  position: fixed;
  right: 72px;
  z-index: 28;
  width: min(292px, calc(100vw - 92px));
  max-height: calc(100vh - 80px);
  overflow-y: auto;
  border-radius: 12px;
  background: var(--bg-drawer);
  border: 1px solid var(--border-subtle);
  backdrop-filter: blur(14px);
  -webkit-backdrop-filter: blur(14px);
  box-shadow: 0 14px 40px rgba(0, 0, 0, 0.28);
  color: var(--text-primary);
}

.room-popover.mode-create {
  top: max(64px, calc(50% - 173px));
}

.room-popover.mode-join {
  top: max(64px, calc(50% - 114px));
}

.room-popover-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 10px 14px 9px;
  border-bottom: 1px solid var(--border-subtle);
}

.room-popover-title {
  font-size: 13px;
  font-weight: 600;
  letter-spacing: 0.02em;
}

.room-popover-body {
  padding: 12px 14px 13px;
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.room-popover-desc {
  margin: 0;
  font-size: 12px;
  line-height: 1.45;
  color: var(--text-secondary);
}

.room-popover-presets {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 6px;
}

.room-popover-preset-btn {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 1px;
  padding: 6px 4px;
  border-radius: 7px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-input);
  color: var(--text-primary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: border-color 0.14s ease, background-color 0.14s ease;
}

.room-popover-preset-btn small {
  font-size: 10px;
  font-weight: 400;
  color: var(--text-secondary);
}

.room-popover-preset-btn:hover {
  border-color: var(--border-strong);
  background: var(--bg-hover);
}

.room-popover-preset-btn.active {
  border-color: var(--check-accent);
  background: rgba(201, 88, 79, 0.14);
}

.room-code-input {
  text-align: center;
  font-size: 18px;
  font-weight: 600;
  letter-spacing: 0.22em;
  font-variant-numeric: tabular-nums;
  height: 40px;
}

.room-popover-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
}

.room-popover-actions .solid-btn,
.room-popover-actions .ghost-btn {
  font-family: 'XiangqiZhuokai', 'STKaiti', 'KaiTi', 'Kaiti SC', serif;
  font-size: 15px;
  letter-spacing: 0.1em;
  text-indent: 0.1em;
}

.popover-slide-enter-active,
.popover-slide-leave-active {
  transition: opacity 0.14s ease, transform 0.14s cubic-bezier(0.22, 1, 0.36, 1);
}

.popover-slide-enter-from,
.popover-slide-leave-to {
  opacity: 0;
  transform: translateX(8px);
}

@media (max-width: 780px) {
  .room-popover-backdrop {
    z-index: 34;
  }

  .room-popover,
  .room-popover.mode-create,
  .room-popover.mode-join {
    top: auto;
    left: 50%;
    right: auto;
    bottom: 66px;
    transform: translateX(-50%);
    width: min(320px, calc(100vw - 24px));
    z-index: 40;
  }

  .popover-slide-enter-from,
  .popover-slide-leave-to {
    opacity: 0;
    transform: translate(-50%, 8px);
  }
}
</style>
