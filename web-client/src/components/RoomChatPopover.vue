<script setup lang="ts">
import { nextTick, ref, watch } from 'vue';
import { AI_AVATAR_URL } from '../game/assetPreloader';
import { getIdenticonDataUrl } from '../game/identicon';
import { getCustomAvatarUrl } from '../game/replayStorage';
import type { ChatBroadcast } from '../game/types';

type EmojiPickerTab = 'emoji' | 'phrases';

const MAX_CHAT_BADGE_COUNT = 99;
const MAX_CHAT_INPUT_LENGTH = 200;

const CHAT_EMOJIS: readonly string[] = [
  '😊', '😂', '🤣', '😅', '😉', '😎', '🤔',
  '😮', '😱', '😭', '😤', '🥳', '🤝', '👏',
  '👍', '🙏', '💪', '🔥', '⚔️', '🏆', '🎯',
  '🍵', '☕', '🎉', '💯', '❤️', '✨', '👀',
];

const CHAT_QUICK_PHRASES: readonly string[] = [
  '好棋！👏',
  '手滑了 😅',
  '请多指教 🙏',
  '喝杯茶冷静一下 🍵',
  '将军！⚔️',
  '承让承让 🤝',
  '思考中… 🤔',
  '绝妙一手 🔥',
  '再来一局！🏆',
  '棋逢对手 😎',
];

const props = defineProps<{
  open: boolean;
  unreadCount: number;
  hasActiveRoom: boolean;
  loggedIn: boolean;
  isPvERoom: boolean;
  myUid: number;
  myAvatarSrc: string;
  redUid: number;
  redAvatarId: string;
  blackUid: number;
  blackAvatarId: string;
  messages: readonly ChatBroadcast[];
  modelValue: string;
  hasBattleWallpaper: boolean;
  receiveOpponentChat: boolean;
}>();

const emit = defineEmits<{
  (e: 'toggle'): void;
  (e: 'update:modelValue', value: string): void;
  (e: 'send'): void;
  (e: 'toast', message: string): void;
}>();

const chatPopoverWrapRef = ref<HTMLElement | null>(null);
const chatFeedRef = ref<HTMLElement | null>(null);
const emojiPickerWrapRef = ref<HTMLElement | null>(null);
const chatInputRef = ref<HTMLInputElement | null>(null);
const emojiPickerOpen = ref(false);
const emojiPickerTab = ref<EmojiPickerTab>('emoji');

function formatTimeMs(tsMs: number): string {
  const date = new Date(tsMs);
  if (Number.isNaN(date.getTime())) {
    return '--:--';
  }
  const hours = String(date.getHours()).padStart(2, '0');
  const minutes = String(date.getMinutes()).padStart(2, '0');
  return `${hours}:${minutes}`;
}

function isBotSender(msg: ChatBroadcast): boolean {
  return (
    msg.sender_uid < 0 || (props.isPvERoom && msg.sender_uid !== props.myUid)
  );
}

function getSenderAvatar(msg: ChatBroadcast): string {
  if (props.redUid && msg.sender_uid === props.redUid) {
    const custom = getCustomAvatarUrl(props.redAvatarId);
    if (custom) return custom;
  } else if (props.blackUid && msg.sender_uid === props.blackUid) {
    const custom = getCustomAvatarUrl(props.blackAvatarId);
    if (custom) return custom;
  }
  return getIdenticonDataUrl(msg.sender_uid || msg.sender_nickname);
}

function scrollToBottom(): void {
  void nextTick(() => {
    const el = chatFeedRef.value;
    if (el) {
      el.scrollTop = el.scrollHeight;
    }
  });
}

function toggleEmojiPicker(): void {
  if (!props.loggedIn || !props.hasActiveRoom) return;
  emojiPickerOpen.value = !emojiPickerOpen.value;
}

function insertChatEmoji(token: string, closeAfter: boolean): void {
  if (!props.loggedIn || !props.hasActiveRoom) return;
  const nextValue = `${props.modelValue}${token}`;
  if (nextValue.length > MAX_CHAT_INPUT_LENGTH) {
    emit('toast', `消息长度不能超过 ${MAX_CHAT_INPUT_LENGTH} 字`);
    return;
  }
  emit('update:modelValue', nextValue);
  if (closeAfter) {
    emojiPickerOpen.value = false;
  }
  void nextTick(() => {
    chatInputRef.value?.focus();
  });
}

function handleInput(ev: Event): void {
  const input = ev.target as HTMLInputElement | null;
  if (!input) return;
  emit('update:modelValue', input.value);
}

function containsTarget(target: Node | null): boolean {
  return Boolean(
    chatPopoverWrapRef.value &&
      target &&
      chatPopoverWrapRef.value.contains(target),
  );
}

function containsEmojiTarget(target: Node | null): boolean {
  return Boolean(
    emojiPickerWrapRef.value &&
      target &&
      emojiPickerWrapRef.value.contains(target),
  );
}

function closeEmojiPicker(): void {
  emojiPickerOpen.value = false;
}

function isEmojiPickerOpen(): boolean {
  return emojiPickerOpen.value;
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      scrollToBottom();
    } else {
      emojiPickerOpen.value = false;
    }
  },
);

watch(
  () => props.messages.length,
  () => {
    if (props.open) {
      scrollToBottom();
    }
  },
);

defineExpose({
  containsTarget,
  containsEmojiTarget,
  closeEmojiPicker,
  isEmojiPickerOpen,
  scrollToBottom,
});
</script>

<template>
  <div
    ref="chatPopoverWrapRef"
    class="chat-popover-wrap"
    :class="{ 'has-battle-wallpaper': hasBattleWallpaper }"
  >
    <button
      class="tool-btn chat-tool-btn"
      :class="{ active: open }"
      type="button"
      title="房间聊天"
      :aria-expanded="open"
      @click="emit('toggle')"
    >
      <span class="chat-btn-icon-wrap">
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.6"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path
            d="M21 11.5a8.38 8.38 0 0 1-.9 3.8 8.5 8.5 0 0 1-7.6 4.7 8.38 8.38 0 0 1-3.8-.9L3 21l1.9-5.7a8.38 8.38 0 0 1-.9-3.8 8.5 8.5 0 0 1 4.7-7.6 8.38 8.38 0 0 1 3.8-.9h.5a8.48 8.48 0 0 1 8 8v.5z"
          />
        </svg>
        <span
          v-if="unreadCount > 0"
          class="chat-unread-badge"
          :aria-label="`${unreadCount} 条未读消息`"
        >
          {{
            unreadCount > MAX_CHAT_BADGE_COUNT
              ? `${MAX_CHAT_BADGE_COUNT}+`
              : unreadCount
          }}
        </span>
      </span>
      <span>聊天</span>
    </button>

    <Transition name="chat-pop">
      <div
        v-if="open"
        class="chat-popover"
        role="dialog"
        aria-label="房间聊天"
      >
        <div class="chat-popover-header">
          <span>房间聊天</span>
          <button
            class="ai-skin-close"
            type="button"
            aria-label="关闭聊天"
            @click="emit('toggle')"
          >
            ×
          </button>
        </div>

        <div class="chat-popover-body">
          <div
            v-if="hasActiveRoom && !isPvERoom && !receiveOpponentChat"
            class="chat-muted-notice"
            role="status"
          >
            已关闭接收对方消息（可在右上角头像 → 设置中开启）
          </div>
          <div v-if="!hasActiveRoom" class="chat-empty-state">
            进入对局房间后即可与对手聊天
          </div>
          <ul v-else ref="chatFeedRef" class="chat-feed">
            <li v-if="!messages.length" class="empty-cell">
              暂无房间消息，打个招呼吧
            </li>
            <li
              v-for="(msg, idx) in messages"
              :key="`${msg.sent_at_ms}-${idx}`"
              class="chat-msg-row"
              :class="{ 'is-self': msg.sender_uid === myUid }"
            >
              <div class="chat-avatar">
                <img
                  v-if="isBotSender(msg)"
                  :src="AI_AVATAR_URL"
                  :alt="msg.sender_nickname"
                  class="chat-avatar-img"
                />
                <img
                  v-else-if="msg.sender_uid === myUid"
                  :src="myAvatarSrc"
                  :alt="msg.sender_nickname"
                  class="chat-avatar-img"
                />
                <img
                  v-else
                  :src="getSenderAvatar(msg)"
                  :alt="msg.sender_nickname"
                  class="chat-avatar-img"
                />
              </div>
              <div class="chat-bubble-col">
                <div class="chat-sender-meta">
                  <span class="chat-sender-name">{{ msg.sender_nickname }}</span>
                  <span class="chat-meta">{{ formatTimeMs(msg.sent_at_ms) }}</span>
                </div>
                <div class="chat-bubble">{{ msg.content }}</div>
              </div>
            </li>
          </ul>

          <div ref="emojiPickerWrapRef" class="chat-compose">
            <Transition name="emoji-pop">
              <div
                v-if="emojiPickerOpen"
                class="emoji-popover"
                role="dialog"
                aria-label="聊天表情与快捷短语"
              >
                <div class="emoji-tabs" role="tablist">
                  <button
                    class="emoji-tab-btn"
                    :class="{ active: emojiPickerTab === 'emoji' }"
                    type="button"
                    role="tab"
                    :aria-selected="emojiPickerTab === 'emoji'"
                    @click="emojiPickerTab = 'emoji'"
                  >
                    常用表情
                  </button>
                  <button
                    class="emoji-tab-btn"
                    :class="{ active: emojiPickerTab === 'phrases' }"
                    type="button"
                    role="tab"
                    :aria-selected="emojiPickerTab === 'phrases'"
                    @click="emojiPickerTab = 'phrases'"
                  >
                    棋局快捷
                  </button>
                </div>
                <div v-if="emojiPickerTab === 'emoji'" class="emoji-grid">
                  <button
                    v-for="emoji in CHAT_EMOJIS"
                    :key="emoji"
                    class="emoji-cell-btn"
                    type="button"
                    @click="insertChatEmoji(emoji, false)"
                  >
                    {{ emoji }}
                  </button>
                </div>
                <div v-else class="emoji-phrase-list">
                  <button
                    v-for="phrase in CHAT_QUICK_PHRASES"
                    :key="phrase"
                    class="emoji-phrase-btn"
                    type="button"
                    @click="insertChatEmoji(phrase, true)"
                  >
                    {{ phrase }}
                  </button>
                </div>
              </div>
            </Transition>

            <button
              class="emoji-trigger-btn"
              :class="{ active: emojiPickerOpen }"
              type="button"
              title="表情与快捷短语"
              aria-label="打开表情与快捷短语"
              :aria-expanded="emojiPickerOpen"
              :disabled="!loggedIn || !hasActiveRoom"
              @click="toggleEmojiPicker"
            >
              😊
            </button>
            <input
              ref="chatInputRef"
              :value="modelValue"
              class="field-input"
              :maxlength="MAX_CHAT_INPUT_LENGTH"
              :disabled="!loggedIn || !hasActiveRoom"
              :placeholder="hasActiveRoom ? '输入消息...' : '进入房间后可发送消息'"
              @input="handleInput"
              @keyup.enter="emit('send')"
            />
            <button
              class="solid-btn compact send-btn"
              :disabled="!loggedIn || !hasActiveRoom"
              @click="emit('send')"
            >
              发送
            </button>
          </div>
        </div>
      </div>
    </Transition>
  </div>
</template>

<style scoped>
.chat-popover-wrap {
  position: relative;
  display: flex;
  flex-direction: column;
}

.tool-btn {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 3px;
  padding: 6px 2px;
  border: 1px solid transparent;
  border-radius: 7px;
  background: transparent;
  color: var(--icon-color);
  font-size: 11px;
  cursor: pointer;
  white-space: nowrap;
  transition: color 0.14s ease, background-color 0.14s ease, border-color 0.14s ease;
}

.chat-popover-wrap .tool-btn {
  width: 100%;
}

.tool-btn svg {
  width: 17px;
  height: 17px;
}

.tool-btn:hover:not(:disabled) {
  color: var(--icon-hover);
  background: var(--bg-hover);
  border-color: var(--border-subtle);
}

.tool-btn.active {
  color: var(--icon-hover);
  background: var(--bg-active);
  border-color: var(--border-strong);
}

.tool-btn:disabled {
  opacity: 0.32;
  cursor: not-allowed;
}

.chat-popover-wrap.has-battle-wallpaper .tool-btn {
  text-shadow: 0 1px 3px rgba(0, 0, 0, 0.78), 0 0 8px rgba(0, 0, 0, 0.45);
}

.chat-popover-wrap.has-battle-wallpaper .tool-btn svg {
  filter: drop-shadow(0 1px 2px rgba(0, 0, 0, 0.72));
}

.chat-btn-icon-wrap {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.chat-unread-badge {
  position: absolute;
  top: -6px;
  right: -10px;
  min-width: 15px;
  height: 15px;
  padding: 0 4px;
  border-radius: 999px;
  background: #ef4444;
  color: #ffffff;
  font-size: 9.5px;
  font-weight: 700;
  line-height: 15px;
  text-align: center;
  box-shadow: 0 1px 4px rgba(0, 0, 0, 0.35);
  pointer-events: none;
}

.chat-popover {
  position: absolute;
  left: calc(100% + 10px);
  top: 50%;
  transform: translateY(-50%);
  width: 300px;
  height: 420px;
  max-height: 70vh;
  padding: 10px;
  border-radius: 12px;
  background: var(--bg-drawer);
  border: 1px solid var(--border-strong);
  box-shadow: 0 16px 38px rgba(0, 0, 0, 0.36);
  backdrop-filter: blur(16px);
  -webkit-backdrop-filter: blur(16px);
  z-index: 50;
  display: flex;
  flex-direction: column;
  gap: 8px;
  box-sizing: border-box;
}

.chat-popover-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--text-primary);
  padding: 0 2px 4px;
  border-bottom: 1px solid var(--border-subtle);
  flex-shrink: 0;
}

.ai-skin-close {
  width: 22px;
  height: 22px;
  border: none;
  border-radius: 5px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 16px;
  line-height: 1;
  cursor: pointer;
}

.ai-skin-close:hover {
  background: var(--bg-hover);
  color: var(--text-primary);
}

.chat-popover-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.chat-pop-enter-active,
.chat-pop-leave-active {
  transition: opacity 0.14s ease, transform 0.14s ease;
}

.chat-pop-enter-from,
.chat-pop-leave-to {
  opacity: 0;
  transform: translateY(-50%) scale(0.97);
}

.empty-cell {
  text-align: center;
  color: var(--text-muted);
  padding: 18px 0;
  font-size: 12px;
}

.chat-empty-state {
  flex: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px 16px;
  border-radius: 8px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
  color: var(--text-muted);
  font-size: 12px;
  text-align: center;
}

.chat-feed {
  flex: 1;
  list-style: none;
  margin: 0;
  padding: 12px 10px;
  overflow-y: auto;
  border-radius: 8px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.chat-msg-row {
  display: flex;
  align-items: flex-start;
  gap: 8px;
}

.chat-msg-row.is-self {
  flex-direction: row-reverse;
}

.chat-avatar {
  width: 30px;
  height: 30px;
  border-radius: 50%;
  overflow: hidden;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--bg-hover);
  border: 1px solid var(--border-strong);
  color: var(--text-primary);
  font-size: 12px;
  font-weight: 600;
}

.chat-avatar-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.chat-bubble-col {
  max-width: calc(100% - 42px);
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 3px;
}

.chat-msg-row.is-self .chat-bubble-col {
  align-items: flex-end;
}

.chat-sender-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
  color: var(--text-muted);
}

.chat-msg-row.is-self .chat-sender-meta {
  flex-direction: row-reverse;
}

.chat-sender-name {
  color: var(--text-secondary);
  font-weight: 500;
}

.chat-meta {
  color: var(--text-muted);
  font-size: 10px;
}

.chat-bubble {
  padding: 7px 11px;
  border-radius: 10px;
  border-top-left-radius: 3px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  color: var(--text-primary);
  font-size: 12.5px;
  line-height: 1.5;
  word-break: break-word;
}

.chat-msg-row.is-self .chat-bubble {
  border-top-left-radius: 10px;
  border-top-right-radius: 3px;
  background: var(--bg-active);
  border-color: var(--border-strong);
}

.chat-compose {
  position: relative;
  display: flex;
  align-items: center;
  gap: 6px;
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

.chat-compose .field-input {
  flex: 1;
  min-width: 0;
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
  font-size: 12px;
}

.solid-btn:disabled {
  opacity: 0.35;
  cursor: not-allowed;
}

.chat-compose .send-btn {
  height: 34px;
  padding: 0 12px;
  white-space: nowrap;
  flex-shrink: 0;
}

/* Chat Emoji Picker popover */
.emoji-trigger-btn {
  width: 34px;
  height: 34px;
  padding: 0;
  border-radius: 7px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-input);
  font-size: 17px;
  line-height: 1;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  transition: background-color 0.14s ease, border-color 0.14s ease;
}

.emoji-trigger-btn:hover:not(:disabled),
.emoji-trigger-btn.active {
  background: var(--bg-hover);
  border-color: var(--border-strong);
}

.emoji-trigger-btn:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.emoji-popover {
  position: absolute;
  left: 0;
  right: 0;
  bottom: calc(100% + 8px);
  z-index: 45;
  padding: 8px;
  border-radius: 10px;
  background: var(--bg-drawer);
  backdrop-filter: blur(16px);
  -webkit-backdrop-filter: blur(16px);
  border: 1px solid var(--border-strong);
  box-shadow: 0 12px 28px rgba(0, 0, 0, 0.34);
}

.emoji-tabs {
  display: flex;
  gap: 4px;
  margin-bottom: 8px;
  padding-bottom: 6px;
  border-bottom: 1px solid var(--border-subtle);
}

.emoji-tab-btn {
  flex: 1;
  height: 26px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 0.14s ease, color 0.14s ease;
}

.emoji-tab-btn.active {
  background: var(--bg-active);
  color: var(--text-primary);
}

.emoji-grid {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  gap: 2px;
}

.emoji-cell-btn {
  height: 32px;
  border: none;
  border-radius: 6px;
  background: transparent;
  font-size: 18px;
  line-height: 1;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: background-color 0.12s ease, transform 0.12s ease;
}

.emoji-cell-btn:hover {
  background: var(--bg-hover);
  transform: scale(1.14);
}

.emoji-phrase-list {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 5px;
  max-height: 176px;
  overflow-y: auto;
}

.emoji-phrase-btn {
  padding: 6px 8px;
  border-radius: 7px;
  border: 1px solid var(--border-subtle);
  background: var(--bg-input);
  color: var(--text-primary);
  font-size: 12px;
  text-align: left;
  cursor: pointer;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  transition: background-color 0.12s ease, border-color 0.12s ease;
}

.emoji-phrase-btn:hover {
  background: var(--bg-hover);
  border-color: var(--border-strong);
}

.emoji-pop-enter-active,
.emoji-pop-leave-active {
  transition: opacity 0.12s ease, transform 0.12s ease;
}

.emoji-pop-enter-from,
.emoji-pop-leave-to {
  opacity: 0;
  transform: translateY(6px);
}

.chat-muted-notice {
  padding: 6px 10px;
  font-size: 11px;
  line-height: 1.4;
  color: var(--text-muted);
  background: var(--bg-input);
  border-bottom: 1px solid var(--border-subtle);
  text-align: center;
  flex-shrink: 0;
}

@media (max-width: 1280px) and (min-width: 781px) {
  .chat-popover {
    left: auto;
    right: calc(100% + 10px);
  }
}

@media (max-width: 780px) {
  .tool-btn {
    min-width: 44px;
    padding: 5px 6px;
    font-size: 10.5px;
  }
  .chat-popover {
    position: fixed;
    left: 50%;
    right: auto;
    top: auto;
    bottom: 70px;
    transform: translateX(-50%);
    width: min(320px, calc(100vw - 24px));
    height: min(380px, 60vh);
    max-height: 60vh;
  }
  .chat-pop-enter-from,
  .chat-pop-leave-to {
    transform: translateX(-50%) scale(0.97);
  }
}
</style>
