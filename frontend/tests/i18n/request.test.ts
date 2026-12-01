// @vitest-environment node
import { beforeEach, describe, expect, it, vi } from "vitest";
import de from "../../locales/de.json";
import en from "../../locales/en.json";

const requestState = vi.hoisted(() => ({
  cookie: undefined as string | undefined,
  acceptLanguage: null as string | null,
}));

// next/headers only works inside a real Next.js request; the test supplies the two values the
// configuration reads.
vi.mock("next/headers", () => ({
  cookies: async () => ({
    get: (name: string) =>
      name === "NEXT_LOCALE" && requestState.cookie !== undefined ? { value: requestState.cookie } : undefined,
  }),
  headers: async () => ({
    get: (name: string) => (name === "accept-language" ? requestState.acceptLanguage : null),
  }),
}));

// Vitest resolves next-intl's client build, whose getRequestConfig throws outside React Server
// Components. The server build simply returns the callback, so the mock does the same.
vi.mock("next-intl/server", () => ({
  getRequestConfig: <T,>(createRequestConfig: T): T => createRequestConfig,
}));

const { default: requestConfig } = await import("@/i18n/request");

async function resolveRequest() {
  return requestConfig({ requestLocale: Promise.resolve(undefined) });
}

describe("i18n request configuration", () => {
  beforeEach(() => {
    requestState.cookie = undefined;
    requestState.acceptLanguage = null;
  });

  it("uses the locale cookie and its messages", async () => {
    requestState.cookie = "en";

    const config = await resolveRequest();

    expect(config.locale).toBe("en");
    expect(config.messages).toEqual(en);
  });

  it("falls back to the browser language", async () => {
    requestState.acceptLanguage = "de-DE,de;q=0.9,en;q=0.5";

    const config = await resolveRequest();

    expect(config.locale).toBe("de");
    expect((config.messages as typeof de).login.title).toBe(de.login.title);
  });

  it("defaults to German without any hint", async () => {
    const config = await resolveRequest();

    expect(config.locale).toBe("de");
  });
});
