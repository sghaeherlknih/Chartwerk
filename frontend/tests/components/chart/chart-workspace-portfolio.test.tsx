import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ChartWorkspace } from "@/components/chart/chart-workspace";
import type { PriceLevel } from "@/components/chart/price-chart";
import { FakeEventSource } from "../../support/event-source";
import { errorResponse, jsonResponse, mockFetchWith, renderWithIntl, type FetchCall } from "../../support/render";

// The canvas chart is covered by its own test; here it only reports the markers and lines.
vi.mock("@/components/chart/price-chart", () => ({
  PriceChart: ({ markers, levels }: { markers?: { time: number; text?: string }[]; levels?: PriceLevel[] }) => (
    <div data-testid="price-chart" data-markers={JSON.stringify(markers ?? [])} data-levels={JSON.stringify((levels ?? []).map((level) => [level.title, level.price]))} />
  ),
}));

// Synthetic purchases, not real holdings: 0.5 BTC for 10,000 € in the first bar, and 0.1 BTC
// bought long after the loaded bars (no marker, but part of the list and the average).
const LOTS = {
  lots: [
    { acquiredAt: "2020-01-01T00:00:00Z", sats: 10_000_000, costCents: 500_000, costUsdCents: 550_000, estimated: false, taxFreeFrom: "2021-01-02" },
    { acquiredAt: "1970-01-01T00:20:00Z", sats: 50_000_000, costCents: 1_000_000, costUsdCents: 1_080_000, estimated: false, taxFreeFrom: "1971-01-02" },
  ],
  fetchedAt: "2026-12-03T09:00:00Z",
  stale: false,
};

const page = (symbol: string, quote: string) => ({
  symbol: { symbol, base: "BTC", quote, pricePrecision: 2, assetClass: "crypto" },
  interval: "15m",
  candles: [
    { time: 900, open: 30_000, high: 31_000, low: 29_000, close: 30_500, volume: 2 },
    { time: 1800, open: 30_500, high: 41_000, low: 30_000, close: 40_000, volume: 2 },
  ],
});

function mockBackend(symbol: string, quote: string, portfolio: () => Response): FetchCall[] {
  return mockFetchWith((call) => {
    if (call.url.startsWith("/api/v1/portfolio/lots")) return portfolio();
    if (call.url.startsWith("/api/v1/market/candles")) return jsonResponse(200, page(symbol, quote));
    if (call.url.startsWith("/api/v1/drawings")) return jsonResponse(200, { items: [] });
    if (call.url.startsWith("/api/v1/watchlists")) return jsonResponse(200, { items: [] });
    if (call.url.startsWith("/api/v1/market/tickers")) return jsonResponse(200, { items: [] });
    throw new Error(`Unexpected request to ${call.url}`);
  });
}

function showSymbol(symbol: string) {
  window.localStorage.setItem("chart-workspace:v1", JSON.stringify({ symbol, interval: "15m" }));
}

const chart = () => screen.getByTestId("price-chart");
const markersOf = () => JSON.parse(chart().dataset.markers ?? "[]") as { time: number; text?: string }[];
const levelsOf = () => JSON.parse(chart().dataset.levels ?? "[]") as [string, number][];

describe("ChartWorkspace with the purchases from BTCTracker", () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    window.localStorage.clear();
  });

  it("marks the purchases in the BTCEUR chart and lists them with the gain at the current price", async () => {
    showSymbol("BTCEUR");
    mockBackend("BTCEUR", "EUR", () => jsonResponse(200, LOTS));
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();

    await waitFor(() => expect(markersOf()).toEqual([{ time: 900, position: "belowBar", shape: "arrowUp", color: "#f7931a", text: "Kauf 0,5 BTC" }]));
    // Average over both purchases: 15,000 € for 0.6 BTC.
    expect(levelsOf()).toEqual([["Ø Kauf", 25_000]]);

    await user.click(screen.getByRole("button", { name: "Meine Käufe" }));

    const panel = screen.getByRole("region", { name: "Meine Käufe" });
    const totals = within(panel).getByLabelText("Summen");
    // 0.6 BTC at 40,000 € = 24,000 €, cost 15,000 €.
    expect(within(totals).getByText("24.000,00 €")).toBeInTheDocument();
    expect(within(totals).getByText("+9.000,00 € (+60,00 %)")).toBeInTheDocument();
    expect(within(panel).getAllByRole("row")).toHaveLength(3);
  });

  it("leaves the purchases off the chart when hidden, keeps the list and remembers it", async () => {
    showSymbol("BTCEUR");
    mockBackend("BTCEUR", "EUR", () => jsonResponse(200, LOTS));
    const view = renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await waitFor(() => expect(markersOf()).toHaveLength(1));

    await user.click(screen.getByRole("button", { name: "Käufe im Chart" }));

    expect(markersOf()).toEqual([]);
    expect(levelsOf()).toEqual([]);
    expect(screen.getByRole("button", { name: "Käufe im Chart" })).toHaveAttribute("aria-pressed", "false");
    await user.click(screen.getByRole("button", { name: "Meine Käufe" }));
    expect(within(screen.getByRole("region", { name: "Meine Käufe" })).getAllByRole("row")).toHaveLength(3);

    // Still hidden after a reload.
    view.unmount();
    renderWithIntl(<ChartWorkspace />);
    await waitFor(() => expect(screen.getByRole("button", { name: "Käufe im Chart" })).toHaveAttribute("aria-pressed", "false"));
    expect(markersOf()).toEqual([]);

    await user.click(screen.getByRole("button", { name: "Käufe im Chart" }));
    expect(markersOf()).toHaveLength(1);
    expect(levelsOf()).toEqual([["Ø Kauf", 25_000]]);
  });

  it("uses the dollar cost in the BTCUSD chart", async () => {
    showSymbol("BTCUSD");
    mockBackend("BTCUSD", "USD", () => jsonResponse(200, LOTS));
    renderWithIntl(<ChartWorkspace />);

    await waitFor(() => expect(levelsOf()).toEqual([["Ø Kauf", (5_500 + 10_800) / 0.6]]));
  });

  it("shows nothing when the account may not see the purchases, and stops asking", async () => {
    showSymbol("BTCEUR");
    const calls = mockBackend("BTCEUR", "EUR", () => errorResponse(404, "request.not_found"));
    renderWithIntl(<ChartWorkspace />);

    await waitFor(() => expect(calls.some((call) => call.url === "/api/v1/portfolio/lots")).toBe(true));
    await screen.findByText("BTC/EUR");
    expect(screen.queryByRole("button", { name: "Meine Käufe" })).not.toBeInTheDocument();
    expect(markersOf()).toEqual([]);
    expect(levelsOf()).toEqual([]);
    expect(calls.filter((call) => call.url === "/api/v1/portfolio/lots")).toHaveLength(1);
  });

  it("does not ask for the purchases in other charts", async () => {
    showSymbol("BTCUSDT");
    const calls = mockBackend("BTCUSDT", "USDT", () => jsonResponse(200, LOTS));
    renderWithIntl(<ChartWorkspace />);

    await screen.findByText("BTC/USDT");
    expect(calls.some((call) => call.url.startsWith("/api/v1/portfolio"))).toBe(false);
    expect(screen.queryByRole("button", { name: "Meine Käufe" })).not.toBeInTheDocument();
  });
});
