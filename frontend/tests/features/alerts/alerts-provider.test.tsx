import { act, renderHook, waitFor } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { AlertsProvider, useAlerts, useOptionalAlerts } from "@/features/alerts/alerts-provider";
import { FakeEventSource } from "../../support/event-source";
import { ALERT, alertBackend, EVENT } from "../../support/alerts";
import { jsonResponse, mockFetchWith } from "../../support/render";

const notify = vi.hoisted(() => ({ tone: vi.fn(), desktop: vi.fn(), permission: vi.fn(() => "default"), request: vi.fn(async () => "granted") }));
vi.mock("@/features/alerts/notify", () => ({
  playAlertTone: notify.tone,
  showDesktopNotification: notify.desktop,
  desktopPermission: notify.permission,
  requestDesktopPermission: notify.request,
}));

function wrapper({ children }: { children: ReactNode }) {
  return (
    <NextIntlClientProvider locale="de" messages={de} timeZone="Europe/Berlin">
      <AlertsProvider>{children}</AlertsProvider>
    </NextIntlClientProvider>
  );
}

const alertStream = () => FakeEventSource.instances.find((source) => source.url === "/api/v1/alerts/stream")!;

describe("AlertsProvider", () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
    window.localStorage.clear();
    vi.clearAllMocks();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("loads the alerts and the log and opens the live stream", async () => {
    alertBackend([ALERT], [EVENT], 1);
    const { result } = renderHook(() => useAlerts(), { wrapper });

    await waitFor(() => expect(result.current.loaded).toBe(true));

    expect(result.current.alerts).toEqual([ALERT]);
    expect(result.current.events).toEqual([EVENT]);
    expect(result.current.unseen).toBe(1);
    expect(alertStream()).toBeDefined();
  });

  it("shows a fired alert: status, log, unseen count, toast and tone", async () => {
    alertBackend([ALERT]);
    const { result } = renderHook(() => useAlerts(), { wrapper });
    await waitFor(() => expect(result.current.loaded).toBe(true));

    act(() => alertStream().emit("alert", { event: EVENT, alert: { ...ALERT, status: "triggered", triggerCount: 1 } }));

    expect(result.current.alerts[0].status).toBe("triggered");
    expect(result.current.events[0]).toEqual(EVENT);
    expect(result.current.unseen).toBe(1);
    expect(result.current.toasts).toEqual([{ id: EVENT.id, event: EVENT }]);
    expect(notify.tone).toHaveBeenCalledTimes(1);
    expect(notify.desktop).not.toHaveBeenCalled();

    act(() => result.current.dismissToast(EVENT.id));
    expect(result.current.toasts).toEqual([]);
  });

  it("creates, changes and deletes alerts through the API", async () => {
    const calls = alertBackend([ALERT]);
    const { result } = renderHook(() => useAlerts(), { wrapper });
    await waitFor(() => expect(result.current.loaded).toBe(true));

    await act(() => result.current.create({ symbol: "ETHUSDT", condition: "below", price: 3000, frequency: "everyTime", message: "" }));
    expect(result.current.alerts.map((alert) => alert.symbol)).toEqual(["ETHUSDT", "BTCUSDT"]);
    await act(() => result.current.update(ALERT.id, { active: false }));
    expect(result.current.alerts.find((alert) => alert.id === ALERT.id)?.status).toBe("paused");
    await act(() => result.current.remove(ALERT.id));
    expect(result.current.alerts.map((alert) => alert.id)).not.toContain(ALERT.id);

    const writes = calls.filter((call) => call.method !== "GET").map((call) => `${call.method} ${call.url}`);
    expect(writes).toEqual(["POST /api/v1/alerts", `PATCH /api/v1/alerts/${ALERT.id}`, `DELETE /api/v1/alerts/${ALERT.id}`]);
    expect(calls.find((call) => call.method === "POST")?.body).toEqual({ symbol: "ETHUSDT", condition: "below", price: 3000, frequency: "everyTime", message: "" });
  });

  it("keeps the fired state of an alert that fired before the answer that created it arrived", async () => {
    const created = { ...ALERT, id: "22222222-3333-4444-8555-666666666666", metric: "funding" as const, condition: "above" as const, price: -1 };
    let answer: (response: Response) => void = () => undefined;
    mockFetchWith((call) => {
      if (call.method === "POST") return new Promise<Response>((resolve) => (answer = resolve));
      if (call.url.startsWith("/api/v1/alerts/events")) return jsonResponse(200, { items: [], unseen: 0 });
      return jsonResponse(200, { items: [] });
    });
    const { result } = renderHook(() => useAlerts(), { wrapper });
    await waitFor(() => expect(result.current.loaded).toBe(true));

    let creating: Promise<unknown> = Promise.resolve();
    act(() => {
      creating = result.current.create({ symbol: "BTCUSDT", metric: "funding", condition: "above", price: -1, frequency: "once", message: "" });
    });
    // The engine checks a new alert at once: the stream reports it fired before the POST answer is in.
    act(() => alertStream().emit("alert", { event: { ...EVENT, alertId: created.id }, alert: { ...created, status: "triggered", triggerCount: 1 } }));
    await act(async () => {
      answer(jsonResponse(201, created));
      await creating;
    });

    expect(result.current.alerts).toHaveLength(1);
    expect(result.current.alerts[0].status).toBe("triggered");
  });

  it("marks the log seen once and clears it", async () => {
    const calls = alertBackend([], [EVENT], 1);
    const { result } = renderHook(() => useAlerts(), { wrapper });
    await waitFor(() => expect(result.current.unseen).toBe(1));

    act(() => result.current.markSeen());
    act(() => result.current.markSeen());
    expect(result.current.unseen).toBe(0);
    expect(result.current.events[0].seen).toBe(true);
    await act(() => result.current.clearEvents());
    expect(result.current.events).toEqual([]);

    expect(calls.filter((call) => call.url === "/api/v1/alerts/events/seen")).toHaveLength(1);
    expect(calls.some((call) => call.method === "DELETE" && call.url === "/api/v1/alerts/events")).toBe(true);
  });

  it("reloads after the stream reconnects", async () => {
    const calls = alertBackend([ALERT]);
    renderHook(() => useAlerts(), { wrapper });
    await waitFor(() => expect(calls).toHaveLength(2));

    act(() => alertStream().open());
    act(() => alertStream().open());

    await waitFor(() => expect(calls).toHaveLength(4));
  });

  it("remembers the sound setting and enables system notifications only with permission", async () => {
    alertBackend([]);
    const { result } = renderHook(() => useAlerts(), { wrapper });
    await waitFor(() => expect(result.current.loaded).toBe(true));

    act(() => result.current.setSound(false));
    await act(() => result.current.setDesktop(true));

    expect(result.current.settings).toEqual({ sound: false, desktop: true });
    expect(JSON.parse(window.localStorage.getItem("alerts:settings:v1") ?? "{}")).toEqual({ sound: false, desktop: true });
    act(() => alertStream().emit("alert", { event: EVENT, alert: ALERT }));
    expect(notify.tone).not.toHaveBeenCalled();
    expect(notify.desktop).toHaveBeenCalledWith("BTCUSDT kreuzt nach oben 106.000,00", "Kurs 106.012,50 · Ausbruch", EVENT.id);

    notify.request.mockResolvedValueOnce("denied");
    await act(() => result.current.setDesktop(true));
    expect(result.current.settings.desktop).toBe(false);
    expect(result.current.permission).toBe("denied");
  });

  it("is optional outside the provider", () => {
    const { result } = renderHook(() => useOptionalAlerts());
    expect(result.current).toBeNull();
    expect(() => renderHook(() => useAlerts())).toThrow();
  });
});
