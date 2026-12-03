<script setup lang="ts">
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
  <Transition name="modal-fade">
    <div
      v-if="mode"
      class="room-dialog-backdrop"
      role="dialog"
      aria-modal="true"
      :aria-label="mode === 'create' ? '创建好友房间' : '加入好友房间'"
      @click.self="emit('close')"
    >
      <div class="room-dialog-card">
        <div class="room-dialog-header">
          <span class="room-dialog-title">
            {{ mode === 'create' ? '创建好友房间' : '加入好友房间' }}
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

        <div v-if="mode === 'create'" class="room-dialog-body">
          <div class="room-dialog-presets" role="group" aria-label="局时步时预设">
            <button
              v-for="preset in presets"
              :key="`dlg-${preset.id}`"
              type="button"
              class="room-dialog-preset-btn"
              :class="{ active: selectedPresetId === preset.id }"
              @click="emit('update:selectedPresetId', preset.id)"
            >
              <span>{{ preset.label }}</span>
              <small>{{ preset.desc }}</small>
            </button>
          </div>
          <div class="room-dialog-actions">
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

        <div v-else class="room-dialog-body">
          <p class="room-dialog-desc">
            输入好友分享的 6 位数字房间号即可进入对局房间。
          </p>
          <input
            v-model="joinRoomId"
            class="field-input room-code-input"
            inputmode="numeric"
            maxlength="6"
            placeholder="输入 6 位房间号"
            @keyup.enter="emit('join-room')"
          />
          <div class="room-dialog-actions">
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
      </div>
    </div>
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
  width: 26px;
  height: 26px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 18px;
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

.room-dialog-backdrop {
  position: fixed;
  inset: 0;
  z-index: 125;
  background: rgba(8, 10, 14, 0.52);
  backdrop-filter: blur(5px);
  -webkit-backdrop-filter: blur(5px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 16px;
}

.room-dialog-card {
  width: min(356px, 92vw);
  border-radius: 14px;
  background: var(--bg-drawer);
  border: 1px solid var(--border-strong);
  box-shadow: 0 20px 54px rgba(0, 0, 0, 0.42);
  color: var(--text-primary);
  overflow: hidden;
}

.room-dialog-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 14px 16px 10px;
  border-bottom: 1px solid var(--border-subtle);
}

.room-dialog-title {
  font-size: 14.5px;
  font-weight: 600;
  letter-spacing: 0.02em;
}

.room-dialog-body {
  padding: 14px 16px 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.room-dialog-desc {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.5;
  color: var(--text-secondary);
}

.room-dialog-presets {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 6px;
}

.room-dialog-preset-btn {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  padding: 7px 6px;
  border-radius: 8px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-input);
  color: var(--text-primary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: border-color 0.14s ease, background-color 0.14s ease;
}

.room-dialog-preset-btn small {
  font-size: 10.5px;
  font-weight: 400;
  color: var(--text-secondary);
}

.room-dialog-preset-btn:hover {
  border-color: var(--border-strong);
  background: var(--bg-hover);
}

.room-dialog-preset-btn.active {
  border-color: var(--check-accent);
  background: rgba(201, 88, 79, 0.14);
}

.room-code-input {
  text-align: center;
  font-size: 20px;
  font-weight: 600;
  letter-spacing: 0.24em;
  font-variant-numeric: tabular-nums;
  height: 44px;
}

.room-dialog-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  margin-top: 2px;
}

.modal-fade-enter-active,
.modal-fade-leave-active {
  transition: opacity 0.16s ease;
}

.modal-fade-enter-from,
.modal-fade-leave-to {
  opacity: 0;
}
</style>
