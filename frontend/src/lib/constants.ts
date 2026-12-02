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
  adminUsers: "/admin/users",
} as const;

/** Backend endpoints, reached same-origin through the Next.js rewrites. */
export const API = {
  setup: "/auth/v1/setup",
  login: "/auth/v1/login",
  logout: "/auth/v1/logout",
  session: "/auth/v1/session",
  password: "/auth/v1/password",
  users: "/api/v1/admin/users",
} as const;
