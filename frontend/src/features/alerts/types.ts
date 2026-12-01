/**
 * Price alerts as served by the backend (/api/v1/alerts).
 */

export const ALERT_CONDITIONS = ["crossing", "crossingUp", "crossingDown", "above", "below"] as const;
export type AlertCondition = (typeof ALERT_CONDITIONS)[number];

export const ALERT_FREQUENCIES = ["once", "everyTime"] as const;
export type AlertFrequency = (typeof ALERT_FREQUENCIES)[number];

export type AlertStatus = "active" | "paused" | "triggered";

export type Alert = {
  id: string;
  symbol: string;
  condition: AlertCondition;
  price: number;
  frequency: AlertFrequency;
  message: string;
  status: AlertStatus;
  triggerCount: number;
  lastTriggeredAt: string | null;
  createdAt: string;
};

/** A log entry of a fired alert. */
export type AlertEvent = {
  id: string;
  alertId: string | null;
  symbol: string;
  condition: AlertCondition;
  /** The alert's price level. */
  level: number;
  /** The last price when it fired. */
  price: number;
  message: string;
  seen: boolean;
  triggeredAt: string;
};

export type AlertInput = {
  symbol: string;
  condition: AlertCondition;
  price: number;
  frequency: AlertFrequency;
  message: string;
};

export type AlertChanges = Partial<Omit<AlertInput, "symbol">> & { active?: boolean };

/** What the live stream sends when an alert fires. */
export type AlertNotification = { event: AlertEvent; alert: Alert };

export const MAX_ALERT_MESSAGE = 200;
