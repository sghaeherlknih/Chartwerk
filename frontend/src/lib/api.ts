/**
 * Browser-side client for the backend. Requests go same-origin to `/api/*` and `/auth/*`, which
 * the Next.js rewrites forward to the backend; the session cookie travels automatically and the
 * CSRF token is added to every state-changing request.
 */
import type { ErrorEnvelope } from "./api-types";
import { API_TIMEOUT_MS, CSRF_HEADER } from "./constants";

export type HttpMethod = "GET" | "POST" | "PUT" | "PATCH" | "DELETE";

/** Field name -> issue code, as returned by the backend for validation errors. */
export type FieldIssues = Record<string, string>;

/** Error codes produced in the browser (the backend's codes come from the response). */
export const NETWORK_ERROR_CODE = "network.unavailable";
export const UNEXPECTED_RESPONSE_CODE = "network.unexpected_response";

const ALLOWED_PREFIXES = ["/api/", "/auth/"];

/** A failed backend request with its stable error code. */
export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly fields: FieldIssues;
  readonly requestId?: string;

  constructor(status: number, code: string, fields: FieldIssues = {}, requestId?: string) {
    super(`API request failed with ${code}`);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.fields = fields;
    this.requestId = requestId;
  }
}

let csrfToken: string | null = null;

/** Stores the CSRF token of the current session for later state-changing requests. */
export function setCsrfToken(token: string | null): void {
  csrfToken = token;
}

/**
 * Sends a JSON request to the backend and returns the parsed response body.
 *
 * @throws ApiError with the backend's code, or NETWORK_ERROR_CODE when the server is unreachable
 *   or does not answer within API_TIMEOUT_MS.
 */
export async function apiRequest<T>(method: HttpMethod, path: string, body?: unknown): Promise<T> {
  if (!ALLOWED_PREFIXES.some((prefix) => path.startsWith(prefix))) {
    throw new Error(`Refusing to call a non-API path: ${path}`);
  }
  const response = await send(method, path, body);
  if (response.status === 204) {
    return undefined as T;
  }
  const payload: unknown = await readJson(response);
  if (!response.ok) {
    throw toApiError(response.status, payload);
  }
  return payload as T;
}

/** Returns the field issues of a validation error, or an empty object for other errors. */
export function fieldIssuesOf(error: unknown): FieldIssues {
  return error instanceof ApiError ? error.fields : {};
}

async function send(method: HttpMethod, path: string, body: unknown): Promise<Response> {
  const headers: Record<string, string> = { Accept: "application/json" };
  if (body !== undefined) {
    headers["Content-Type"] = "application/json";
  }
  if (method !== "GET" && csrfToken) {
    headers[CSRF_HEADER] = csrfToken;
  }
  try {
    return await fetch(path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: "include",
      cache: "no-store",
      signal: AbortSignal.timeout(API_TIMEOUT_MS),
    });
  } catch (error) {
    console.warn("Backend request failed before a response arrived", { method, path, error });
    throw new ApiError(0, NETWORK_ERROR_CODE);
  }
}

async function readJson(response: Response): Promise<unknown> {
  try {
    return await response.json();
  } catch (error) {
    console.warn("Backend response is not JSON", { status: response.status, error });
    throw new ApiError(response.status, UNEXPECTED_RESPONSE_CODE);
  }
}

function toApiError(status: number, payload: unknown): ApiError {
  if (!isErrorEnvelope(payload)) {
    return new ApiError(status, UNEXPECTED_RESPONSE_CODE);
  }
  const fields: FieldIssues = {};
  for (const issue of payload.error.fields ?? []) {
    fields[issue.field] = issue.code;
  }
  return new ApiError(status, payload.error.code, fields, payload.error.requestId);
}

function isErrorEnvelope(payload: unknown): payload is ErrorEnvelope {
  if (typeof payload !== "object" || payload === null || !("error" in payload)) {
    return false;
  }
  const error = (payload as { error: unknown }).error;
  return typeof error === "object" && error !== null && typeof (error as { code?: unknown }).code === "string";
}
