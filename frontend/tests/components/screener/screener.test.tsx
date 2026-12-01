import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { Screener } from "@/components/screener/screener";
import type { ScreenerRow } from "@/features/screener/use-screener";
import { errorResponse, jsonResponse, mockFetchWith, renderWithIntl, type FetchCall } from "../../support/render";

const router = vi.hoisted(() => ({ push: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => router, usePathname: () => "/screener" }));

const LIST_ID = "5e5e5e5e-5e5e-4e5e-8e5e-5e5e5e5e5e5e";

function row(symbol: string, base: string, change: number, volume: number): ScreenerRow {
  return {
    symbol,
    base,
    quote: "USDT",
    pricePrecision: 2,
    lastPrice: 105,
    changePercent: change,
    highPrice: 110,
    lowPrice: 90,
    quoteVolume: volume,
    trades: 5000,
    rangePercent: 22.22,
    rangePosition: 75,
  };
}

const ROWS = [row("BTCUSDT", "BTC", 5, 2_000_000_000), row("ETHUSDT", "ETH", -3.5, 900_000_000)];

function backend(options: { total?: number; failScreener?: boolean } = {}): FetchCall[] {
  return mockFetchWith((call) => {
    if (call.url.startsWith("/api/v1/market/screener")) {
      if (options.failScreener) return errorResponse(503, "market.unavailable");
      return jsonResponse(200, { items: ROWS, total: options.total ?? ROWS.length, quotes: ["USDT", "BTC"], updatedAt: "2026-12-01T11:00:00Z", stale: false });
    }
    if (call.url === "/api/v1/watchlists" && call.method === "GET") return jsonResponse(200, { items: [{ id: LIST_ID, name: "Krypto", symbols: ["ETHUSDT"] }] });
    if (call.method === "PATCH") return jsonResponse(200, { id: LIST_ID, name: "Krypto", ...(call.body as object) });
    throw new Error(`Unexpected request to ${call.url}`);
  });
}

function screenerQueries(calls: FetchCall[]): Record<string, string>[] {
  return calls.filter((call) => call.url.startsWith("/api/v1/market/screener")).map((call) => Object.fromEntries(new URL(call.url, "http://localhost").searchParams));
}

function renderScreener() {
  renderWithIntl(<Screener />);
  return userEvent.setup();
}

describe("Screener", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    window.localStorage.clear();
    router.push.mockReset();
  });

  it("lists the symbols with their statistics", async () => {
    const calls = backend();
    renderScreener();

    const table = await screen.findByRole("table", { name: de.screener.results });
    await within(table).findByText("BTC");
    const rows = within(table).getAllByRole("row");
    expect(rows).toHaveLength(3);
    expect(rows[1]).toHaveTextContent("BTC/USDT");
    expect(rows[1]).toHaveTextContent("105,00");
    expect(rows[1]).toHaveTextContent("+5,00 %");
    expect(rows[2]).toHaveTextContent("-3,50 %");
    expect(within(rows[1]).getByRole("img", { name: "Bei 75 % zwischen Tagestief und Tageshoch" })).toBeInTheDocument();
    expect(screen.getByText("1–2 von 2")).toBeInTheDocument();
    expect(screenerQueries(calls)[0]).toEqual({ sort: "quoteVolume", order: "desc", limit: "50", quote: "USDT", minVolume: "1000000" });
  });

  it("sorts by a column and flips the order on a second click", async () => {
    const calls = backend();
    const user = renderScreener();
    await screen.findByText("1–2 von 2");

    const header = screen.getByRole("columnheader", { name: de.screener.columns.changePercent });
    await user.click(within(header).getByRole("button"));
    await waitFor(() => expect(screenerQueries(calls).at(-1)).toMatchObject({ sort: "changePercent", order: "desc" }));
    expect(header).toHaveAttribute("aria-sort", "descending");

    await user.click(within(header).getByRole("button"));
    await waitFor(() => expect(screenerQueries(calls).at(-1)).toMatchObject({ sort: "changePercent", order: "asc" }));
    expect(header).toHaveAttribute("aria-sort", "ascending");
  });

  it("filters and remembers the filters", async () => {
    const calls = backend();
    const user = renderScreener();
    await screen.findByText("1–2 von 2");

    await user.selectOptions(screen.getByRole("combobox", { name: de.screener.change }), de.screener.changePresets.gainers);
    await user.selectOptions(screen.getByRole("combobox", { name: de.screener.quote }), de.screener.allQuotes);
    await user.type(screen.getByRole("searchbox", { name: de.screener.search }), "eth");

    await waitFor(() => expect(screenerQueries(calls).at(-1)).toEqual({ sort: "quoteVolume", order: "desc", limit: "50", minVolume: "1000000", minChange: "0.01", query: "ETH" }));
    expect(JSON.parse(window.localStorage.getItem("screener:v1") ?? "{}")).toMatchObject({ change: "gainers", quote: "", search: "ETH" });
  });

  it("pages through many results", async () => {
    const calls = backend({ total: 120 });
    const user = renderScreener();
    await screen.findByText("1–50 von 120");

    await user.click(screen.getByRole("button", { name: de.screener.next }));

    await waitFor(() => expect(screenerQueries(calls).at(-1)).toMatchObject({ offset: "50" }));
    expect(screen.getByText("51–100 von 120")).toBeInTheDocument();
  });

  it("opens a symbol in the active chart pane", async () => {
    backend();
    window.localStorage.setItem("chart-workspace:v1", JSON.stringify({ symbol: "SOLUSDT", layout: "2h", activePane: 1, extraPanes: [{ symbol: "XRPUSDT" }] }));
    const user = renderScreener();

    await user.click(await screen.findByRole("button", { name: "BTC/USDT im Chart öffnen" }));

    const stored = JSON.parse(window.localStorage.getItem("chart-workspace:v1") ?? "{}");
    expect(stored.symbol).toBe("SOLUSDT");
    expect(stored.extraPanes[0].symbol).toBe("BTCUSDT");
    expect(router.push).toHaveBeenCalledWith("/");
  });

  it("adds a symbol to a watchlist", async () => {
    const calls = backend();
    const user = renderScreener();

    await user.click(await screen.findByRole("button", { name: "Aktionen für BTC/USDT" }));
    await user.click(await screen.findByRole("menuitemcheckbox", { name: "Krypto" }));

    await waitFor(() => expect(calls.find((call) => call.method === "PATCH")?.body).toEqual({ symbols: ["ETHUSDT", "BTCUSDT"] }));
    expect(screen.getByRole("menuitemcheckbox", { name: "Krypto" })).toHaveAttribute("aria-checked", "true");
  });

  it("explains when market data is unavailable", async () => {
    backend({ failScreener: true });
    renderScreener();

    expect(await screen.findByRole("alert")).toHaveTextContent(/.+/);
    expect(screen.queryByText(de.screener.loading)).not.toBeInTheDocument();
  });
});
