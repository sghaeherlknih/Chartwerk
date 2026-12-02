/**
 * Central constants shared by the frontend. Values that mirror backend rules (password length,
 * username format) are hints for the UI only; the backend validates every request itself.
 */

/** Session cookie set by the backend (HttpOnly; the browser sends it, scripts cannot read it). */
export const SESSION_COOKIE_NAME = "__Host-session";

/** Header that carries the CSRF token on state-changing requests. */
export const CSRF_HEADER = "X-CSRF-Token";

/** Correlation header understood by the backend. */
export const REQUEST_ID_HEADER = "X-Request-ID";

/** Upper bound for any request to the backend, so the UI never waits forever. */
export const API_TIMEOUT_MS = 15_000;

export const PASSWORD_MIN_LENGTH = 12;
export const PASSWORD_MAX_LENGTH = 128;
export const USERNAME_MAX_LENGTH = 32;

/** Rows per page in the user management table. */
export const USERS_PAGE_SIZE = 25;

/** Length of passwords generated in the browser for new accounts. */
export const GENERATED_PASSWORD_LENGTH = 16;

/** Same bound as the backend, so the name field stops early. */
export const PASSKEY_NAME_MAX_LENGTH = 64;

/** Longest input the recovery code field takes: 16 characters plus separators and spaces. */
export const RECOVERY_CODE_INPUT_MAX_LENGTH = 40;

/** From this many unused recovery codes down, the security page suggests new ones. */
export const FEW_RECOVERY_CODES_LEFT = 3;

export const ROLE_ADMIN = "admin";
export const ROLE_USER = "user";

/** Pages of the app. */
export const ROUTES = {
  home: "/",
  screener: "/screener",
  notifications: "/notifications",
  login: "/login",
  setup: "/setup",
  password: "/password",
  /** Second sign-in step: enroll or confirm a passkey, or use a recovery code. */
  passkey: "/passkey",
  security: "/security",
  adminUsers: "/admin/users",
} as const;

/** Backend endpoints, reached same-origin through the Next.js rewrites. */
export const API = {
  setup: "/auth/v1/setup",
  login: "/auth/v1/login",
  logout: "/auth/v1/logout",
  session: "/auth/v1/session",
  password: "/auth/v1/password",
  passkeyEnrollBegin: "/auth/v1/passkeys/enroll/begin",
  passkeyEnrollFinish: "/auth/v1/passkeys/enroll/finish",
  passkeyVerifyBegin: "/auth/v1/passkeys/verify/begin",
  passkeyVerifyFinish: "/auth/v1/passkeys/verify/finish",
  recovery: "/auth/v1/recovery",
  accountPasskeys: "/api/v1/account/passkeys",
  accountPasskeysBegin: "/api/v1/account/passkeys/begin",
  accountPasskeysFinish: "/api/v1/account/passkeys/finish",
  accountRecoveryCodes: "/api/v1/account/recovery-codes",
  accountSessions: "/api/v1/account/sessions",
  accountRevokeOtherSessions: "/api/v1/account/sessions/revoke-others",
  users: "/api/v1/admin/users",
} as const;
