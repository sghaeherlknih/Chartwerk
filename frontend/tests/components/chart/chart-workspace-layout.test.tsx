import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { ChartWorkspace } from "@/components/chart/chart-workspace";
import { FakeEventSource } from "../../support/event-source";
import { jsonResponse, mockFetchWith, renderWithIntl } from "../../support/render";

vi.mock("@/components/chart/price-chart", () => ({
  PriceChart: ({ candles }: { candles: unknown[] }) => <div data-testid="price-chart" data-bars={candles.length} />,
}));

const STORAGE_KEY = "chart-workspace:v1";

function page(symbol: string) {
  return {
    symbol: { symbol, base: symbol.replace("USDT", ""), quote: "USDT", pricePrecision: 2 },
    interval: "15m",
    candles: [{ time: 60, open: 100, high: 110, low: 90, close: 105, volume: 2 }],
  };
}

function backend() {
  return mockFetchWith((call) => {
    if (call.url.startsWith("/api/v1/market/candles")) return jsonResponse(200, page(new URL(call.url, "http://x").searchParams.get("symbol") ?? "BTCUSDT"));
    if (call.url.startsWith("/api/v1/drawings")) return jsonResponse(200, { items: [] });
    if (call.url.startsWith("/api/v1/market/symbols")) return jsonResponse(200, { items: [{ symbol: "DOGEUSDT", base: "DOGE", quote: "USDT", pricePrecision: 5 }] });
    throw new Error(`Unexpected request to ${call.url}`);
  });
}

const panes = () => Array.from(document.querySelectorAll<HTMLElement>("[data-pane]"));

describe("ChartWorkspace layouts", () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    window.localStorage.clear();
  });

  it("shows two independent charts side by side", async () => {
    backend();
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");

    await user.click(screen.getByRole("button", { name: de.chart.layout }));
    await user.click(screen.getByRole("menuitemradio", { name: de.chart.layouts["2h"] }));

    expect(await screen.findByText("ETH/USDT")).toBeInTheDocument();
    expect(panes()).toHaveLength(2);
    expect(screen.getAllByTestId("price-chart")).toHaveLength(2);
    expect(JSON.parse(window.localStorage.getItem(STORAGE_KEY) ?? "{}").layout).toBe("2h");
    expect(FakeEventSource.instances.map((source) => source.url)).toEqual(
      expect.arrayContaining([expect.stringContaining("symbol=BTCUSDT"), expect.stringContaining("symbol=ETHUSDT")]),
    );
  });

  it("makes a pane active on click and changes only that pane", async () => {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify({ layout: "2h" }));
    backend();
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("ETH/USDT");
    // Screen-wide buttons exist once, in the active pane.
    expect(screen.getAllByRole("button", { name: de.chart.watchlist })).toHaveLength(1);
    expect(within(panes()[0]).getByRole("button", { name: de.chart.watchlist })).toBeInTheDocument();

    await user.click(within(panes()[1]).getByRole("button", { name: "Zeitrahmen 1H" }));
    expect(JSON.parse(window.localStorage.getItem(STORAGE_KEY) ?? "{}").activePane).toBe(1);
    expect(within(panes()[1]).getByRole("button", { name: de.chart.watchlist })).toBeInTheDocument();
    await waitFor(() => expect(within(panes()[1]).getByRole("button", { name: "Zeitrahmen 1H" })).toHaveAttribute("aria-pressed", "true"));
    expect(within(panes()[0]).getByRole("button", { name: "Zeitrahmen 15m" })).toHaveAttribute("aria-pressed", "true");

    const stored = JSON.parse(window.localStorage.getItem(STORAGE_KEY) ?? "{}");
    expect(stored.interval).toBe("15m");
    expect(stored.extraPanes[0].interval).toBe("1h");
  });

  it("shows only the active chart with tabs on phones", async () => {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify({ layout: "4" }));
    vi.stubGlobal("matchMedia", (query: string) => ({ matches: query.includes("max-width"), addEventListener: vi.fn(), removeEventListener: vi.fn() }));
    backend();
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");

    expect(panes()).toHaveLength(1);
    const tabs = screen.getByRole("tablist", { name: de.chart.panes });
    expect(within(tabs).getAllByRole("tab").map((tab) => tab.textContent)).toEqual(["1 · BTCUSDT", "2 · ETHUSDT", "3 · SOLUSDT", "4 · BNBUSDT"]);
    await user.click(within(tabs).getByRole("tab", { name: "3 · SOLUSDT" }));

    expect(await screen.findByText("SOL/USDT")).toBeInTheDocument();
    expect(panes()).toHaveLength(1);
  });
});
