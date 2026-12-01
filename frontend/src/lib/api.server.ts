/**
 * Server-only access to the backend for Server Components (deployment.md).
 *
 * Every function awaits `cookies()` or `connection()` before calling the backend, so Next.js never
 * runs these calls during `next build`, when the backend is unreachable. The backend stays the
 * auth boundary: the session checks here only decide what to render or where to redirect.
 */
import "server-only";

import { cookies } from "next/headers";
import { connection } from "next/server";
import { cache } from "react";
import type { SessionResponse, SetupStatus } from "./api-types";
import { API, REQUEST_ID_HEADER, SESSION_COOKIE_NAME } from "./constants";
import { logServerEvent } from "./server-log";

const LOCAL_BACKEND_URL = "http://localhost:3100";
const SERVER_TIMEOUT_MS = 5_000;

/** Raised when the backend cannot be reached or answers unexpectedly. */
export class BackendUnavailableError extends Error {
  constructor(readonly requestId: string) {
    super("The backend is unavailable");
    this.name = "BackendUnavailableError";
  }
}

/**
 * Returns the signed-in user's session, or null when the browser has no valid session.
 * Cached per request, so a layout and its page share one backend call.
 * @throws BackendUnavailableError when the backend does not answer.
 */
export const getSession = cache(async (): Promise<SessionResponse | null> => {
  const cookieStore = await cookies();
  const sessionCookie = cookieStore.get(SESSION_COOKIE_NAME);
  if (!sessionCookie) {
    return null;
  }
  const response = await backendGet(API.session, `${SESSION_COOKIE_NAME}=${sessionCookie.value}`);
  if (response.status === 401) {
    return null;
  }
  return parseOk<SessionResponse>(response);
});

/**
 * Returns whether the one-time administrator setup is needed.
 * @throws BackendUnavailableError when the backend does not answer.
 */
export async function getSetupStatus(): Promise<SetupStatus> {
  await connection();
  return parseOk<SetupStatus>(await backendGet(API.setup));
}

type BackendResponse = { status: number; body: unknown; requestId: string };

async function backendGet(path: string, cookieHeader?: string): Promise<BackendResponse> {
  const requestId = crypto.randomUUID();
  const headers: Record<string, string> = { Accept: "application/json", [REQUEST_ID_HEADER]: requestId };
  if (cookieHeader) {
    headers.Cookie = cookieHeader;
  }
  try {
    const response = await fetch(backendBaseUrl() + path, {
      headers,
      cache: "no-store",
      signal: AbortSignal.timeout(SERVER_TIMEOUT_MS),
    });
    const body: unknown = response.status === 204 ? null : await response.json();
    return { status: response.status, body, requestId };
  } catch (error) {
    logServerEvent("ERROR", "backend.request_failed", "server-side backend request failed", {
      request_id: requestId,
      path,
      error: error instanceof Error ? error.name : "unknown",
    });
    throw new BackendUnavailableError(requestId);
  }
}

function parseOk<T>(response: BackendResponse): T {
  if (response.status < 200 || response.status >= 300) {
    logServerEvent("ERROR", "backend.unexpected_status", "backend answered with an unexpected status", {
      request_id: response.requestId,
      status: response.status,
    });
    throw new BackendUnavailableError(response.requestId);
  }
  return response.body as T;
}

function backendBaseUrl(): string {
  const configured = process.env.API_INTERNAL_URL?.trim();
  return (configured ? configured : LOCAL_BACKEND_URL).replace(/\/+$/, "");
}
