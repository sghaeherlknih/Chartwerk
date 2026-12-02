"use client";

/**
 * State and actions of the notifications page: the server's push setup, this browser's
 * subscription and the user's other devices.
 */
import { useLocale } from "next-intl";
import { useCallback, useEffect, useRef, useState } from "react";
import { useSessionUser } from "@/components/session-provider";
import { apiRequest } from "@/lib/api";
import {
  base64UrlToBytes,
  deleteDevice,
  deviceLabel,
  PUSH_API,
  pushSupport,
  readDeviceRecord,
  recordFor,
  registerServiceWorker,
  sameKey,
  saveSubscription,
  writeDeviceRecord,
  type PushDevice,
  type PushServerState,
  type PushSupport,
  type PushTestSummary,
} from "./device";

export type PushPermission = NotificationPermission | "unsupported";

export type DeviceChange = Partial<Pick<PushDevice, "label" | "alerts" | "orders">>;

export type PushController = {
  loading: boolean;
  support: PushSupport;
  permission: PushPermission;
  server: PushServerState | null;
  /** The id of this browser's device, when push is on here. */
  currentId: string | null;
  busy: boolean;
  error: unknown;
  /** Set when switching on failed for a reason other than a refused permission. */
  subscribeFailed: boolean;
  enable(): Promise<void>;
  disable(): Promise<void>;
  update(id: string, change: DeviceChange): Promise<void>;
  remove(id: string): Promise<void>;
  test(id?: string): Promise<PushTestSummary | null>;
};

function currentPermission(): PushPermission {
  return typeof Notification === "undefined" ? "unsupported" : Notification.permission;
}

export function usePush(): PushController {
  const locale = useLocale();
  const user = useSessionUser();
  const [loading, setLoading] = useState(true);
  const [support, setSupport] = useState<PushSupport>("unsupported");
  const [permission, setPermission] = useState<PushPermission>("unsupported");
  const [server, setServer] = useState<PushServerState | null>(null);
  const [currentId, setCurrentId] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [subscribeFailed, setSubscribeFailed] = useState(false);
  const registration = useRef<ServiceWorkerRegistration | null>(null);

  useEffect(() => {
    let cancelled = false;
    let detected = pushSupport();
    void (async () => {
      try {
        const state = await apiRequest<PushServerState>("GET", PUSH_API.state);
        if (cancelled) {
          return;
        }
        setServer(state);
        if (detected === "supported" && state.enabled) {
          registration.current = await registerServiceWorker(locale).catch((registerError: unknown) => {
            // Some browsers (embedded views, strict privacy modes) offer the API but refuse workers.
            console.warn("Service worker registration failed", registerError);
            detected = "unsupported";
            return null;
          });
          const subscription = registration.current ? await registration.current.pushManager.getSubscription() : null;
          const record = readDeviceRecord();
          const listed = record !== null && record.userId === user.id && state.subscriptions.some((device) => device.id === record.id);
          if (!cancelled && subscription && listed) {
            setCurrentId(record.id);
          }
        }
      } catch (loadError) {
        if (!cancelled) {
          setError(loadError);
        }
      } finally {
        if (!cancelled) {
          setSupport(detected);
          setPermission(currentPermission());
          setLoading(false);
        }
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [locale, user.id]);

  const run = useCallback(async <T>(action: () => Promise<T>): Promise<T | null> => {
    setBusy(true);
    setError(null);
    try {
      return await action();
    } catch (actionError) {
      setError(actionError);
      return null;
    } finally {
      setBusy(false);
    }
  }, []);

  const replaceDevice = useCallback((device: PushDevice) => {
    setServer((state) => {
      if (!state) {
        return state;
      }
      const others = state.subscriptions.filter((item) => item.id !== device.id);
      return { ...state, subscriptions: [...others, device].sort((a, b) => a.createdAt.localeCompare(b.createdAt)) };
    });
  }, []);

  const dropDevice = useCallback((id: string) => {
    setServer((state) => (state ? { ...state, subscriptions: state.subscriptions.filter((item) => item.id !== id) } : state));
  }, []);

  const enable = useCallback(async () => {
    const publicKey = server?.publicKey;
    if (!publicKey) {
      return;
    }
    setSubscribeFailed(false);
    setBusy(true);
    setError(null);
    try {
      // Called straight from the click: Safari only asks for permission inside a user action.
      const worker = registration.current ?? (await registerServiceWorker(locale));
      registration.current = worker;
      const existing = await worker.pushManager.getSubscription();
      if (existing && !sameKey(existing.options.applicationServerKey, publicKey)) {
        await existing.unsubscribe();
      }
      const subscription = await worker.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: base64UrlToBytes(publicKey) });
      const device = await saveSubscription(subscription, deviceLabel(navigator.userAgent));
      writeDeviceRecord(recordFor(user.id, device));
      setCurrentId(device.id);
      replaceDevice(device);
    } catch (enableError) {
      if (currentPermission() !== "denied") {
        console.warn("Push could not be switched on", enableError);
        setSubscribeFailed(true);
        setError(enableError);
      }
    } finally {
      setPermission(currentPermission());
      setBusy(false);
    }
  }, [server?.publicKey, locale, user.id, replaceDevice]);

  const disable = useCallback(async () => {
    await run(async () => {
      const subscription = await registration.current?.pushManager.getSubscription();
      await subscription?.unsubscribe();
      writeDeviceRecord(null);
      if (currentId) {
        await deleteDevice(currentId);
        dropDevice(currentId);
      }
      setCurrentId(null);
    });
  }, [run, currentId, dropDevice]);

  const update = useCallback(
    async (id: string, change: DeviceChange) => {
      await run(async () => {
        const device = await apiRequest<PushDevice>("PATCH", `${PUSH_API.subscriptions}/${encodeURIComponent(id)}`, change);
        replaceDevice(device);
        if (id === currentId) {
          writeDeviceRecord(recordFor(user.id, device));
        }
      });
    },
    [run, replaceDevice, currentId, user.id],
  );

  const remove = useCallback(
    async (id: string) => {
      if (id === currentId) {
        await disable();
        return;
      }
      await run(async () => {
        await deleteDevice(id);
        dropDevice(id);
      });
    },
    [currentId, disable, run, dropDevice],
  );

  const test = useCallback(
    (id?: string) => run(() => apiRequest<PushTestSummary>("POST", PUSH_API.test, id ? { subscriptionId: id } : {})),
    [run],
  );

  return { loading, support, permission, server, currentId, busy, error, subscribeFailed, enable, disable, update, remove, test };
}
