/**
 * HTTP authentication client wrapping gateway captcha, registration, login,
 * and password-protected guest-upgrade endpoints.
 *
 * Wire DTO properties intentionally keep snake_case to match the Go gateway
 * JSON payload schema.
 */

const AUTH_CAPTCHA_ENDPOINT = '/api/auth/captcha';
const AUTH_REGISTER_ENDPOINT = '/api/auth/register';
const AUTH_LOGIN_ENDPOINT = '/api/auth/login';
const AUTH_UPGRADE_GUEST_ENDPOINT = '/api/auth/upgrade-guest';

const DEFAULT_AUTH_ERROR_MESSAGE = '认证请求失败，请稍后重试';

/** Response returned by `GET /api/auth/captcha`. */
export interface CaptchaResponse {
  readonly captcha_id: string;
  readonly image: string;
}

/** Response returned by HTTP auth register, login, and guest-upgrade endpoints. */
export interface AuthResponse {
  readonly token: string;
  readonly uid: number;
  readonly username?: string;
  readonly nickname: string;
  readonly avatar_id?: string;
  readonly elo: number;
  readonly is_guest: boolean;
}

/** Payload sent to `POST /api/auth/register`. */
export interface RegisterRequest {
  readonly username: string;
  readonly nickname?: string;
  readonly password: string;
  readonly captcha_id: string;
  readonly captcha_code: string;
}

/** Payload sent to `POST /api/auth/login`. */
export interface LoginRequest {
  readonly username: string;
  readonly password: string;
  readonly captcha_id: string;
  readonly captcha_code: string;
  readonly remember_me?: boolean;
}

/** Payload sent to `POST /api/auth/upgrade-guest`. */
export interface UpgradeGuestRequest {
  readonly username: string;
  readonly nickname?: string;
  readonly password: string;
  readonly captcha_id: string;
  readonly captcha_code: string;
}

interface AuthErrorPayload {
  readonly error?: string;
}

/** Typed HTTP error thrown when an auth endpoint responds with a non-2xx status. */
export class AuthApiError extends Error {
  readonly status: number;

  constructor(message: string, status: number) {
    super(message);
    this.name = 'AuthApiError';
    this.status = status;
  }
}

async function parseJsonResponse<T>(resp: Response): Promise<T> {
  const text = await resp.text();
  let parsed: unknown = null;
  if (text.trim().length > 0) {
    try {
      parsed = JSON.parse(text) as unknown;
    } catch {
      parsed = null;
    }
  }
  if (!resp.ok) {
    const errPayload = parsed as AuthErrorPayload | null;
    const msg =
      errPayload && typeof errPayload.error === 'string' && errPayload.error.trim().length > 0
        ? errPayload.error.trim()
        : DEFAULT_AUTH_ERROR_MESSAGE;
    throw new AuthApiError(msg, resp.status);
  }
  if (parsed === null || typeof parsed !== 'object') {
    throw new AuthApiError(DEFAULT_AUTH_ERROR_MESSAGE, resp.status);
  }
  return parsed as T;
}

/** Fetches a fresh one-time SVG graphic captcha from the gateway. */
export async function fetchAuthCaptcha(): Promise<CaptchaResponse> {
  const resp = await fetch(AUTH_CAPTCHA_ENDPOINT, {
    method: 'GET',
    cache: 'no-store',
  });
  return parseJsonResponse<CaptchaResponse>(resp);
}

/** Registers a new password-protected formal account. */
export async function registerAccount(req: RegisterRequest): Promise<AuthResponse> {
  const resp = await fetch(AUTH_REGISTER_ENDPOINT, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
  return parseJsonResponse<AuthResponse>(resp);
}

/** Authenticates an existing account by username/nickname and password. */
export async function loginAccount(req: LoginRequest): Promise<AuthResponse> {
  const resp = await fetch(AUTH_LOGIN_ENDPOINT, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  });
  return parseJsonResponse<AuthResponse>(resp);
}

/** Upgrades the current guest JWT account in-place with username and password. */
export async function upgradeGuestAccount(
  guestToken: string,
  req: UpgradeGuestRequest,
): Promise<AuthResponse> {
  const resp = await fetch(AUTH_UPGRADE_GUEST_ENDPOINT, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${guestToken}`,
    },
    body: JSON.stringify(req),
  });
  return parseJsonResponse<AuthResponse>(resp);
}
