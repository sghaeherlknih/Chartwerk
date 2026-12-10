/**
 * Picks the texts the service worker needs out of the app's messages.
 */
import type { Messages } from "@/i18n/messages";
import type { ServiceWorkerMessages } from "./service-worker";

const TEXT_KEYS = [
  "appName",
  "alertTitle",
  "alertBody",
  "metricAlertTitle",
  "metricAlertBody",
  "fillTitle",
  "fillBody",
  "fillResult",
  "rejectedTitle",
  "rejectedFunds",
  "rejectedOther",
  "testTitle",
  "testBody",
  "fallbackBody",
] as const;

function group(messages: Messages, path: string[]): Messages {
  let current: Messages | string = messages;
  for (const key of path) {
    if (typeof current !== "object" || typeof current[key] !== "object") {
      throw new Error(`Missing message group ${path.join(".")}`);
    }
    current = current[key];
  }
  return current as Messages;
}

function texts(messages: Messages, path: string[]): Record<string, string> {
  return Object.fromEntries(Object.entries(group(messages, path)).filter((entry): entry is [string, string] => typeof entry[1] === "string"));
}

/** Returns the worker texts; throws when a required message is missing (caught by tests). */
export function workerMessages(messages: Messages): ServiceWorkerMessages {
  const sw = texts(messages, ["push", "sw"]);
  const picked = {} as Record<(typeof TEXT_KEYS)[number], string>;
  for (const key of TEXT_KEYS) {
    if (typeof sw[key] !== "string") {
      throw new Error(`Missing message push.sw.${key}`);
    }
    picked[key] = sw[key];
  }
  return {
    ...picked,
    sides: texts(messages, ["push", "sw", "sides"]),
    conditions: texts(messages, ["alerts", "conditions"]),
    metrics: texts(messages, ["alerts", "metricNames"]),
    reasons: texts(messages, ["paper", "reasons"]),
    types: texts(messages, ["paper", "types"]),
  };
}
