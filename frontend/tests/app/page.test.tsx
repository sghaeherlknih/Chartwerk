import { render, screen } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import { describe, expect, it } from "vitest";
import de from "../../locales/de.json";
import en from "../../locales/en.json";
import HomePage from "@/app/page";
import { BRAND } from "../../brand.config";

function renderHome(locale: "de" | "en", messages: typeof de) {
  return render(
    <NextIntlClientProvider locale={locale} messages={messages}>
      <HomePage />
    </NextIntlClientProvider>,
  );
}

describe("HomePage", () => {
  it("shows the brand and the German status texts", () => {
    renderHome("de", de);

    expect(screen.getByText(BRAND.name)).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 1, name: de.home.title })).toBeInTheDocument();
    expect(screen.getByText(de.home.statusValue)).toBeInTheDocument();
  });

  it("switches every text with the locale", () => {
    renderHome("en", en);

    expect(screen.getByRole("heading", { level: 1, name: en.home.title })).toBeInTheDocument();
    expect(screen.queryByText(de.home.title)).not.toBeInTheDocument();
  });

  it("uses landmarks so screen readers can navigate the page", () => {
    renderHome("de", de);

    expect(screen.getByRole("banner")).toBeInTheDocument();
    expect(screen.getByRole("main")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: de.home.title })).toBeInTheDocument();
  });
});
