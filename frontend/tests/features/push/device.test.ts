import { afterEach, describe, expect, it, vi } from "vitest";
import {
  base64UrlToBytes,
  deviceLabel,
  pushActiveFor,
  pushSupport,
  readDeviceRecord,
  releaseThisDevice,
  sameKey,
  serviceWorkerUrl,
  syncThisDevice,
  writeDeviceRecord,
} from "@/features/push/device";
import { setCsrfToken } from "@/lib/api";
import { device, fakeSubscription, installPushBrowser, SERVER_KEY, uninstallPushBrowser } from "../../support/push";
import { jsonResponse, mockFetchWith } from "../../support/render";

const USER = "11111111-1111-4111-8111-111111111111";

describe("device labels", () => {
  it("name platform and browser", () => {
    expect(deviceLabel("Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Mobile Safari/537.36")).toBe("Android · Chrome");
    expect(deviceLabel("Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1")).toBe("iPhone · Safari");
    expect(deviceLabel("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36 Edg/140.0")).toBe("Windows · Edge");
    expect(deviceLabel("Mozilla/5.0 (Macintosh; Intel Mac OS X 15.1; rv:133.0) Gecko/20100101 Firefox/133.0")).toBe("macOS · Firefox");
    expect(deviceLabel("")).toBe("Browser");
  });
});

describe("keys", () => {
  it("decode base64url and compare with a subscription's key", () => {
    expect(base64UrlToBytes(SERVER_KEY)).toHaveLength(65);
    expect(base64UrlToBytes("_-8")).toEqual(new Uint8Array([255, 239]));
    expect(sameKey(fakeSubscription("x").options.applicationServerKey, SERVER_KEY)).toBe(true);
    expect(sameKey(new Uint8Array(65).buffer, SERVER_KEY)).toBe(false);
    expect(sameKey(null, SERVER_KEY)).toBe(false);
  });

  it("put the language into the worker address", () => {
    expect(serviceWorkerUrl("en")).toBe("/sw.js?locale=en");
  });
});

describe("support", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    uninstallPushBrowser();
    Object.defineProperty(window.navigator, "userAgent", { value: "jsdom", configurable: true });
  });

  it("needs a secure page", () => {
    installPushBrowser();
    Object.defineProperty(window, "isSecureContext", { value: false, configurable: true });
    expect(pushSupport()).toBe("insecure");
  });

  it("asks iPhone users to install the app first", () => {
    installPushBrowser();
    Object.defineProperty(window.navigator, "userAgent", { value: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) Safari/604.1", configurable: true });
    vi.stubGlobal("matchMedia", () => ({ matches: false }));
    expect(pushSupport()).toBe("ios-install");
    vi.stubGlobal("matchMedia", () => ({ matches: true }));
    expect(pushSupport()).toBe("supported");
  });

  it("reports browsers without push", () => {
    Object.defineProperty(window, "isSecureContext", { value: true, configurable: true });
    expect(pushSupport()).toBe("unsupported");
  });
});

describe("device record", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    window.localStorage.clear();
  });

  it("tells whether this browser gets a topic by push for the user", () => {
    vi.stubGlobal("Notification", { permission: "granted" });
    writeDeviceRecord({ userId: USER, id: "d1", alerts: true, orders: false });

    expect(pushActiveFor("alerts", USER)).toBe(true);
    expect(pushActiveFor("orders", USER)).toBe(false);
    expect(pushActiveFor("alerts", "someone-else")).toBe(false);
    vi.stubGlobal("Notification", { permission: "denied" });
    expect(pushActiveFor("alerts", USER)).toBe(false);
  });

  it("ignores broken stored values", () => {
    window.localStorage.setItem("chartwerk:push-device", "{not json");
    expect(readDeviceRecord()).toBeNull();
    window.localStorage.setItem("chartwerk:push-device", JSON.stringify({ id: 5 }));
    expect(readDeviceRecord()).toBeNull();
  });
});

describe("keeping a device in step", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    uninstallPushBrowser();
    setCsrfToken(null);
  });

  it("ends push on sign-out in the browser and on the server", async () => {
    const subscription = fakeSubscription("https://fcm.googleapis.com/fcm/send/mine");
    installPushBrowser({ subscription });
    writeDeviceRecord({ userId: USER, id: "d1", alerts: true, orders: true });
    const calls = mockFetchWith(() => new Response(null, { status: 204 }));

    await releaseThisDevice();

    expect(subscription.unsubscribe).toHaveBeenCalled();
    expect(calls.map((call) => `${call.method} ${call.url}`)).toEqual(["DELETE /api/v1/push/subscriptions/d1"]);
    expect(readDeviceRecord()).toBeNull();
  });

  it("refreshes the keys of a listed device and updates the worker's language", async () => {
    const subscription = fakeSubscription("https://fcm.googleapis.com/fcm/send/mine");
    const browser = installPushBrowser({ subscription });
    writeDeviceRecord({ userId: USER, id: "d1", alerts: true, orders: true });
    const calls = mockFetchWith((call) =>
      call.method === "GET"
        ? jsonResponse(200, { enabled: true, publicKey: SERVER_KEY, subscriptions: [device("d1", { label: "Mein Handy", orders: false })] })
        : jsonResponse(200, device("d1", { label: "Mein Handy", orders: false })),
    );

    await syncThisDevice(USER, "en");

    expect(browser.container.register).toHaveBeenCalledWith("/sw.js?locale=en", { scope: "/", updateViaCache: "none" });
    expect(calls[1]).toMatchObject({ method: "POST", url: "/api/v1/push/subscriptions", body: { endpoint: "https://fcm.googleapis.com/fcm/send/mine", label: "Mein Handy" } });
    expect(readDeviceRecord()).toEqual({ userId: USER, id: "d1", alerts: true, orders: false });
    expect(subscription.unsubscribe).not.toHaveBeenCalled();
  });

  it("ends a subscription the server no longer lists, e.g. removed on another device", async () => {
    const subscription = fakeSubscription("https://fcm.googleapis.com/fcm/send/mine");
    installPushBrowser({ subscription });
    writeDeviceRecord({ userId: USER, id: "d1", alerts: true, orders: true });
    const calls = mockFetchWith(() => jsonResponse(200, { enabled: true, publicKey: SERVER_KEY, subscriptions: [] }));

    await syncThisDevice(USER, "de");

    expect(subscription.unsubscribe).toHaveBeenCalled();
    expect(calls).toHaveLength(1);
    expect(readDeviceRecord()).toBeNull();
  });

  it("ends a subscription left behind by another account without asking the server", async () => {
    const subscription = fakeSubscription("https://fcm.googleapis.com/fcm/send/theirs");
    installPushBrowser({ subscription });
    writeDeviceRecord({ userId: "22222222-2222-4222-8222-222222222222", id: "d9", alerts: true, orders: true });
    const calls = mockFetchWith(() => {
      throw new Error("no request expected");
    });

    await syncThisDevice(USER, "de");

    expect(subscription.unsubscribe).toHaveBeenCalled();
    expect(calls).toHaveLength(0);
  });

  it("does nothing while notifications are not allowed", async () => {
    const browser = installPushBrowser({ permission: "default" });

    await syncThisDevice(USER, "de");

    expect(browser.container.register).not.toHaveBeenCalled();
  });
});
