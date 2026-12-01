import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, apiRequest, fieldIssuesOf, NETWORK_ERROR_CODE, setCsrfToken, UNEXPECTED_RESPONSE_CODE } from "@/lib/api";
import { errorResponse, jsonResponse, mockFetch } from "../support/render";

afterEach(() => {
  setCsrfToken(null);
  vi.unstubAllGlobals();
});

describe("apiRequest", () => {
  it("sends same-origin JSON with cookies and returns the body", async () => {
    const calls = mockFetch(jsonResponse(200, { ok: true }));

    const result = await apiRequest<{ ok: boolean }>("POST", "/auth/v1/login", { username: "a" });

    expect(result).toEqual({ ok: true });
    expect(calls[0].url).toBe("/auth/v1/login");
    expect(calls[0].method).toBe("POST");
    expect(calls[0].headers["Content-Type"]).toBe("application/json");
    expect(calls[0].body).toEqual({ username: "a" });
    const init = vi.mocked(fetch).mock.calls[0][1] as RequestInit;
    expect(init.credentials).toBe("include");
    expect(init.signal).toBeDefined();
  });

  it("adds the CSRF token to state-changing requests only", async () => {
    setCsrfToken("synthetic-csrf");
    const calls = mockFetch(jsonResponse(200, {}), jsonResponse(200, {}));

    await apiRequest("GET", "/auth/v1/session");
    await apiRequest("DELETE", "/api/v1/admin/users/x");

    expect(calls[0].headers["X-CSRF-Token"]).toBeUndefined();
    expect(calls[1].headers["X-CSRF-Token"]).toBe("synthetic-csrf");
  });

  it("returns undefined for 204 responses", async () => {
    mockFetch(new Response(null, { status: 204 }));

    await expect(apiRequest("POST", "/auth/v1/logout")).resolves.toBeUndefined();
  });

  it("turns error envelopes into ApiError with field issues", async () => {
    mockFetch(errorResponse(400, "request.validation_failed", [{ field: "password", code: "too_short" }]));

    const error = await apiRequest("POST", "/auth/v1/setup", {}).catch((caught: unknown) => caught);

    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).status).toBe(400);
    expect((error as ApiError).code).toBe("request.validation_failed");
    expect(fieldIssuesOf(error)).toEqual({ password: "too_short" });
  });

  it("reports an unreachable server as a network error", async () => {
    vi.spyOn(console, "warn").mockImplementation(() => {});
    vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new TypeError("Failed to fetch")));

    await expect(apiRequest("GET", "/auth/v1/session")).rejects.toMatchObject({ code: NETWORK_ERROR_CODE, status: 0 });
  });

  it("reports non-JSON and unknown error bodies as unexpected responses", async () => {
    vi.spyOn(console, "warn").mockImplementation(() => {});
    mockFetch(new Response("<html>proxy error</html>", { status: 502 }), jsonResponse(500, { message: "odd" }));

    await expect(apiRequest("GET", "/auth/v1/session")).rejects.toMatchObject({ code: UNEXPECTED_RESPONSE_CODE });
    await expect(apiRequest("GET", "/auth/v1/session")).rejects.toMatchObject({ code: UNEXPECTED_RESPONSE_CODE });
  });

  it("refuses to call anything but the backend routes", async () => {
    const calls = mockFetch();

    await expect(apiRequest("GET", "https://evil.example/steal")).rejects.toThrow("non-API path");
    await expect(apiRequest("GET", "/login")).rejects.toThrow("non-API path");
    expect(calls).toHaveLength(0);
  });
});

describe("fieldIssuesOf", () => {
  it("returns an empty object for other errors", () => {
    expect(fieldIssuesOf(new Error("x"))).toEqual({});
  });
});
