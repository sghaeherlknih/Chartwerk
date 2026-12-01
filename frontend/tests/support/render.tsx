/**
 * Test helpers: render with German translations, and fake backend responses for `fetch`.
 */
import { render, type RenderResult } from "@testing-library/react";
import { NextIntlClientProvider } from "next-intl";
import type { ReactElement } from "react";
import { vi } from "vitest";
import de from "../../locales/de.json";

export function renderWithIntl(ui: ReactElement): RenderResult {
  return render(
    <NextIntlClientProvider locale="de" messages={de} timeZone="Europe/Berlin">
      {ui}
    </NextIntlClientProvider>,
  );
}

export function jsonResponse(status: number, body: unknown): Response {
  return new Response(body === null ? null : JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

export function errorResponse(status: number, code: string, fields?: { field: string; code: string }[]): Response {
  return jsonResponse(status, { error: { code, message: "synthetic", fields } });
}

type FetchCall = { url: string; method: string; headers: Record<string, string>; body: unknown };

/**
 * Replaces global fetch with a queue of canned responses and records every request.
 * The backend is the external boundary of these component tests.
 */
export function mockFetch(...responses: Response[]): FetchCall[] {
  const calls: FetchCall[] = [];
  const queue = [...responses];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init: RequestInit = {}) => {
      calls.push({
        url,
        method: init.method ?? "GET",
        headers: (init.headers ?? {}) as Record<string, string>,
        body: typeof init.body === "string" ? JSON.parse(init.body) : undefined,
      });
      const next = queue.shift();
      if (!next) {
        throw new Error(`Unexpected request to ${url}`);
      }
      return next;
    }),
  );
  return calls;
}
