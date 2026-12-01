import { describe, expect, it } from "vitest";
import { DEFAULT_LOCALE, isSupportedLocale, resolveLocale } from "@/i18n/locale";

describe("resolveLocale", () => {
  it("prefers a supported cookie value over the browser language", () => {
    expect(resolveLocale("en", "de-DE,de;q=0.9")).toBe("en");
  });

  it("ignores an unsupported cookie value", () => {
    expect(resolveLocale("fr", "en-US,en;q=0.9")).toBe("en");
  });

  it("picks the supported browser language with the highest quality", () => {
    expect(resolveLocale(undefined, "fr-FR;q=1, en;q=0.5, de;q=0.8")).toBe("de");
  });

  it("matches a regional tag by its primary language", () => {
    expect(resolveLocale(undefined, "en-GB")).toBe("en");
  });

  it("skips languages with quality zero", () => {
    expect(resolveLocale(undefined, "en;q=0, fr")).toBe(DEFAULT_LOCALE);
  });

  it("falls back to the default when nothing matches", () => {
    expect(resolveLocale(undefined, "ja-JP")).toBe(DEFAULT_LOCALE);
    expect(resolveLocale(undefined, null)).toBe(DEFAULT_LOCALE);
    expect(resolveLocale(undefined, "")).toBe(DEFAULT_LOCALE);
  });

  it("treats malformed quality values as unusable instead of throwing", () => {
    expect(resolveLocale(undefined, "en;q=abc, de;q=0.3")).toBe("de");
  });

  it("refuses to parse oversized headers", () => {
    const oversized = "en," + "x".repeat(1000);
    expect(resolveLocale(undefined, oversized)).toBe(DEFAULT_LOCALE);
  });
});

describe("isSupportedLocale", () => {
  it("accepts only exact supported locale codes", () => {
    expect(isSupportedLocale("de")).toBe(true);
    expect(isSupportedLocale("en")).toBe(true);
    expect(isSupportedLocale("EN")).toBe(false);
    expect(isSupportedLocale("de-DE")).toBe(false);
    expect(isSupportedLocale(undefined)).toBe(false);
    expect(isSupportedLocale(42)).toBe(false);
  });
});
