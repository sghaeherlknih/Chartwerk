"use client";

/**
 * The signed-in user's alerts for the whole app: the list, the log of fired alerts, live
 * notifications from the backend (Server-Sent Events), toasts, an optional tone and optional
 * system notifications. The backend checks the alerts; this only shows what happened.
 */
import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useOptionalSessionUser } from "@/components/session-provider";
import { pushActiveFor } from "@/features/push/device";
import { apiRequest } from "@/lib/api";
import { desktopPermission, playAlertTone, requestDesktopPermission, showDesktopNotification, type DesktopPermission } from "./notify";
import type { Alert, AlertChanges, AlertEvent, AlertInput, AlertNotification } from "./types";
import { useAlertText } from "./use-alert-text";

const ALERTS_PATH = "/api/v1/alerts";
const SETTINGS_KEY = "alerts:settings:v1";
/** Log entries kept in memory (the backend keeps the same number). */
const MAX_EVENTS = 200;
/** Toasts shown at once; older ones give way. */
const MAX_TOASTS = 4;

export type AlertToast = { id: string; event: AlertEvent };
export type AlertSettings = { sound: boolean; desktop: boolean };

export type AlertsApi = {
  alerts: Alert[];
  events: AlertEvent[];
  unseen: number;
  loaded: boolean;
  toasts: AlertToast[];
  settings: AlertSettings;
  permission: DesktopPermission;
  dismissToast: (id: string) => void;
  create: (input: AlertInput) => Promise<Alert>;
  update: (id: string, changes: AlertChanges) => Promise<Alert>;
  remove: (id: string) => Promise<void>;
  markSeen: () => void;
  clearEvents: () => Promise<void>;
  setSound: (enabled: boolean) => void;
  setDesktop: (enabled: boolean) => Promise<void>;
};

const AlertsContext = createContext<AlertsApi | null>(null);

/** The alerts of the signed-in user; must be used below AlertsProvider. */
export function useAlerts(): AlertsApi {
  const api = useContext(AlertsContext);
  if (!api) {
    throw new Error("useAlerts must be used inside AlertsProvider");
  }
  return api;
}

/** Like useAlerts, but null where no provider is mounted (the chart then works without alerts). */
export function useOptionalAlerts(): AlertsApi | null {
  return useContext(AlertsContext);
}

function readSettings(): AlertSettings {
  const defaults = { sound: true, desktop: false };
  try {
    const raw = typeof window === "undefined" ? null : window.localStorage.getItem(SETTINGS_KEY);
    const stored = raw ? (JSON.parse(raw) as Partial<AlertSettings>) : {};
    return { sound: typeof stored.sound === "boolean" ? stored.sound : defaults.sound, desktop: stored.desktop === true };
  } catch (error) {
    console.warn("Alert settings are unreadable; using defaults", error);
    return defaults;
  }
}

function writeSettings(settings: AlertSettings): void {
  try {
    window.localStorage.setItem(SETTINGS_KEY, JSON.stringify(settings));
  } catch (error) {
    console.warn("Alert settings could not be saved", error);
  }
}

function fetchAlertData() {
  return Promise.all([
    apiRequest<{ items: Alert[] }>("GET", ALERTS_PATH),
    apiRequest<{ items: AlertEvent[]; unseen: number }>("GET", `${ALERTS_PATH}/events?limit=${MAX_EVENTS}`),
  ]).then(([alertList, log]) => ({ alertList, log }));
}

export function AlertsProvider({ children }: { children: ReactNode }) {
  const text = useAlertText();
  const userId = useOptionalSessionUser()?.id ?? "";
  const [alerts, setAlerts] = useState<Alert[]>([]);
  const [events, setEvents] = useState<AlertEvent[]>([]);
  const [unseen, setUnseen] = useState(0);
  const [loaded, setLoaded] = useState(false);
  const [toasts, setToasts] = useState<AlertToast[]>([]);
  const [settings, setSettings] = useState<AlertSettings>(readSettings);
  const [permission, setPermission] = useState<DesktopPermission>(() => (typeof window === "undefined" ? "unsupported" : desktopPermission()));

  // The notification handler reads the latest settings and texts without re-opening the stream.
  const notifyRef = useRef<(notification: AlertNotification) => void>(() => undefined);
  // An alert can fire before the answer that created it is in (the engine checks a new alert at
  // once); its fired state waits here for that answer.
  const alertsRef = useRef(alerts);
  const firedBeforeListed = useRef(new Map<string, Alert>());
  useEffect(() => {
    alertsRef.current = alerts;
  });
  useEffect(() => {
    notifyRef.current = ({ event }) => {
      if (settings.sound) {
        playAlertTone();
      }
      // A device with push for alerts gets the notification from its service worker already.
      if (settings.desktop && !pushActiveFor("alerts", userId)) {
        const title = text.title(event.symbol, event.metric, event.condition, event.level);
        showDesktopNotification(title, [text.value(event.metric, event.price), event.message].filter(Boolean).join(" · "), event.id);
      }
    };
  }, [settings, text, userId]);

  useEffect(() => {
    let cancelled = false;
    const load = () =>
      fetchAlertData().then(
        ({ alertList, log }) => {
          if (cancelled) return;
          setAlerts(alertList.items);
          setEvents(log.items);
          setUnseen(log.unseen);
          setLoaded(true);
        },
        (error: unknown) => console.warn("Alerts could not be loaded", error),
      );
    void load();
    let opens = 0;
    const source = new EventSource(`${ALERTS_PATH}/stream`);
    source.addEventListener("open", () => {
      opens += 1;
      // Alerts may have fired while the stream was down: reload list and log.
      if (opens > 1) {
        void load();
      }
    });
    source.addEventListener("alert", (message) => {
      const notification = JSON.parse((message as MessageEvent<string>).data) as AlertNotification;
      if (!alertsRef.current.some((alert) => alert.id === notification.alert.id)) {
        firedBeforeListed.current.set(notification.alert.id, notification.alert);
      }
      setAlerts((current) => current.map((alert) => (alert.id === notification.alert.id ? notification.alert : alert)));
      setEvents((current) => [notification.event, ...current.filter((event) => event.id !== notification.event.id)].slice(0, MAX_EVENTS));
      setUnseen((count) => count + 1);
      setToasts((current) => [...current, { id: notification.event.id, event: notification.event }].slice(-MAX_TOASTS));
      notifyRef.current(notification);
    });
    return () => {
      cancelled = true;
      source.close();
    };
  }, []);

  const dismissToast = useCallback((id: string) => setToasts((current) => current.filter((toast) => toast.id !== id)), []);

  const create = useCallback(async (input: AlertInput) => {
    const created = await apiRequest<Alert>("POST", ALERTS_PATH, input);
    const alert = firedBeforeListed.current.get(created.id) ?? created;
    firedBeforeListed.current.delete(created.id);
    setAlerts((current) => [alert, ...current.filter((entry) => entry.id !== alert.id)]);
    return alert;
  }, []);

  const update = useCallback(async (id: string, changes: AlertChanges) => {
    const alert = await apiRequest<Alert>("PATCH", `${ALERTS_PATH}/${encodeURIComponent(id)}`, changes);
    setAlerts((current) => current.map((entry) => (entry.id === id ? alert : entry)));
    return alert;
  }, []);

  const remove = useCallback(async (id: string) => {
    await apiRequest("DELETE", `${ALERTS_PATH}/${encodeURIComponent(id)}`);
    setAlerts((current) => current.filter((entry) => entry.id !== id));
  }, []);

  const markSeen = useCallback(() => {
    if (unseen === 0) {
      return;
    }
    setUnseen(0);
    setEvents((current) => current.map((event) => (event.seen ? event : { ...event, seen: true })));
    apiRequest("POST", `${ALERTS_PATH}/events/seen`, {}).catch((error: unknown) => console.warn("Alert log could not be marked as seen", error));
  }, [unseen]);

  const clearEvents = useCallback(async () => {
    await apiRequest("DELETE", `${ALERTS_PATH}/events`);
    setEvents([]);
    setUnseen(0);
  }, []);

  const setSound = useCallback((sound: boolean) => {
    setSettings((current) => {
      const next = { ...current, sound };
      writeSettings(next);
      return next;
    });
    if (sound) {
      playAlertTone(); // also unlocks audio, which browsers allow only after a user action
    }
  }, []);

  const setDesktop = useCallback(async (desktop: boolean) => {
    let granted = !desktop;
    if (desktop) {
      const result = await requestDesktopPermission();
      setPermission(result);
      granted = result === "granted";
    }
    setSettings((current) => {
      const next = { ...current, desktop: desktop && granted };
      writeSettings(next);
      return next;
    });
  }, []);

  const api = useMemo<AlertsApi>(
    () => ({ alerts, events, unseen, loaded, toasts, settings, permission, dismissToast, create, update, remove, markSeen, clearEvents, setSound, setDesktop }),
    [alerts, events, unseen, loaded, toasts, settings, permission, dismissToast, create, update, remove, markSeen, clearEvents, setSound, setDesktop],
  );
  return <AlertsContext.Provider value={api}>{children}</AlertsContext.Provider>;
}
