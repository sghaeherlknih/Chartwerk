/**
 * Alert fixtures and a fake backend for the alert routes.
 */
import type { Alert, AlertEvent } from "@/features/alerts/types";
import { jsonResponse, mockFetchWith, type FetchCall } from "./render";

export const ALERT: Alert = {
  id: "7f1c2b3a-4d5e-4f60-8a7b-9c0d1e2f3a4b",
  symbol: "BTCUSDT",
  condition: "crossingUp",
  price: 106000,
  frequency: "once",
  message: "Ausbruch",
  status: "active",
  triggerCount: 0,
  lastTriggeredAt: null,
  createdAt: "2026-12-01T10:00:00Z",
};

export const EVENT: AlertEvent = {
  id: "0a1b2c3d-4e5f-4a6b-8c7d-8e9f0a1b2c3d",
  alertId: ALERT.id,
  symbol: "BTCUSDT",
  condition: "crossingUp",
  level: 106000,
  price: 106012.5,
  message: "Ausbruch",
  seen: false,
  triggeredAt: "2026-12-01T12:00:00Z",
};

/** Answers the alert routes; `log` is returned by the log route. */
export function alertBackend(alerts: Alert[], log: AlertEvent[] = [], unseen = 0): FetchCall[] {
  return mockFetchWith((call) => {
    if (call.url.startsWith("/api/v1/alerts/events") && call.method === "GET") return jsonResponse(200, { items: log, unseen });
    if (call.url === "/api/v1/alerts" && call.method === "GET") return jsonResponse(200, { items: alerts });
    if (call.url === "/api/v1/alerts" && call.method === "POST") return jsonResponse(201, { ...ALERT, ...(call.body as object), id: "11111111-2222-4333-8444-555555555555" });
    if (call.method === "PATCH") return jsonResponse(200, { ...ALERT, status: (call.body as { active?: boolean }).active === false ? "paused" : "active" });
    if (call.method === "DELETE" && call.url === "/api/v1/alerts/events") return jsonResponse(200, { deleted: log.length });
    return new Response(null, { status: 204 });
  });
}
