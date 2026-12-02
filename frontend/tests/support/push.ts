/**
 * Fakes for the browser's push machinery (service worker registration, push manager and
 * subscription) and the device type the backend returns.
 */
import { vi } from "vitest";
import type { PushDevice } from "@/features/push/device";

/** A synthetic 65-byte P-256 public key in base64url, as GET /api/v1/push returns it. */
export const SERVER_KEY = "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8";

export function device(id: string, overrides: Partial<PushDevice> = {}): PushDevice {
  return { id, label: "Android · Chrome", service: "google", alerts: true, orders: true, createdAt: `2026-12-02T08:0${id.length % 10}:00Z`, lastSuccessAt: null, ...overrides };
}

export type FakeSubscription = PushSubscription & { unsubscribe: ReturnType<typeof vi.fn> };

export function fakeSubscription(endpoint: string, serverKey = SERVER_KEY): FakeSubscription {
  const binary = atob(serverKey.replace(/-/g, "+").replace(/_/g, "/") + "=");
  const key = Uint8Array.from(binary, (char) => char.charCodeAt(0)).buffer;
  return {
    endpoint,
    options: { applicationServerKey: key, userVisibleOnly: true },
    toJSON: () => ({ endpoint, expirationTime: null, keys: { p256dh: "synthetic-p256dh", auth: "synthetic-auth" } }),
    unsubscribe: vi.fn(async () => true),
  } as unknown as FakeSubscription;
}

/** Installs a fake service worker container whose push manager holds `subscription`. */
export function installPushBrowser(options: { subscription?: FakeSubscription | null; permission?: NotificationPermission } = {}) {
  let current = options.subscription ?? null;
  const pushManager = {
    getSubscription: vi.fn(async () => current),
    subscribe: vi.fn(async () => {
      current = fakeSubscription("https://fcm.googleapis.com/fcm/send/new-device");
      return current;
    }),
  };
  const registration = { pushManager };
  const container = {
    register: vi.fn(async () => registration),
    getRegistration: vi.fn(async () => registration),
  };
  Object.defineProperty(window.navigator, "serviceWorker", { value: container, configurable: true });
  vi.stubGlobal("PushManager", function PushManager() {});
  vi.stubGlobal("Notification", { permission: options.permission ?? "granted", requestPermission: vi.fn() });
  Object.defineProperty(window, "isSecureContext", { value: true, configurable: true });
  return { container, pushManager, current: () => current };
}

export function uninstallPushBrowser(): void {
  Reflect.deleteProperty(window.navigator, "serviceWorker");
  window.localStorage.clear();
}
