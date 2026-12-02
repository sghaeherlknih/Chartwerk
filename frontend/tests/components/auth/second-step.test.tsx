import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { SecondStep } from "@/components/auth/second-step";
import { setCsrfToken } from "@/lib/api";
import { errorResponse, jsonResponse, mockFetch, renderWithIntl } from "../../support/render";

const router = vi.hoisted(() => ({ replace: vi.fn(), refresh: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => router }));

const browser = vi.hoisted(() => ({ startRegistration: vi.fn(), startAuthentication: vi.fn() }));
vi.mock("@simplewebauthn/browser", () => ({
  browserSupportsWebAuthn: () => true,
  startRegistration: browser.startRegistration,
  startAuthentication: browser.startAuthentication,
}));

const USER = { id: "1", username: "alice", role: "user" as const, mustChangePassword: false };
const CODES = ["AAAA-BBBB-CCCC-DDDD", "EEEE-FFFF-GGGG-HHHH"];

function complete(mustChangePassword = false) {
  return { user: { ...USER, mustChangePassword }, csrfToken: "full-csrf", secondFactor: "complete" };
}

describe("SecondStep", () => {
  beforeEach(() => {
    router.replace.mockReset();
    router.refresh.mockReset();
    browser.startRegistration.mockReset();
    browser.startAuthentication.mockReset();
  });

  afterEach(() => {
    setCsrfToken(null);
    vi.unstubAllGlobals();
  });

  it("enrolls the first passkey and shows the recovery codes until the user confirms saving them", async () => {
    const calls = mockFetch(
      jsonResponse(200, { publicKey: { challenge: "c" } }),
      jsonResponse(200, { session: complete(true), recoveryCodes: CODES }),
    );
    browser.startRegistration.mockResolvedValue({ id: "credential-1" });
    const user = userEvent.setup();
    renderWithIntl(<SecondStep username="alice" secondFactor="enroll" csrfToken="step-csrf" />);

    expect(screen.queryByRole("button", { name: de.secondStep.useRecoveryCode })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: de.secondStep.enrollSubmit }));

    const list = await screen.findByRole("list", { name: de.recoveryCodes.listLabel });
    expect(list).toHaveTextContent(CODES[0]);
    expect(calls[0].headers["X-CSRF-Token"]).toBe("step-csrf");
    const next = screen.getByRole("button", { name: de.recoveryCodes.continue });
    expect(next).toBeDisabled();
    expect(router.replace).not.toHaveBeenCalled();

    await user.click(screen.getByLabelText(de.recoveryCodes.confirm));
    await user.click(next);

    expect(router.replace).toHaveBeenCalledWith("/password");
  });

  it("confirms a later sign-in with the passkey", async () => {
    mockFetch(jsonResponse(200, { publicKey: { challenge: "c" } }), jsonResponse(200, complete()));
    browser.startAuthentication.mockResolvedValue({ id: "credential-1" });
    const user = userEvent.setup();
    renderWithIntl(<SecondStep username="alice" secondFactor="verify" csrfToken="step-csrf" />);

    await user.click(screen.getByRole("button", { name: de.secondStep.verifySubmit }));

    await waitFor(() => expect(router.replace).toHaveBeenCalledWith("/"));
    expect(router.refresh).toHaveBeenCalled();
  });

  it("explains a cancelled prompt and lets the user try again", async () => {
    mockFetch(jsonResponse(200, { publicKey: { challenge: "c" } }));
    const cancelled = new Error("synthetic");
    cancelled.name = "NotAllowedError";
    browser.startAuthentication.mockRejectedValue(cancelled);
    const user = userEvent.setup();
    renderWithIntl(<SecondStep username="alice" secondFactor="verify" csrfToken="step-csrf" />);

    await user.click(screen.getByRole("button", { name: de.secondStep.verifySubmit }));

    expect(await screen.findByRole("alert")).toHaveTextContent(de.errors.webauthn.cancelled);
    expect(screen.getByRole("button", { name: de.secondStep.verifySubmit })).toBeEnabled();
  });

  it("signs in with a recovery code instead of the passkey", async () => {
    const calls = mockFetch(errorResponse(401, "auth.recovery_code_invalid"), jsonResponse(200, complete()));
    const user = userEvent.setup();
    renderWithIntl(<SecondStep username="alice" secondFactor="verify" csrfToken="step-csrf" />);

    await user.click(screen.getByRole("button", { name: de.secondStep.useRecoveryCode }));
    const field = screen.getByLabelText(de.secondStep.recoveryLabel);
    await user.type(field, "wrong-code");
    await user.click(screen.getByRole("button", { name: de.secondStep.recoverySubmit }));
    expect(await screen.findByRole("alert")).toHaveTextContent(de.errors.auth.recovery_code_invalid);

    await user.clear(field);
    await user.type(field, CODES[1]);
    await user.click(screen.getByRole("button", { name: de.secondStep.recoverySubmit }));

    await waitFor(() => expect(router.replace).toHaveBeenCalledWith("/"));
    expect(calls[1]).toMatchObject({ url: "/auth/v1/recovery", body: { code: CODES[1] } });
  });

  it("lets the user cancel and sign out", async () => {
    const calls = mockFetch(jsonResponse(204, null));
    const user = userEvent.setup();
    renderWithIntl(<SecondStep username="alice" secondFactor="enroll" csrfToken="step-csrf" />);

    await user.click(screen.getByRole("button", { name: de.secondStep.signOut }));

    await waitFor(() => expect(router.replace).toHaveBeenCalledWith("/login"));
    expect(calls[0]).toMatchObject({ url: "/auth/v1/logout", method: "POST" });
  });
});
