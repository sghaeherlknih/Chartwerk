/**
 * The service worker that shows Web Push messages (served at /sw.js, see app/sw.js/route.ts).
 *
 * The backend sends plain facts (kind, symbol, prices); the worker turns them into text in the
 * user's language with messages embedded at serve time, so a notification never needs a network
 * request. The worker has no fetch handler: it caches nothing and never intercepts the app.
 *
 * `runServiceWorker` is serialised with Function.prototype.toString, so it must stay
 * self-contained: no imports, no references to anything outside its own body.
 */

/** Texts the worker needs, taken from the `push.sw` messages and a few shared groups. */
export type ServiceWorkerMessages = {
  appName: string;
  alertTitle: string;
  alertBody: string;
  metricAlertTitle: string;
  metricAlertBody: string;
  fillTitle: string;
  fillBody: string;
  fillResult: string;
  rejectedTitle: string;
  rejectedFunds: string;
  rejectedOther: string;
  testTitle: string;
  testBody: string;
  fallbackBody: string;
  conditions: Record<string, string>;
  /** Short names of the derivatives figures an alert can watch. */
  metrics: Record<string, string>;
  sides: Record<string, string>;
  reasons: Record<string, string>;
  types: Record<string, string>;
};

/** The JSON body of a push message as the backend sends it. */
export type PushPayload = {
  kind?: string;
  id?: string;
  symbol?: string;
  /** What a fired alert watched; absent means the price. */
  metric?: string;
  condition?: string;
  level?: number;
  price?: number;
  side?: string;
  orderType?: string;
  quantity?: number;
  pnl?: number;
  reason?: string;
  text?: string;
  at?: string;
};

export type DescribedNotification = {
  title: string;
  body: string;
  tag: string;
  url: string;
  timestamp?: number;
};

/** The parts of the worker's global scope that are used, so the logic runs in tests too. */
export type WorkerScope = {
  location: { origin: string };
  registration: { showNotification(title: string, options: Record<string, unknown>): Promise<void> };
  clients: {
    claim(): Promise<void>;
    matchAll(options: Record<string, unknown>): Promise<WorkerClient[]>;
    openWindow(url: string): Promise<unknown>;
  };
  skipWaiting(): Promise<void>;
  addEventListener(type: string, listener: (event: never) => void): void;
};

export type WorkerClient = { url: string; focus(): Promise<WorkerClient>; navigate?(url: string): Promise<unknown> };

type ExtendableEvent = { waitUntil(promise: Promise<unknown>): void };
type PushEvent = ExtendableEvent & { data: { json(): unknown } | null };
type NotificationClickEvent = ExtendableEvent & { notification: { close(): void; data?: { url?: string } } };

/**
 * Installs the push and notification-click handlers on `scope`. Returns `describe` for tests.
 */
export function runServiceWorker(scope: WorkerScope, messages: ServiceWorkerMessages, locale: string) {
  const SYMBOL_PATTERN = /^(?:[A-Z0-9]{1,20}|[A-Z0-9]{1,15}\.[A-Z0-9]{1,4})$/;
  const ICON = "/icon-192.png";

  function fill(template: string, values: Record<string, string>): string {
    return template.replace(/\{(\w+)\}/g, (match, name: string) => (name in values ? values[name] : match));
  }

  function number(value: unknown, fractionDigits = 8): string {
    if (typeof value !== "number" || !Number.isFinite(value)) {
      return "–";
    }
    return new Intl.NumberFormat(locale, { maximumFractionDigits: fractionDigits }).format(value);
  }

  function price(value: unknown): string {
    if (typeof value !== "number" || !Number.isFinite(value)) {
      return "–";
    }
    return new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 8 }).format(value);
  }

  // A figure in percent; the backend leaves out a zero, so a missing one is 0.
  function percent(value: unknown): string {
    const figure = value === undefined ? 0 : value;
    if (typeof figure !== "number" || !Number.isFinite(figure)) {
      return "–";
    }
    return new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 4 }).format(figure) + " %";
  }

  function signed(value: number): string {
    return new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2, signDisplay: "exceptZero" }).format(value);
  }

  function lookup(group: Record<string, string>, key: unknown): string {
    return typeof key === "string" && Object.prototype.hasOwnProperty.call(group, key) ? group[key] : String(key ?? "");
  }

  function describe(data: PushPayload): DescribedNotification {
    const symbol = typeof data.symbol === "string" && SYMBOL_PATTERN.test(data.symbol) ? data.symbol : "";
    const chartUrl = symbol ? "/?symbol=" + encodeURIComponent(symbol) : "/";
    const id = typeof data.id === "string" ? data.id.slice(0, 64) : "";
    const parsed = typeof data.at === "string" ? Date.parse(data.at) : Number.NaN;
    const timestamp = Number.isFinite(parsed) ? parsed : undefined;
    const side = lookup(messages.sides, data.side);
    const quantity = number(data.quantity);

    switch (data.kind) {
      case "alert": {
        const condition = lookup(messages.conditions, data.condition);
        const figure = typeof data.metric === "string" && data.metric !== "price";
        const title = figure
          ? fill(messages.metricAlertTitle, { symbol, metric: lookup(messages.metrics, data.metric), condition, level: percent(data.level) })
          : fill(messages.alertTitle, { symbol, condition, level: price(data.level) });
        const note = typeof data.text === "string" ? data.text.trim() : "";
        const value = figure ? fill(messages.metricAlertBody, { value: percent(data.price) }) : fill(messages.alertBody, { price: price(data.price) });
        const body = [value, note].filter(Boolean).join(" · ");
        return { title, body, tag: "alert:" + id, url: chartUrl, timestamp };
      }
      case "fill": {
        const title = fill(messages.fillTitle, { symbol, reason: lookup(messages.reasons, data.reason) });
        let body = fill(messages.fillBody, { side, quantity, symbol, price: price(data.price) });
        if (typeof data.pnl === "number" && Number.isFinite(data.pnl)) {
          body += " · " + fill(messages.fillResult, { pnl: signed(data.pnl) });
        }
        return { title, body, tag: "fill:" + id, url: chartUrl, timestamp };
      }
      case "rejected": {
        const template = data.reason === "insufficient_funds" ? messages.rejectedFunds : messages.rejectedOther;
        const body = fill(template, { type: lookup(messages.types, data.orderType), side, quantity, symbol });
        return { title: fill(messages.rejectedTitle, { symbol }), body, tag: "rejected:" + id, url: chartUrl, timestamp };
      }
      case "test":
        return { title: messages.testTitle, body: messages.testBody, tag: "test", url: "/notifications", timestamp };
      default:
        return { title: messages.appName, body: messages.fallbackBody, tag: "chartwerk", url: "/", timestamp };
    }
  }

  function readPayload(event: PushEvent): PushPayload {
    try {
      const data = event.data ? event.data.json() : null;
      return typeof data === "object" && data !== null ? (data as PushPayload) : {};
    } catch {
      return {};
    }
  }

  async function openApp(path: string): Promise<void> {
    const target = new URL(path, scope.location.origin).href;
    const windows = await scope.clients.matchAll({ type: "window", includeUncontrolled: true });
    const existing = windows.find((client) => new URL(client.url).origin === scope.location.origin);
    if (existing) {
      try {
        const focused = await existing.focus();
        if (focused.navigate && focused.url !== target) {
          await focused.navigate(target);
        }
        return;
      } catch {
        // Fall through: open a new window when the existing one cannot be used.
      }
    }
    await scope.clients.openWindow(target);
  }

  scope.addEventListener("install", () => {
    void scope.skipWaiting();
  });
  scope.addEventListener("activate", (event: ExtendableEvent) => {
    event.waitUntil(scope.clients.claim());
  });
  // Every push must show a notification: browsers revoke push for sites that stay silent.
  scope.addEventListener("push", (event: PushEvent) => {
    const notification = describe(readPayload(event));
    event.waitUntil(
      scope.registration.showNotification(notification.title, {
        body: notification.body,
        tag: notification.tag,
        icon: ICON,
        timestamp: notification.timestamp,
        data: { url: notification.url },
      }),
    );
  });
  scope.addEventListener("notificationclick", (event: NotificationClickEvent) => {
    event.notification.close();
    const url = event.notification.data?.url;
    event.waitUntil(openApp(typeof url === "string" && url.startsWith("/") ? url : "/"));
  });

  return { describe };
}

/** The complete worker script for `locale`. JSON is a valid JavaScript literal. */
export function serviceWorkerSource(messages: ServiceWorkerMessages, locale: string): string {
  return `"use strict";\n(${runServiceWorker.toString()})(self, ${JSON.stringify(messages)}, ${JSON.stringify(locale)});\n`;
}
