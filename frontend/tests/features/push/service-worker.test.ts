// @vitest-environment node
import { runInNewContext } from "node:vm";
import { describe, expect, it, vi } from "vitest";
import { runServiceWorker, serviceWorkerSource, type WorkerClient, type WorkerScope } from "@/features/push/service-worker";
import { workerMessages } from "@/features/push/worker-messages";
import { loadMessages } from "@/i18n/messages";

type Listener = (event: unknown) => void;

/** A stand-in for the worker's global scope that records what the worker does. */
function fakeScope(windows: WorkerClient[] = []) {
  const listeners: Record<string, Listener> = {};
  const shown: { title: string; options: Record<string, unknown> }[] = [];
  const opened: string[] = [];
  const scope: WorkerScope = {
    location: { origin: "https://charts.example.test" },
    registration: {
      showNotification: async (title, options) => {
        shown.push({ title, options });
      },
    },
    clients: {
      claim: async () => undefined,
      matchAll: async () => windows,
      openWindow: async (url) => {
        opened.push(url);
        return null;
      },
    },
    skipWaiting: async () => undefined,
    addEventListener: (type, listener) => {
      listeners[type] = listener as Listener;
    },
  };
  /** Dispatches an event and waits for what the handler passed to waitUntil. */
  async function dispatch(type: string, event: object): Promise<void> {
    let pending: Promise<unknown> = Promise.resolve();
    listeners[type]({ ...event, waitUntil: (promise: Promise<unknown>) => (pending = promise) });
    await pending;
  }
  return { scope, listeners, shown, opened, dispatch };
}

function pushEvent(payload: unknown) {
  return { data: { json: () => payload } };
}

describe("service worker texts", async () => {
  const de = workerMessages(await loadMessages("de"));
  const en = workerMessages(await loadMessages("en"));

  it("describes a fired alert with its note and links to its chart", () => {
    const { describe: text } = runServiceWorker(fakeScope().scope, de, "de");

    const notification = text({ kind: "alert", id: "e1", symbol: "BTCUSDT", condition: "crossingUp", level: 65000, price: 65010.5, text: "Ausbruch", at: "2026-12-02T09:30:00Z" });

    expect(notification).toEqual({
      title: "BTCUSDT kreuzt nach oben 65.000,00",
      body: "Kurs 65.010,50 · Ausbruch",
      tag: "alert:e1",
      url: "/?symbol=BTCUSDT",
      timestamp: Date.parse("2026-12-02T09:30:00Z"),
    });
  });

  it("describes an alert on a derivatives figure in percent, also at a level of zero", () => {
    const { describe: text } = runServiceWorker(fakeScope().scope, de, "de");

    // The backend leaves out a level of 0 (omitempty).
    const notification = text({ kind: "alert", id: "e2", symbol: "BTCUSDT", metric: "funding", condition: "crossingDown", price: -0.0012 });
    const falling = runServiceWorker(fakeScope().scope, en, "en").describe({ kind: "alert", symbol: "ETHUSDT", metric: "openInterestChange1h", condition: "below", level: -5, price: -6.25 });

    expect([notification.title, notification.body]).toEqual(["BTCUSDT Funding kreuzt nach unten 0,00 %", "Wert -0,0012 %"]);
    expect([falling.title, falling.body]).toEqual(["ETHUSDT OI change 1 h below -5.00 %", "Value -6.25 %"]);
  });

  it("describes fills, with the result when a position was reduced", () => {
    const { describe: text } = runServiceWorker(fakeScope().scope, en, "en");

    const opened = text({ kind: "fill", id: "f1", symbol: "ETHUSDT", side: "buy", quantity: 0.5, price: 3000, reason: "order" });
    const stopped = text({ kind: "fill", id: "f2", symbol: "ETHUSDT", side: "sell", quantity: 0.5, price: 2900, reason: "stopLoss", pnl: -50 });

    expect(opened.title).toBe("ETHUSDT: Order executed");
    expect(opened.body).toBe("Buy 0.5 at 3,000.00");
    expect(stopped.title).toBe("ETHUSDT: Stop loss executed");
    expect(stopped.body).toBe("Sell 0.5 at 2,900.00 · Result -50.00");
  });

  it("describes rejected orders and test messages", () => {
    const { describe: text } = runServiceWorker(fakeScope().scope, de, "de");

    const rejected = text({ kind: "rejected", id: "o1", symbol: "BTCUSDT", side: "buy", orderType: "limit", quantity: 2, reason: "insufficient_funds" });
    const test = text({ kind: "test" });

    expect(rejected).toMatchObject({ title: "BTCUSDT: Order abgelehnt", body: "Limit Kauf 2: Das Guthaben reicht nicht.", url: "/?symbol=BTCUSDT" });
    expect(test).toMatchObject({ title: "Chartwerk", url: "/notifications", tag: "test" });
  });

  it("never puts unexpected input into the link", () => {
    const { describe: text } = runServiceWorker(fakeScope().scope, de, "de");

    expect(text({ kind: "alert", symbol: "../admin?x=1" }).url).toBe("/");
    expect(text({ kind: "something-new" })).toMatchObject({ title: "Chartwerk", body: "Neue Meldung", url: "/" });
  });
});

describe("service worker events", async () => {
  const de = workerMessages(await loadMessages("de"));

  it("shows a notification for every push, even an unreadable one", async () => {
    const worker = fakeScope();
    runServiceWorker(worker.scope, de, "de");

    await worker.dispatch("push", pushEvent({ kind: "test" }));
    await worker.dispatch("push", { data: { json: () => JSON.parse("not json") } });

    expect(worker.shown.map((entry) => entry.title)).toEqual(["Chartwerk", "Chartwerk"]);
    expect(worker.shown[0].options).toMatchObject({ icon: "/icon-192.png", tag: "test", data: { url: "/notifications" } });
  });

  it("focuses an open app on click and shows the linked chart there", async () => {
    const navigate = vi.fn(async () => undefined);
    const client: WorkerClient = { url: "https://charts.example.test/screener", focus: async () => client, navigate };
    const worker = fakeScope([client]);
    runServiceWorker(worker.scope, de, "de");
    const close = vi.fn();

    await worker.dispatch("notificationclick", { notification: { close, data: { url: "/?symbol=BTCUSDT" } } });

    expect(close).toHaveBeenCalled();
    expect(navigate).toHaveBeenCalledWith("https://charts.example.test/?symbol=BTCUSDT");
    expect(worker.opened).toEqual([]);
  });

  it("opens the app when none is open, and only paths of its own origin", async () => {
    const worker = fakeScope();
    runServiceWorker(worker.scope, de, "de");

    await worker.dispatch("notificationclick", { notification: { close: () => undefined, data: { url: "https://evil.example/" } } });

    expect(worker.opened).toEqual(["https://charts.example.test/"]);
  });

  it("runs as the served script in a bare worker context", async () => {
    const worker = fakeScope();
    const source = serviceWorkerSource(de, "de");

    runInNewContext(source, { self: worker.scope, Intl, URL, Date, Number, Object, String, JSON });
    await worker.dispatch("push", pushEvent({ kind: "alert", id: "e1", symbol: "SOLUSDT", condition: "above", level: 150, price: 151.25 }));

    expect(Object.keys(worker.listeners).sort()).toEqual(["activate", "install", "notificationclick", "push"]);
    expect(worker.shown[0]).toMatchObject({ title: "SOLUSDT über 150,00", options: { body: "Kurs 151,25", data: { url: "/?symbol=SOLUSDT" } } });
    expect(source).not.toMatch(/\bimport\b|\brequire\(/);
  });
});

describe("worker messages", () => {
  it("exist completely in every language", async () => {
    for (const locale of ["de", "en"] as const) {
      const messages = workerMessages(await loadMessages(locale));
      expect(Object.keys(messages.conditions)).toEqual(expect.arrayContaining(["crossing", "crossingUp", "crossingDown", "above", "below"]));
      expect(Object.keys(messages.reasons)).toEqual(expect.arrayContaining(["order", "takeProfit", "stopLoss", "close"]));
      expect(Object.keys(messages.sides)).toEqual(["buy", "sell"]);
    }
  });
});
