/**
 * Locale configuration and resolution. The app has no locale in its URLs; the locale comes from a
 * cookie the user can set, otherwise from the browser's Accept-Language header.
 */

export const SUPPORTED_LOCALES = ["de", "en"] as const;

export type AppLocale = (typeof SUPPORTED_LOCALES)[number];

/** Locale used when neither the cookie nor the browser names a supported one. */
export const DEFAULT_LOCALE: AppLocale = "de";

/** Locale whose messages fill any key missing from the active locale (i18n.md). */
export const FALLBACK_LOCALE: AppLocale = "en";

/** Cookie that stores the user's explicit language choice. */
export const LOCALE_COOKIE = "NEXT_LOCALE";

/** Caps the header length so a hostile client cannot make parsing expensive. */
const MAX_ACCEPT_LANGUAGE_LENGTH = 512;

/** Type guard for values that name a supported locale exactly. */
export function isSupportedLocale(value: unknown): value is AppLocale {
  return typeof value === "string" && (SUPPORTED_LOCALES as readonly string[]).includes(value);
}

/**
 * Picks the locale for a request.
 *
 * @param cookieValue - value of the locale cookie, if any
 * @param acceptLanguage - raw Accept-Language header, if any
 * @returns the cookie locale when supported, else the best supported browser language, else the default
 */
export function resolveLocale(cookieValue: string | undefined, acceptLanguage: string | null): AppLocale {
  if (isSupportedLocale(cookieValue)) {
    return cookieValue;
  }
  return preferredBrowserLocale(acceptLanguage) ?? DEFAULT_LOCALE;
}

/** Returns the supported locale with the highest quality value in the header, if any. */
function preferredBrowserLocale(acceptLanguage: string | null): AppLocale | undefined {
  if (!acceptLanguage || acceptLanguage.length > MAX_ACCEPT_LANGUAGE_LENGTH) {
    return undefined;
  }
  const ranked = acceptLanguage
    .split(",")
    .map(parseLanguageRange)
    .filter((entry) => entry.quality > 0)
    .sort((a, b) => b.quality - a.quality);
  return ranked.map((entry) => entry.language).find(isSupportedLocale);
}

/** Parses one "de-DE;q=0.8" entry into its primary language and quality. */
function parseLanguageRange(range: string): { language: string; quality: number } {
  const [tag, ...parameters] = range.trim().split(";");
  const language = tag.split("-")[0].toLowerCase();
  const qualityParameter = parameters.map((p) => p.trim()).find((p) => p.startsWith("q="));
  const quality = qualityParameter ? Number.parseFloat(qualityParameter.slice(2)) : 1;
  return { language, quality: Number.isFinite(quality) ? quality : 0 };
}
