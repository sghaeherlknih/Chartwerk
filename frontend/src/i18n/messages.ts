/**
 * Loads translation messages. The active locale's messages are layered over the fallback
 * locale's, so a key missing in one language shows the fallback text instead of a raw key.
 */
import type { AppLocale } from "./locale";
import { FALLBACK_LOCALE } from "./locale";

/** A nested message tree as stored in `locales/<locale>.json`. */
export type Messages = { [key: string]: string | Messages };

const MESSAGE_LOADERS: Record<AppLocale, () => Promise<Messages>> = {
  de: async () => (await import("../../locales/de.json")).default,
  en: async () => (await import("../../locales/en.json")).default,
};

/** Returns the messages of `locale`, completed with the fallback locale's messages. */
export async function loadMessages(locale: AppLocale): Promise<Messages> {
  const fallback = await MESSAGE_LOADERS[FALLBACK_LOCALE]();
  if (locale === FALLBACK_LOCALE) {
    return fallback;
  }
  return mergeMessages(fallback, await MESSAGE_LOADERS[locale]());
}

/** Deep-merges `override` over `base`; neither input is modified. */
export function mergeMessages(base: Messages, override: Messages): Messages {
  const merged: Messages = { ...base };
  for (const [key, value] of Object.entries(override)) {
    const baseValue = merged[key];
    const bothAreGroups = typeof value === "object" && typeof baseValue === "object";
    merged[key] = bothAreGroups ? mergeMessages(baseValue, value) : value;
  }
  return merged;
}
