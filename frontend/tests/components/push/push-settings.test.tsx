import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { PushSettings } from "@/components/push/push-settings";
import { SessionProvider } from "@/components/session-provider";
import { readDeviceRecord, writeDeviceRecord } from "@/features/push/device";
import { device, fakeSubscription, installPushBrowser, SERVER_KEY, uninstallPushBrowser } from "../../support/push";
import { errorResponse, jsonResponse, mockFetchWith, renderWithIntl, type FetchCall } from "../../support/render";

const USER = { id: "11111111-1111-4111-8111-111111111111", username: "anna", role: "user" as const, mustChangePassword: false };

function renderSettings() {
  renderWithIntl(
    <SessionProvider session={{ user: USER, csrfToken: "synthetic-csrf", secondFactor: "complete" }}>
      <PushSettings />
    </SessionProvider>,
  );
  return userEvent.setup();
}

function backend(state: { enabled: boolean; subscriptions: ReturnType<typeof device>[] }, extra: (call: FetchCall) => Response | undefined = () => undefined): FetchCall[] {
  return mockFetchWith((call) => {
    const answer = extra(call);
    if (answer) return answer;
    if (call.method === "GET" && call.url === "/api/v1/push") return jsonResponse(200, { ...state, publicKey: state.enabled ? SERVER_KEY : undefined });
    throw new Error(`Unexpected request ${call.method} ${call.url}`);
  });
}

describe("PushSettings", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    uninstallPushBrowser();
  });

  it("explains when the server has no push key", async () => {
    installPushBrowser();
    backend({ enabled: false, subscriptions: [] });

    renderSettings();

    expect(await screen.findByText(/PUSH_VAPID_PRIVATE_KEY/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /einschalten/ })).not.toBeInTheDocument();
  });

  it("explains browsers without push", async () => {
    Object.defineProperty(window, "isSecureContext", { value: true, configurable: true });
    backend({ enabled: true, subscriptions: [] });

    renderSettings();

    expect(await screen.findByText("Dieser Browser kann keine Push-Benachrichtigungen empfangen.")).toBeInTheDocument();
  });

  it("treats a browser that refuses the service worker as one without push", async () => {
    const browser = installPushBrowser();
    browser.container.register.mockRejectedValue(new TypeError("An unknown error occurred when fetching the script."));
    vi.spyOn(console, "warn").mockImplementation(() => {});
    backend({ enabled: true, subscriptions: [] });

    renderSettings();

    expect(await screen.findByText("Dieser Browser kann keine Push-Benachrichtigungen empfangen.")).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("switches push on for this browser and registers it with the backend", async () => {
    const browser = installPushBrowser({ permission: "default" });
    const calls = backend({ enabled: true, subscriptions: [] }, (call) =>
      call.method === "POST" && call.url === "/api/v1/push/subscriptions" ? jsonResponse(201, device("d1", { label: "Browser" })) : undefined,
    );
    const user = renderSettings();

    await user.click(await screen.findByRole("button", { name: "Push auf diesem Gerät einschalten" }));

    expect(await screen.findByText("Push ist auf diesem Gerät eingeschaltet.")).toBeInTheDocument();
    expect(browser.pushManager.subscribe).toHaveBeenCalledWith({ userVisibleOnly: true, applicationServerKey: expect.any(Uint8Array) });
    const registered = calls.find((call) => call.method === "POST");
    expect(registered?.body).toMatchObject({ endpoint: "https://fcm.googleapis.com/fcm/send/new-device", keys: { p256dh: "synthetic-p256dh", auth: "synthetic-auth" } });
    expect(registered?.headers["X-CSRF-Token"]).toBe("synthetic-csrf");
    expect(readDeviceRecord()).toEqual({ userId: USER.id, id: "d1", alerts: true, orders: true });
  });

  it("lets the user choose topics, send a test and switch push off again", async () => {
    const subscription = fakeSubscription("https://fcm.googleapis.com/fcm/send/mine");
    installPushBrowser({ subscription });
    writeDeviceRecord({ userId: USER.id, id: "d1", alerts: true, orders: true });
    const calls = backend({ enabled: true, subscriptions: [device("d1", { label: "Pixel" })] }, (call) => {
      if (call.method === "PATCH") return jsonResponse(200, device("d1", { label: "Pixel", orders: false }));
      if (call.method === "POST" && call.url === "/api/v1/push/test") return jsonResponse(200, { delivered: 1, failed: 0, removed: 0 });
      if (call.method === "DELETE") return new Response(null, { status: 204 });
      return undefined;
    });
    const user = renderSettings();

    await user.click(await screen.findByRole("checkbox", { name: "Paper-Orders (ausgeführt oder abgelehnt)" }));
    await waitFor(() => expect(readDeviceRecord()?.orders).toBe(false));
    await user.click(screen.getByRole("button", { name: "Testnachricht senden" }));
    expect(await screen.findByText("An 1 Gerät zugestellt.")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Auf diesem Gerät ausschalten" }));

    expect(await screen.findByRole("button", { name: "Push auf diesem Gerät einschalten" })).toBeInTheDocument();
    expect(subscription.unsubscribe).toHaveBeenCalled();
    expect(calls.map((call) => `${call.method} ${call.url}`)).toEqual([
      "GET /api/v1/push",
      "PATCH /api/v1/push/subscriptions/d1",
      "POST /api/v1/push/test",
      "DELETE /api/v1/push/subscriptions/d1",
    ]);
    expect(calls[2].body).toEqual({ subscriptionId: "d1" });
    expect(readDeviceRecord()).toBeNull();
  });

  it("lists other devices and removes one", async () => {
    installPushBrowser();
    const calls = backend({ enabled: true, subscriptions: [device("d2", { label: "iPad · Safari", service: "apple", lastSuccessAt: "2026-12-02T08:00:00Z" })] }, (call) =>
      call.method === "DELETE" ? new Response(null, { status: 204 }) : undefined,
    );
    const user = renderSettings();

    const list = await screen.findByRole("list");
    expect(within(list).getByText("iPad · Safari", { selector: "p" })).toBeInTheDocument();
    expect(within(list).getByText(/Safari · Apple · Zuletzt zugestellt/)).toBeInTheDocument();
    await user.click(within(list).getByRole("button", { name: "iPad · Safari entfernen" }));

    expect(await screen.findByText("Auf keinem weiteren Gerät eingerichtet.")).toBeInTheDocument();
    expect(calls.at(-1)).toMatchObject({ method: "DELETE", url: "/api/v1/push/subscriptions/d2" });
  });

  it("shows the backend's reason when a test message is refused", async () => {
    installPushBrowser();
    writeDeviceRecord({ userId: USER.id, id: "d1", alerts: true, orders: true });
    installPushBrowser({ subscription: fakeSubscription("https://fcm.googleapis.com/fcm/send/mine") });
    backend({ enabled: true, subscriptions: [device("d1")] }, (call) => (call.url === "/api/v1/push/test" ? errorResponse(429, "request.rate_limited") : undefined));
    const user = renderSettings();

    await user.click(await screen.findByRole("button", { name: "Testnachricht senden" }));

    expect(await screen.findByText("Zu viele Versuche. Warte ein paar Minuten und versuche es erneut.")).toBeInTheDocument();
  });

  it("explains blocked notifications", async () => {
    installPushBrowser({ permission: "denied" });
    backend({ enabled: true, subscriptions: [] });

    renderSettings();

    expect(await screen.findByText(/blockiert Mitteilungen/)).toBeInTheDocument();
  });
});
