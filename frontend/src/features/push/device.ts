/**
 * Web Push in the browser: whether this device can receive push, its subscription, and keeping
 * the backend's list of devices in step with it.
 *
 * The device record in localStorage only says which subscription id belongs to this browser and
 * for which user; the endpoint and keys stay inside the browser's push manager.
 */
import { apiRequest, ApiError } from "@/lib/api";

export const PUSH_API = {
  state: "/api/v1/push",
  subscriptions: "/api/v1/push/subscriptions",
  test: "/api/v1/push/test",
} as const;

export const SERVICE_WORKER_PATH = "/sw.js";

const DEVICE_KEY = "chartwerk:push-device";
const RELEASE_TIMEOUT_MS = 4_000;

export type PushServiceName = "google" | "apple" | "mozilla" | "microsoft" | "other";

export type PushDevice = {
  id: string;
  label: string;
  service: PushServiceName;
  alerts: boolean;
  orders: boolean;
  createdAt: string;
  lastSuccessAt: string | null;
};

export type PushServerState = { enabled: boolean; publicKey?: string; subscriptions: PushDevice[] };

export type PushTestSummary = { delivered: number; failed: number; removed: number };

export type PushTopic = "alerts" | "orders";

export type DeviceRecord = { userId: string; id: string; alerts: boolean; orders: boolean };

/**
 * - supported: push can be switched on
 * - insecure: the page is not served over HTTPS (or localhost)
 * - ios-install: iPhone/iPad Safari, where push only works in the app added to the home screen
 * - unsupported: the browser has no Web Push
 */
export type PushSupport = "supported" | "unsupported" | "insecure" | "ios-install";

/** Decides what this browser can do. */
export function pushSupport(): PushSupport {
  if (typeof window === "undefined") {
    return "unsupported";
  }
  if (!window.isSecureContext) {
    return "insecure";
  }
  const ios = /iPhone|iPad|iPod/.test(navigator.userAgent) || (navigator.platform === "MacIntel" && navigator.maxTouchPoints > 1);
  const standalone = window.matchMedia?.("(display-mode: standalone)").matches || (navigator as Navigator & { standalone?: boolean }).standalone === true;
  if (ios && !standalone) {
    return "ios-install";
  }
  if (!("serviceWorker" in navigator) || !("PushManager" in window) || typeof Notification === "undefined") {
    return "unsupported";
  }
  return "supported";
}

/** A readable default name such as "Android · Chrome"; the user can rename it. */
export function deviceLabel(userAgent: string): string {
  const browser = /Edg(e|A|iOS)?\//.test(userAgent)
    ? "Edge"
    : /OPR\/|Opera/.test(userAgent)
      ? "Opera"
      : /Firefox\/|FxiOS\//.test(userAgent)
        ? "Firefox"
        : /SamsungBrowser\//.test(userAgent)
          ? "Samsung Internet"
          : /Chrome\/|CriOS\//.test(userAgent)
            ? "Chrome"
            : /Safari\//.test(userAgent)
              ? "Safari"
              : "";
  const platform = /Android/.test(userAgent)
    ? "Android"
    : /iPhone/.test(userAgent)
      ? "iPhone"
      : /iPad/.test(userAgent)
        ? "iPad"
        : /Windows/.test(userAgent)
          ? "Windows"
          : /CrOS/.test(userAgent)
            ? "ChromeOS"
            : /Mac OS X|Macintosh/.test(userAgent)
              ? "macOS"
              : /Linux/.test(userAgent)
                ? "Linux"
                : "";
  return [platform, browser].filter(Boolean).join(" · ") || "Browser";
}

/** Decodes the server's base64url public key for PushManager.subscribe. */
export function base64UrlToBytes(value: string): Uint8Array<ArrayBuffer> {
  const base64 = value.replace(/-/g, "+").replace(/_/g, "/").padEnd(Math.ceil(value.length / 4) * 4, "=");
  const binary = atob(base64);
  const bytes = new Uint8Array(new ArrayBuffer(binary.length));
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i);
  }
  return bytes;
}

/** Whether a subscription was made with the server's current key. */
export function sameKey(subscriptionKey: ArrayBuffer | null | undefined, serverKey: string): boolean {
  if (!subscriptionKey) {
    return false;
  }
  const a = new Uint8Array(subscriptionKey);
  const b = base64UrlToBytes(serverKey);
  return a.length === b.length && a.every((value, index) => value === b[index]);
}

export function readDeviceRecord(): DeviceRecord | null {
  try {
    const raw = window.localStorage.getItem(DEVICE_KEY);
    const parsed: unknown = raw ? JSON.parse(raw) : null;
    if (typeof parsed === "object" && parsed !== null && typeof (parsed as DeviceRecord).id === "string" && typeof (parsed as DeviceRecord).userId === "string") {
      const record = parsed as DeviceRecord;
      return { userId: record.userId, id: record.id, alerts: record.alerts !== false, orders: record.orders !== false };
    }
  } catch (error) {
    console.warn("Push device record could not be read", error);
  }
  return null;
}

export function writeDeviceRecord(record: DeviceRecord | null): void {
  try {
    if (record) {
      window.localStorage.setItem(DEVICE_KEY, JSON.stringify(record));
    } else {
      window.localStorage.removeItem(DEVICE_KEY);
    }
  } catch (error) {
    console.warn("Push device record could not be saved", error);
  }
}

/** Whether this browser receives `topic` by push for `userId`, so the page need not notify. */
export function pushActiveFor(topic: PushTopic, userId: string): boolean {
  if (typeof Notification === "undefined" || Notification.permission !== "granted") {
    return false;
  }
  const record = readDeviceRecord();
  return record !== null && record.userId === userId && record[topic];
}

export function recordFor(userId: string, device: PushDevice): DeviceRecord {
  return { userId, id: device.id, alerts: device.alerts, orders: device.orders };
}

export function serviceWorkerUrl(locale: string): string {
  return `${SERVICE_WORKER_PATH}?locale=${encodeURIComponent(locale)}`;
}

/** Registers (or updates) the worker; a new locale yields a new script URL and so an update. */
export function registerServiceWorker(locale: string): Promise<ServiceWorkerRegistration> {
  return navigator.serviceWorker.register(serviceWorkerUrl(locale), { scope: "/", updateViaCache: "none" });
}

/** Sends this browser's subscription to the backend (new device: 201, known one: 200). */
export function saveSubscription(subscription: PushSubscription, label: string): Promise<PushDevice> {
  const json = subscription.toJSON();
  return apiRequest<PushDevice>("POST", PUSH_API.subscriptions, {
    endpoint: json.endpoint,
    expirationTime: json.expirationTime ?? null,
    keys: { p256dh: json.keys?.p256dh ?? "", auth: json.keys?.auth ?? "" },
    label,
  });
}

/** Deletes a device on the backend; one that is already gone counts as deleted. */
export async function deleteDevice(id: string): Promise<void> {
  try {
    await apiRequest<void>("DELETE", `${PUSH_API.subscriptions}/${encodeURIComponent(id)}`);
  } catch (error) {
    if (!(error instanceof ApiError && error.status === 404)) {
      throw error;
    }
  }
}

async function browserSubscription(): Promise<PushSubscription | null> {
  if (typeof navigator === "undefined" || !("serviceWorker" in navigator)) {
    return null;
  }
  const registration = await navigator.serviceWorker.getRegistration("/");
  return (await registration?.pushManager.getSubscription()) ?? null;
}

/**
 * Stops push on this browser when its user signs out: the browser subscription ends and the
 * backend forgets the device, so the next person on this device gets nothing of theirs. Never
 * blocks sign-out for long.
 */
export async function releaseThisDevice(): Promise<void> {
  const release = async () => {
    const record = readDeviceRecord();
    writeDeviceRecord(null);
    const subscription = await browserSubscription();
    await subscription?.unsubscribe();
    if (record) {
      await deleteDevice(record.id);
    }
  };
  try {
    await Promise.race([release(), new Promise((resolve) => setTimeout(resolve, RELEASE_TIMEOUT_MS))]);
  } catch (error) {
    console.warn("Push could not be switched off for this device", error);
  }
}

/**
 * Keeps an enabled device in step after the app starts: updates the worker (new version or
 * language) and refreshes the subscription's keys on the backend. A subscription the backend no
 * longer lists (removed on another device or expired) or one of another user is ended instead.
 */
export async function syncThisDevice(userId: string, locale: string): Promise<void> {
  if (pushSupport() !== "supported" || Notification.permission !== "granted") {
    return;
  }
  const registration = await registerServiceWorker(locale);
  const subscription = await registration.pushManager.getSubscription();
  const record = readDeviceRecord();
  if (!subscription) {
    if (record?.userId === userId) {
      writeDeviceRecord(null);
    }
    return;
  }
  if (!record || record.userId !== userId) {
    await subscription.unsubscribe();
    writeDeviceRecord(null);
    return;
  }
  const state = await apiRequest<PushServerState>("GET", PUSH_API.state);
  const known = state.subscriptions.find((device) => device.id === record.id);
  if (!state.enabled || !state.publicKey || !known || !sameKey(subscription.options.applicationServerKey, state.publicKey)) {
    await subscription.unsubscribe();
    writeDeviceRecord(null);
    if (known) {
      await deleteDevice(known.id);
    }
    return;
  }
  const device = await saveSubscription(subscription, known.label);
  writeDeviceRecord(recordFor(userId, device));
}
