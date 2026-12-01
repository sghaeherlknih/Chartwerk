// @vitest-environment node
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { jsonResponse } from "../support/render";

const cookieJar = vi.hoisted(() => ({ value: undefined as string | undefined }));

// Next.js request APIs only work inside a real request; the test provides the session cookie.
vi.mock("server-only", () => ({}));
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) => (name === "__Host-session" && cookieJar.value ? { value: cookieJar.value } : undefined),
  }),
}));
vi.mock("next/server", () => ({ connection: async () => undefined }));
vi.mock("react", async (importOriginal) => ({
  ...(await importOriginal<typeof import("react")>()),
  // React's request cache only exists inside a server render; run the function directly.
  cache: <T,>(fn: T): T => fn,
}));

const { BackendUnavailableError, getSession, getSetupStatus } = await import("@/lib/api.server");

describe("api.server", () => {
  beforeEach(() => {
    cookieJar.value = undefined;
    vi.stubEnv("API_INTERNAL_URL", "http://backend.internal:3100");
    vi.spyOn(console, "error").mockImplementation(() => {});
  });

  afterEach(() => {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
  });

  it("returns no session without calling the backend when there is no cookie", async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);

    expect(await getSession()).toBeNull();
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("forwards only the session cookie to the internal backend", async () => {
    cookieJar.value = "synthetic-token";
    const session = { user: { id: "1", username: "admin", role: "admin", mustChangePassword: false }, csrfToken: "c" };
    const fetchMock = vi.fn().mockResolvedValue(jsonResponse(200, session));
    vi.stubGlobal("fetch", fetchMock);

    expect(await getSession()).toEqual(session);
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe("http://backend.internal:3100/auth/v1/session");
    const headers = init.headers as Record<string, string>;
    expect(headers.Cookie).toBe("__Host-session=synthetic-token");
    expect(headers["X-Request-ID"]).toMatch(/^[0-9a-f-]{36}$/);
  });

  it("treats a rejected session as signed out", async () => {
    cookieJar.value = "expired-token";
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse(401, { error: { code: "auth.unauthenticated" } })));

    expect(await getSession()).toBeNull();
  });

  it("raises BackendUnavailableError and logs when the backend is down", async () => {
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("fetch failed")));

    await expect(getSetupStatus()).rejects.toBeInstanceOf(BackendUnavailableError);
    const logged = String(vi.mocked(console.error).mock.calls[0][0]);
    expect(JSON.parse(logged)).toMatchObject({ severity: "ERROR", event: "backend.request_failed", path: "/auth/v1/setup" });
  });

  it("raises BackendUnavailableError on unexpected statuses", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(jsonResponse(500, { error: { code: "internal.error" } })));

    await expect(getSetupStatus()).rejects.toBeInstanceOf(BackendUnavailableError);
  });
});
