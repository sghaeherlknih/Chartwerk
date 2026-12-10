import { renderHook } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import type { ReactNode } from "react";
import { describe, expect, it } from "vitest";
import { useAlertText } from "@/features/alerts/use-alert-text";
import de from "../../../locales/de.json";
import en from "../../../locales/en.json";

function wrapperFor(locale: "de" | "en") {
  return function Wrapper({ children }: { children: ReactNode }) {
    return (
      <NextIntlClientProvider locale={locale} messages={locale === "de" ? de : en} timeZone="Europe/Berlin">
        {children}
      </NextIntlClientProvider>
    );
  };
}

describe("useAlertText", () => {
  it("names what an alert watches only when it is not the price", () => {
    const { result } = renderHook(() => useAlertText(), { wrapper: wrapperFor("de") });
    const text = result.current;

    expect(text.title("BTCUSDT", undefined, "crossingUp", 106000)).toBe("BTCUSDT kreuzt nach oben 106.000,00");
    expect(text.title("BTCUSDT", "openInterestChange24h", "below", -5)).toBe("BTCUSDT OI-Veränderung 24 Std. unter -5,00 %");
    expect(text.metricName("price")).toBe("");
    expect(text.value("price", 106012.5)).toBe("Kurs 106.012,50");
    expect(text.value("funding", 0.0612)).toBe("Wert 0,0612 %");
  });

  it("speaks the user's language", () => {
    const { result } = renderHook(() => useAlertText(), { wrapper: wrapperFor("en") });

    expect(result.current.title("ETHUSDT", "funding", "above", 0.05)).toBe("ETHUSDT funding above 0.05 %");
    expect(result.current.value("funding", -0.01)).toBe("Value -0.01 %");
  });
});
