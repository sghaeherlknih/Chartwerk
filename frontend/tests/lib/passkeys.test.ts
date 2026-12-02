import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError, setCsrfToken } from "@/lib/api";
import type { SessionResponse } from "@/lib/api-types";
import {
  addPasskey,
  confirmWithPasskey,
  enrollPasskey,
  nextRouteFor,
  promptErrorCode,
  redeemRecoveryCode,
} from "@/lib/passkeys";
import { jsonResponse, mockFetch } from "../support/render";

const browser = vi.hoisted(() => ({
  supported: true,
  startRegistration: vi.fn(),
  startAuthentication: vi.fn(),
}));
vi.mock("@simplewebauthn/browser", () => ({
  browserSupportsWebAuthn: () => browser.supported,
  startRegistration: browser.startRegistration,
  startAuthentication: browser.startAuthentication,
}));

const USER = { id: "1", username: "alice", role: "user" as const, mustChangePassword: false };

function session(overrides: Partial<SessionResponse> = {}): SessionResponse {
  return { user: USER, csrfToken: "next-csrf", secondFactor: "complete", ...overrides };
}

function domError(name: string): Error {
  const error = new Error("synthetic browser message");
  error.name = name;
  return error;
}

describe("passkeys", () => {
  beforeEach(() => {
    browser.supported = true;
    browser.startRegistration.mockReset();
    browser.startAuthentication.mockReset();
    setCsrfToken("password-step-csrf");
  });

  afterEach(() => {
    setCsrfToken(null);
    vi.unstubAllGlobals();
  });

  it("routes a session to the passkey step first, then to a forced password change", () => {
    expect(nextRouteFor(session({ secondFactor: "enroll" }))).toBe("/passkey");
    expect(nextRouteFor(session({ secondFactor: "verify", user: { ...USER, mustChangePassword: true } }))).toBe("/passkey");
    expect(nextRouteFor(session({ user: { ...USER, mustChangePassword: true } }))).toBe("/password");
    expect(nextRouteFor(session())).toBe("/");
  });

  it("enrolls the first passkey with the device's answer and switches to the new session's token", async () => {
    const calls = mockFetch(
      jsonResponse(200, { publicKey: { challenge: "challenge-1" } }),
      jsonResponse(200, { session: session(), recoveryCodes: ["AAAA-BBBB-CCCC-DDDD"] }),
      jsonResponse(200, []),
    );
    browser.startRegistration.mockResolvedValue({ id: "credential-1" });

    const enrollment = await enrollPasskey();

    expect(browser.startRegistration).toHaveBeenCalledWith({ optionsJSON: { challenge: "challenge-1" } });
    expect(calls[0]).toMatchObject({ url: "/auth/v1/passkeys/enroll/begin", method: "POST" });
    expect(calls[0].headers["X-CSRF-Token"]).toBe("password-step-csrf");
    expect(calls[1]).toMatchObject({ url: "/auth/v1/passkeys/enroll/finish", body: { id: "credential-1" } });
    expect(enrollment.recoveryCodes).toEqual(["AAAA-BBBB-CCCC-DDDD"]);

    await addPasskey("x").catch(() => undefined);
    expect(calls[2].headers["X-CSRF-Token"]).toBe("next-csrf");
  });

  it("refuses an enrollment answer without recovery codes", async () => {
    mockFetch(jsonResponse(200, { publicKey: { challenge: "c" } }), jsonResponse(200, { session: session(), recoveryCodes: [] }));
    browser.startRegistration.mockResolvedValue({ id: "credential-1" });

    await expect(enrollPasskey()).rejects.toMatchObject({ code: "network.unexpected_response" });
  });

  it("confirms a sign-in with the enrolled passkey", async () => {
    const calls = mockFetch(jsonResponse(200, { publicKey: { challenge: "challenge-2" } }), jsonResponse(200, session()));
    browser.startAuthentication.mockResolvedValue({ id: "credential-1", response: {} });

    const result = await confirmWithPasskey();

    expect(browser.startAuthentication).toHaveBeenCalledWith({ optionsJSON: { challenge: "challenge-2" } });
    expect(calls.map((call) => call.url)).toEqual(["/auth/v1/passkeys/verify/begin", "/auth/v1/passkeys/verify/finish"]);
    expect(result.secondFactor).toBe("complete");
  });

  it("redeems a recovery code", async () => {
    const calls = mockFetch(jsonResponse(200, session()));

    await redeemRecoveryCode("aaaa bbbb cccc dddd");

    expect(calls[0]).toMatchObject({ url: "/auth/v1/recovery", body: { code: "aaaa bbbb cccc dddd" } });
  });

  it("adds a named passkey to a complete sign-in", async () => {
    const calls = mockFetch(
      jsonResponse(200, { publicKey: { challenge: "c" } }),
      jsonResponse(201, { id: "p2", name: "YubiKey", createdAt: "2026-12-02T09:00:00Z", lastUsedAt: null }),
    );
    browser.startRegistration.mockResolvedValue({ id: "credential-2" });

    const added = await addPasskey("YubiKey");

    expect(calls[0]).toMatchObject({ url: "/api/v1/account/passkeys/begin", body: { name: "YubiKey" } });
    expect(calls[1]).toMatchObject({ url: "/api/v1/account/passkeys/finish", body: { id: "credential-2" } });
    expect(added.name).toBe("YubiKey");
  });

  it("stops before the backend when the browser has no passkey support", async () => {
    browser.supported = false;
    const calls = mockFetch();

    await expect(enrollPasskey()).rejects.toMatchObject({ code: "webauthn.unsupported" });
    expect(calls).toHaveLength(0);
  });

  it("turns a dismissed prompt into a code and never passes the browser's message on", async () => {
    mockFetch(jsonResponse(200, { publicKey: { challenge: "c" } }));
    browser.startAuthentication.mockRejectedValue(domError("NotAllowedError"));

    const error = await confirmWithPasskey().catch((caught: unknown) => caught);

    expect(error).toBeInstanceOf(ApiError);
    expect((error as ApiError).code).toBe("webauthn.cancelled");
    expect((error as ApiError).message).not.toContain("synthetic browser message");
  });

  it("maps every prompt failure to a known code", () => {
    expect(promptErrorCode(domError("AbortError"))).toBe("webauthn.cancelled");
    expect(promptErrorCode(domError("InvalidStateError"))).toBe("webauthn.already_on_device");
    expect(promptErrorCode(domError("NotSupportedError"))).toBe("webauthn.unsupported");
    expect(promptErrorCode(domError("SecurityError"))).toBe("webauthn.wrong_address");
    expect(promptErrorCode(domError("UnknownError"))).toBe("webauthn.failed");
    expect(promptErrorCode("not an error")).toBe("webauthn.failed");
  });
});
