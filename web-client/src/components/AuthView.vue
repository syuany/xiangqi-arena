<script setup lang="ts">
import { nextTick, onMounted, ref, watch } from 'vue';
import {
  AuthApiError,
  type AuthResponse,
  fetchAuthCaptcha,
  loginAccount,
  registerAccount,
  upgradeGuestAccount,
} from '../game/authApi';

export type AuthViewMode = 'login' | 'register' | 'upgrade';

const MIN_USERNAME_LEN = 3;
const MAX_USERNAME_LEN = 20;
const MIN_PASSWORD_LEN = 8;
const MAX_PASSWORD_LEN = 64;
const MAX_PASSWORD_BYTES = 72;
const CAPTCHA_CODE_LEN = 4;

const props = defineProps<{
  mode: AuthViewMode;
  myNickname: string;
  myToken: string;
  isInPlayingMatch: boolean;
  minNicknameLen: number;
  maxNicknameLen: number;
  resetNonce: number;
}>();

const emit = defineEmits<{
  (e: 'switch-mode', mode: 'login' | 'register'): void;
  (
    e: 'auth-success',
    payload: { resp: AuthResponse; toast: string; rememberMe?: boolean },
  ): void;
  (e: 'guest-login'): void;
  (e: 'toast', message: string): void;
  (e: 'backdrop-click'): void;
}>();

const authUsername = ref('');
const authNickname = ref('');
const authPassword = ref('');
const authConfirmPassword = ref('');
const authCaptchaCode = ref('');
const authCaptchaId = ref('');
const authCaptchaImage = ref('');
const authRememberMe = ref(true);
const authShowPassword = ref(false);
const authShowConfirmPassword = ref(false);
const authSubmitting = ref(false);
const authLoadingCaptcha = ref(false);
const authError = ref('');
const captchaInputRef = ref<HTMLInputElement | null>(null);

function isValidRegistrationUsername(username: string): boolean {
  if (username.length < MIN_USERNAME_LEN || username.length > MAX_USERNAME_LEN) {
    return false;
  }
  if (!/^[A-Za-z][A-Za-z0-9_-]*[A-Za-z0-9]$/.test(username)) {
    return false;
  }
  return !/[_-]{2}/.test(username);
}

function validateRegistrationPassword(
  password: string,
  username: string,
): string | null {
  const passLen = Array.from(password).length;
  if (passLen < MIN_PASSWORD_LEN || passLen > MAX_PASSWORD_LEN) {
    return `密码长度需为 ${MIN_PASSWORD_LEN}~${MAX_PASSWORD_LEN} 位`;
  }
  if (new TextEncoder().encode(password).length > MAX_PASSWORD_BYTES) {
    return `密码编码长度不能超过 ${MAX_PASSWORD_BYTES} 字节，请缩短密码`;
  }
  if (/[\s\u0000-\u001F\u007F]/.test(password)) {
    return '密码不能包含空格或控制字符';
  }
  if (username && password.toLowerCase() === username.toLowerCase()) {
    return '密码不能与用户名相同';
  }
  let categories = 0;
  if (/[A-Za-z]/.test(password)) categories += 1;
  if (/[0-9]/.test(password)) categories += 1;
  if (/[^A-Za-z0-9]/.test(password)) categories += 1;
  if (categories < 2) {
    return '密码需至少包含字母、数字、符号中的两种';
  }
  return null;
}

function resetAuthFormFields(): void {
  authUsername.value = '';
  authNickname.value = '';
  authPassword.value = '';
  authConfirmPassword.value = '';
  authCaptchaCode.value = '';
  authRememberMe.value = true;
  authShowPassword.value = false;
  authShowConfirmPassword.value = false;
  authError.value = '';
}

async function refreshAuthCaptcha(): Promise<void> {
  if (authLoadingCaptcha.value) return;
  authLoadingCaptcha.value = true;
  try {
    const resp = await fetchAuthCaptcha();
    authCaptchaId.value = resp.captcha_id;
    authCaptchaImage.value = resp.image;
    authCaptchaCode.value = '';
  } catch (err) {
    authError.value =
      err instanceof Error && err.message
        ? err.message
        : '图形验证码加载失败，请点击重试';
  } finally {
    authLoadingCaptcha.value = false;
  }
}

function handleSwitchMode(target: 'login' | 'register'): void {
  if (props.mode === target) return;
  authError.value = '';
  authPassword.value = '';
  authConfirmPassword.value = '';
  authCaptchaCode.value = '';
  emit('switch-mode', target);
  void refreshAuthCaptcha();
}

async function handleAuthSubmit(): Promise<void> {
  if (authSubmitting.value) return;
  authError.value = '';

  const mode = props.mode;
  const username = authUsername.value.trim();
  const nickname = authNickname.value.trim();
  const password = authPassword.value;
  const confirmPassword = authConfirmPassword.value;
  const captchaCode = authCaptchaCode.value.trim();

  if (mode === 'upgrade' && props.isInPlayingMatch) {
    authError.value = '对局进行中暂不支持升级正式账号';
    return;
  }

  if (mode === 'login') {
    if (!username) {
      authError.value = '请输入用户名';
      return;
    }
    if (!password) {
      authError.value = '请输入密码';
      return;
    }
  } else {
    if (!isValidRegistrationUsername(username)) {
      authError.value = `用户名需为 ${MIN_USERNAME_LEN}~${MAX_USERNAME_LEN} 位字母、数字、下划线或连字符，以字母开头，不可用 _/- 结尾或连续重复`;
      return;
    }
    if (nickname) {
      const nickLen = Array.from(nickname).length;
      if (nickLen < props.minNicknameLen || nickLen > props.maxNicknameLen) {
        authError.value = `昵称长度需在 ${props.minNicknameLen}~${props.maxNicknameLen} 个字符之间`;
        return;
      }
    }
    const passErr = validateRegistrationPassword(password, username);
    if (passErr) {
      authError.value = passErr;
      return;
    }
    if (password !== confirmPassword) {
      authError.value = '两次输入的密码不一致';
      return;
    }
  }

  if (!authCaptchaId.value) {
    authError.value = '验证码尚未就绪，正在刷新…';
    void refreshAuthCaptcha();
    return;
  }
  if (captchaCode.length !== CAPTCHA_CODE_LEN) {
    authError.value = `请输入 ${CAPTCHA_CODE_LEN} 位图形验证码`;
    return;
  }

  authSubmitting.value = true;
  try {
    if (mode === 'login') {
      const resp = await loginAccount({
        username,
        password,
        captcha_id: authCaptchaId.value,
        captcha_code: captchaCode,
        remember_me: authRememberMe.value,
      });
      emit('auth-success', {
        resp,
        toast: `欢迎回来，${resp.nickname}`,
        rememberMe: authRememberMe.value,
      });
    } else if (mode === 'register') {
      await registerAccount({
        username,
        nickname: nickname || undefined,
        password,
        captcha_id: authCaptchaId.value,
        captcha_code: captchaCode,
      });
      authUsername.value = username;
      authPassword.value = password;
      authNickname.value = '';
      authConfirmPassword.value = '';
      authCaptchaCode.value = '';
      authShowPassword.value = false;
      authShowConfirmPassword.value = false;
      authError.value = '';
      emit('switch-mode', 'login');
      emit('toast', '注册成功，请登录');
      void refreshAuthCaptcha();
      void nextTick(() => {
        captchaInputRef.value?.focus();
      });
    } else {
      if (!props.myToken) {
        authError.value = '游客登录凭证无效，请先重新以游客身份进入';
        void refreshAuthCaptcha();
        return;
      }
      const resp = await upgradeGuestAccount(props.myToken, {
        username,
        nickname: nickname || undefined,
        password,
        captcha_id: authCaptchaId.value,
        captcha_code: captchaCode,
      });
      emit('auth-success', {
        resp,
        toast: '正式账号注册成功，战绩与积分已保留',
      });
    }
  } catch (err) {
    if (err instanceof AuthApiError) {
      authError.value = err.message;
    } else if (err instanceof Error && err.message) {
      authError.value = err.message;
    } else {
      authError.value = '网络异常，请稍后重试';
    }
    void refreshAuthCaptcha();
  } finally {
    authSubmitting.value = false;
  }
}

watch(
  () => props.resetNonce,
  () => {
    resetAuthFormFields();
    void refreshAuthCaptcha();
  },
);

onMounted(() => {
  void refreshAuthCaptcha();
});
</script>

<template>
  <section class="auth-stage" @click.self="emit('backdrop-click')">
    <div class="home-aurora-ribs" aria-hidden="true" />
    <div class="auth-card">
      <div v-if="mode === 'upgrade'" class="auth-upgrade-banner">
        <div class="auth-upgrade-banner-title">
          当前游客：<strong>{{ myNickname }}</strong>
          <button
            class="auth-inline-link"
            type="button"
            @click="handleSwitchMode('login')"
          >
            已有账号？去登录
          </button>
        </div>
      </div>

      <div v-else class="auth-mode-tabs" role="tablist">
        <button
          class="auth-mode-tab"
          type="button"
          role="tab"
          :aria-selected="mode === 'login'"
          :class="{ active: mode === 'login' }"
          @click="handleSwitchMode('login')"
        >
          登录
        </button>
        <button
          class="auth-mode-tab"
          type="button"
          role="tab"
          :aria-selected="mode === 'register'"
          :class="{ active: mode === 'register' }"
          @click="handleSwitchMode('register')"
        >
          注册
        </button>
      </div>

      <form class="auth-form" @submit.prevent="handleAuthSubmit">
        <div class="auth-field">
          <label class="auth-label" for="auth-username-input">用户名</label>
          <input
            id="auth-username-input"
            v-model="authUsername"
            class="field-input auth-input"
            type="text"
            autocomplete="username"
            :maxlength="MAX_USERNAME_LEN"
            :placeholder="
              mode === 'login'
                ? '请输入用户名'
                : '3~20 位，字母开头，支持数字/_/-'
            "
            :disabled="authSubmitting || (mode === 'upgrade' && isInPlayingMatch)"
          />
        </div>

        <div v-if="mode !== 'login'" class="auth-field">
          <label class="auth-label" for="auth-nickname-input">
            昵称 <span class="auth-label-opt">（选填）</span>
          </label>
          <input
            id="auth-nickname-input"
            v-model="authNickname"
            class="field-input auth-input"
            type="text"
            :maxlength="maxNicknameLen"
            placeholder="2~16 个字符"
            :disabled="authSubmitting || (mode === 'upgrade' && isInPlayingMatch)"
          />
        </div>

        <div class="auth-field">
          <label class="auth-label" for="auth-password-input">密码</label>
          <div class="auth-password-wrap">
            <input
              id="auth-password-input"
              v-model="authPassword"
              class="field-input auth-input auth-password-input"
              :type="authShowPassword ? 'text' : 'password'"
              :autocomplete="mode === 'login' ? 'current-password' : 'new-password'"
              :maxlength="MAX_PASSWORD_LEN"
              :placeholder="
                mode === 'login'
                  ? '请输入密码'
                  : '8~64 位，至少含字母/数字/符号中两种'
              "
              :disabled="authSubmitting || (mode === 'upgrade' && isInPlayingMatch)"
            />
            <button
              class="auth-eye-btn"
              type="button"
              tabindex="-1"
              :aria-label="authShowPassword ? '隐藏密码' : '显示密码'"
              :title="authShowPassword ? '隐藏密码' : '显示密码'"
              @click="authShowPassword = !authShowPassword"
            >
              <svg
                v-if="authShowPassword"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.7"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94" />
                <path d="M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19" />
                <line x1="1" y1="1" x2="23" y2="23" />
              </svg>
              <svg
                v-else
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.7"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z" />
                <circle cx="12" cy="12" r="3" />
              </svg>
            </button>
          </div>
        </div>

        <div v-if="mode !== 'login'" class="auth-field">
          <label class="auth-label" for="auth-confirm-input">确认密码</label>
          <div class="auth-password-wrap">
            <input
              id="auth-confirm-input"
              v-model="authConfirmPassword"
              class="field-input auth-input auth-password-input"
              :type="authShowConfirmPassword ? 'text' : 'password'"
              autocomplete="new-password"
              :maxlength="MAX_PASSWORD_LEN"
              placeholder="请再次输入密码"
              :disabled="authSubmitting || (mode === 'upgrade' && isInPlayingMatch)"
            />
            <button
              class="auth-eye-btn"
              type="button"
              tabindex="-1"
              :aria-label="authShowConfirmPassword ? '隐藏确认密码' : '显示确认密码'"
              :title="authShowConfirmPassword ? '隐藏确认密码' : '显示确认密码'"
              @click="authShowConfirmPassword = !authShowConfirmPassword"
            >
              <svg
                v-if="authShowConfirmPassword"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.7"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94" />
                <path d="M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19" />
                <line x1="1" y1="1" x2="23" y2="23" />
              </svg>
              <svg
                v-else
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.7"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z" />
                <circle cx="12" cy="12" r="3" />
              </svg>
            </button>
          </div>
        </div>

        <div class="auth-field">
          <label class="auth-label" for="auth-captcha-input">验证码</label>
          <div class="auth-captcha-row">
            <input
              id="auth-captcha-input"
              ref="captchaInputRef"
              v-model="authCaptchaCode"
              class="field-input auth-input auth-captcha-input"
              type="text"
              inputmode="text"
              autocomplete="off"
              :maxlength="CAPTCHA_CODE_LEN"
              placeholder="输入 4 位验证码"
              :disabled="authSubmitting || (mode === 'upgrade' && isInPlayingMatch)"
            />
            <button
              class="auth-captcha-box"
              type="button"
              title="点击刷新验证码"
              :disabled="authLoadingCaptcha"
              @click="refreshAuthCaptcha"
            >
              <img
                v-if="authCaptchaImage"
                :src="authCaptchaImage"
                alt="图形验证码，点击刷新"
                class="auth-captcha-img"
              />
              <span v-else class="auth-captcha-loading">
                {{ authLoadingCaptcha ? '加载中…' : '点击获取' }}
              </span>
            </button>
          </div>
        </div>

        <div v-if="mode === 'login'" class="auth-remember-row">
          <label class="auth-remember-label">
            <input
              v-model="authRememberMe"
              class="auth-remember-checkbox"
              type="checkbox"
              :disabled="authSubmitting"
            />
            <span>下次自动登录</span>
          </label>
          <button
            class="auth-guest-link"
            type="button"
            :disabled="authSubmitting"
            @click="emit('guest-login')"
          >
            以游客登录
          </button>
        </div>

        <p
          v-if="mode === 'upgrade' && isInPlayingMatch"
          class="auth-error-msg"
          role="alert"
        >
          对局进行中暂不支持升级正式账号
        </p>
        <p v-else-if="authError" class="auth-error-msg" role="alert">
          {{ authError }}
        </p>

        <button
          class="solid-btn auth-submit-btn"
          type="submit"
          :disabled="authSubmitting || (mode === 'upgrade' && isInPlayingMatch)"
        >
          {{
            authSubmitting
              ? '提交中…'
              : mode === 'upgrade'
                ? '升级账号'
                : mode === 'register'
                  ? '注册'
                  : '登录'
          }}
        </button>
      </form>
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

.field-input::-ms-reveal,
.field-input::-ms-clear,
input[type='password']::-ms-reveal,
input[type='password']::-ms-clear {
  display: none;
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

.auth-stage {
  position: relative;
  flex: 1;
  min-height: calc(100vh - 54px);
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 28px 16px 40px;
  overflow-y: auto;
}

.auth-card {
  position: relative;
  z-index: 1;
  width: min(400px, 100%);
  padding: 24px 24px 22px;
  border-radius: 16px;
  background: var(--bg-surface);
  border: 1px solid var(--border-subtle);
  box-shadow: 0 20px 56px rgba(0, 0, 0, 0.24);
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.auth-upgrade-banner {
  padding: 10px 12px;
  border-radius: 10px;
  background: var(--bg-input);
  border: 1px solid var(--border-strong);
}

.auth-upgrade-banner-title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 13px;
  color: var(--text-primary);
}

.auth-inline-link {
  margin-left: 6px;
  padding: 0;
  border: none;
  background: transparent;
  color: var(--check-accent);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
  text-decoration: underline;
  text-underline-offset: 2px;
}

.auth-mode-tabs {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 4px;
  padding: 4px;
  border-radius: 10px;
  background: var(--bg-input);
  border: 1px solid var(--border-subtle);
}

.auth-mode-tab {
  height: 36px;
  border: none;
  border-radius: 7px;
  background: transparent;
  color: var(--text-secondary);
  font-size: 14px;
  font-weight: 500;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.auth-mode-tab:hover {
  color: var(--text-primary);
}

.auth-mode-tab.active {
  background: var(--bg-surface);
  color: var(--text-primary);
  font-weight: 600;
  box-shadow: 0 2px 8px rgba(0, 0, 0, 0.14);
}

.auth-form {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.auth-field {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.auth-label {
  font-size: 12.5px;
  font-weight: 500;
  color: var(--text-secondary);
}

.auth-label-opt {
  font-weight: 400;
  color: var(--text-muted);
}

.auth-input {
  height: 40px;
  padding: 0 12px;
  font-size: 14px;
}

.auth-password-wrap {
  position: relative;
  display: flex;
  align-items: center;
}

.auth-password-input {
  width: 100%;
  padding-right: 40px;
}

.auth-eye-btn {
  position: absolute;
  right: 6px;
  width: 30px;
  height: 30px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--icon-color);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  transition: color 0.14s ease, background-color 0.14s ease;
}

.auth-eye-btn:hover {
  color: var(--icon-hover);
  background: var(--bg-hover);
}

.auth-eye-btn svg {
  width: 17px;
  height: 17px;
}

.auth-captcha-row {
  display: flex;
  align-items: center;
  gap: 10px;
}

.auth-captcha-input {
  flex: 1;
  min-width: 0;
  letter-spacing: 2px;
  text-transform: uppercase;
}

.auth-captcha-box {
  width: 122px;
  height: 42px;
  padding: 0;
  border: 1px solid var(--border-strong);
  border-radius: 8px;
  background: var(--bg-input);
  overflow: hidden;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  flex-shrink: 0;
  transition: opacity 0.15s ease, border-color 0.15s ease;
}

.auth-captcha-box:hover:not(:disabled) {
  border-color: var(--text-secondary);
  opacity: 0.92;
}

.auth-captcha-box:disabled {
  cursor: wait;
  opacity: 0.65;
}

.auth-captcha-img {
  width: 120px;
  height: 42px;
  display: block;
}

.auth-captcha-loading {
  font-size: 12px;
  color: var(--text-secondary);
}

.auth-remember-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.auth-remember-label {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 12.5px;
  color: var(--text-secondary);
  cursor: pointer;
  user-select: none;
}

.auth-guest-link {
  padding: 0;
  border: none;
  background: transparent;
  color: var(--text-secondary);
  font-size: 12.5px;
  line-height: 1.4;
  cursor: pointer;
  text-decoration: underline;
  text-underline-offset: 3px;
  user-select: none;
}

.auth-guest-link:hover:not(:disabled) {
  color: var(--text-primary);
}

.auth-guest-link:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.auth-remember-checkbox {
  width: 15px;
  height: 15px;
  margin: 0;
  accent-color: var(--solid-bg);
  cursor: pointer;
}

.auth-error-msg {
  margin: 0;
  padding: 8px 11px;
  border-radius: 8px;
  background: rgba(201, 88, 79, 0.12);
  border: 1px solid rgba(201, 88, 79, 0.35);
  color: var(--check-accent);
  font-size: 12.5px;
  line-height: 1.45;
}

.auth-submit-btn {
  height: 42px;
  margin-top: 2px;
  font-family: 'XiangqiZhuokai', 'STKaiti', 'KaiTi', 'Kaiti SC', serif;
  font-size: 18px;
  font-weight: 600;
  letter-spacing: 0.16em;
  text-indent: 0.16em;
}

@media (max-width: 480px) {
  .auth-card {
    padding: 20px 18px 18px;
  }
}
</style>
