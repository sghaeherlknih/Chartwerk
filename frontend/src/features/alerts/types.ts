/**
 * Alerts as served by the backend (/api/v1/alerts): on the price, or on a figure of the
 * derivatives of a crypto pair's base asset on all recorded venues, in percent.
 */

export const ALERT_METRICS = ["price", "funding", "openInterestChange1h", "openInterestChange4h", "openInterestChange24h"] as const;
export type AlertMetric = (typeof ALERT_METRICS)[number];

export const ALERT_CONDITIONS = ["crossing", "crossingUp", "crossingDown", "above", "below"] as const;
export type AlertCondition = (typeof ALERT_CONDITIONS)[number];

export const ALERT_FREQUENCIES = ["once", "everyTime"] as const;
export type AlertFrequency = (typeof ALERT_FREQUENCIES)[number];

export type AlertStatus = "active" | "paused" | "triggered";

export type Alert = {
  id: string;
  symbol: string;
  /** What the alert watches; absent means the price. */
  metric?: AlertMetric;
  condition: AlertCondition;
  /** The level, in the unit of the metric. */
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
  /** What the alert watched; absent means the price. */
  metric?: AlertMetric;
  condition: AlertCondition;
  /** The alert's level. */
  level: number;
  /** The last price, or the figure, when it fired. */
  price: number;
  message: string;
  seen: boolean;
  triggeredAt: string;
};

export type AlertInput = {
  symbol: string;
  metric?: AlertMetric;
  condition: AlertCondition;
  price: number;
  frequency: AlertFrequency;
  message: string;
};

/** What an alert watches cannot change. */
export type AlertChanges = Partial<Omit<AlertInput, "symbol" | "metric">> & { active?: boolean };

/** What the live stream sends when an alert fires. */
export type AlertNotification = { event: AlertEvent; alert: Alert };

export const MAX_ALERT_MESSAGE = 200;
