import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { SecuritySettings } from "@/components/security/security-settings";
import type { AccountSession, Passkey } from "@/lib/api-types";
import { jsonResponse, mockFetchWith, renderWithIntl, type FetchCall } from "../../support/render";

vi.mock("@simplewebauthn/browser", () => ({
  browserSupportsWebAuthn: () => true,
  startRegistration: vi.fn(),
  startAuthentication: vi.fn(),
}));

const PHONE: Passkey = { id: "p1", name: "Handy", createdAt: "2026-12-01T09:00:00Z", lastUsedAt: "2026-12-02T08:00:00Z" };
const KEY: Passkey = { id: "p2", name: "", createdAt: "2026-12-01T10:00:00Z", lastUsedAt: null };
const HERE: AccountSession = {
  id: "s1",
  device: "chrome/windows",
  createdAt: "2026-12-02T08:00:00Z",
  lastSeenAt: "2026-12-02T09:00:00Z",
  verified: true,
  current: true,
};
const LAPTOP: AccountSession = { ...HERE, id: "s2", device: "firefox/linux", current: false };
const TABLET: AccountSession = { ...HERE, id: "s3", device: "safari/ios", current: false, verified: false };

type Backend = { passkeys: Passkey[]; sessions: AccountSession[]; unused: number };

/** A small in-memory backend for the account routes. */
function serve(backend: Backend): FetchCall[] {
  return mockFetchWith((call) => {
    const key = `${call.method} ${call.url}`;
    if (key === "GET /api/v1/account/passkeys") {
      return jsonResponse(200, { items: backend.passkeys });
    }
    if (key === "GET /api/v1/account/sessions") {
      return jsonResponse(200, { items: backend.sessions });
    }
    if (key === "GET /api/v1/account/recovery-codes") {
      return jsonResponse(200, { unused: backend.unused });
    }
    if (key === "POST /api/v1/account/recovery-codes") {
      backend.unused = 10;
      return jsonResponse(200, { recoveryCodes: ["NEWW-CODE-AAAA-BBBB"] });
    }
    if (call.method === "DELETE" && call.url.startsWith("/api/v1/account/passkeys/")) {
      backend.passkeys = backend.passkeys.filter((passkey) => !call.url.endsWith(`/${passkey.id}`));
      return jsonResponse(204, null);
    }
    if (call.method === "DELETE" && call.url.startsWith("/api/v1/account/sessions/")) {
      backend.sessions = backend.sessions.filter((session) => !call.url.endsWith(`/${session.id}`));
      return jsonResponse(204, null);
    }
    if (key === "POST /api/v1/account/sessions/revoke-others") {
      const revoked = backend.sessions.filter((session) => !session.current).length;
      backend.sessions = backend.sessions.filter((session) => session.current);
      return jsonResponse(200, { revoked });
    }
    throw new Error(`Unexpected request ${key}`);
  });
}

describe("SecuritySettings", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("lists passkeys and removes one after a second click, but never offers removing the last", async () => {
    const calls = serve({ passkeys: [PHONE, KEY], sessions: [HERE], unused: 10 });
    const user = userEvent.setup();
    renderWithIntl(<SecuritySettings />);

    expect(await screen.findByText("Handy")).toBeInTheDocument();
    expect(screen.getByText(de.security.passkeys.unnamed)).toBeInTheDocument();
    expect(screen.getByText(de.security.passkeys.neverUsed, { exact: false })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: `${de.security.passkeys.unnamed} entfernen` }));
    await user.click(screen.getByRole("button", { name: de.security.passkeys.confirmRemove }));

    await waitFor(() => expect(screen.queryByText(de.security.passkeys.unnamed)).not.toBeInTheDocument());
    expect(calls.some((call) => call.method === "DELETE" && call.url === "/api/v1/account/passkeys/p2")).toBe(true);
    expect(screen.queryByRole("button", { name: "Handy entfernen" })).not.toBeInTheDocument();
    expect(screen.getByText(de.security.passkeys.onlyOne)).toBeInTheDocument();
  });

  it("shows the sessions with translated devices and ends another one", async () => {
    const calls = serve({ passkeys: [PHONE], sessions: [HERE, LAPTOP, TABLET], unused: 10 });
    const user = userEvent.setup();
    renderWithIntl(<SecuritySettings />);

    const sessions = await screen.findByRole("region", { name: de.security.sessions.title });
    expect(await within(sessions).findByText("Chrome auf Windows")).toBeInTheDocument();
    expect(within(sessions).getByText(de.security.sessions.current)).toBeInTheDocument();
    expect(within(sessions).getByText(de.security.sessions.pending)).toBeInTheDocument();

    await user.click(within(sessions).getByRole("button", { name: "Sitzung Firefox auf Linux beenden" }));

    await waitFor(() => expect(within(sessions).queryByText("Firefox auf Linux")).not.toBeInTheDocument());
    expect(calls.some((call) => call.method === "DELETE" && call.url === "/api/v1/account/sessions/s2")).toBe(true);
  });

  it("ends all other sessions at once", async () => {
    serve({ passkeys: [PHONE], sessions: [HERE, LAPTOP, TABLET], unused: 10 });
    const user = userEvent.setup();
    renderWithIntl(<SecuritySettings />);

    await user.click(await screen.findByRole("button", { name: de.security.sessions.endOthers }));

    expect(await screen.findByText("2 Sitzungen wurden beendet.")).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByText("Safari auf iOS")).not.toBeInTheDocument());
  });

  it("warns about few recovery codes and shows new codes once after confirming", async () => {
    serve({ passkeys: [PHONE], sessions: [HERE], unused: 2 });
    const user = userEvent.setup();
    renderWithIntl(<SecuritySettings />);

    expect(await screen.findByText("Noch 2 Codes übrig.")).toBeInTheDocument();
    expect(screen.getByText(de.security.recoveryCodes.fewLeft)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: de.security.recoveryCodes.renew }));
    expect(screen.getByText(de.security.recoveryCodes.confirmQuestion)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: de.security.recoveryCodes.confirmRenew }));

    expect(await screen.findByText("NEWW-CODE-AAAA-BBBB")).toBeInTheDocument();
    await user.click(screen.getByLabelText(de.recoveryCodes.confirm));
    await user.click(screen.getByRole("button", { name: de.security.recoveryCodes.done }));

    expect(await screen.findByText("Noch 10 Codes übrig.")).toBeInTheDocument();
    expect(screen.queryByText("NEWW-CODE-AAAA-BBBB")).not.toBeInTheDocument();
  });
});
