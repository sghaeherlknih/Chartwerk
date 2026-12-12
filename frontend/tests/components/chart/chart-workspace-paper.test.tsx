import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { ChartWorkspace } from "@/components/chart/chart-workspace";
import type { PriceLevel } from "@/components/chart/price-chart";
import { PaperProvider } from "@/features/paper/paper-provider";
import { FakeEventSource } from "../../support/event-source";
import { SNAPSHOT } from "../../support/paper";
import { jsonResponse, mockFetchWith, renderWithIntl } from "../../support/render";

vi.mock("@/components/chart/price-chart", () => ({
  PriceChart: ({ levels }: { levels?: PriceLevel[] }) => (
    <div data-testid="price-chart" data-levels={(levels ?? []).map((level) => `${level.title}@${level.price}`).join("|")} />
  ),
}));

const PAGE = {
  symbol: { symbol: "BTCUSDT", base: "BTC", quote: "USDT", pricePrecision: 2 },
  interval: "15m",
  candles: [{ time: 60, open: 100, high: 110, low: 90, close: 105, volume: 2 }],
};

function backend(page: object = PAGE) {
  return mockFetchWith((call) => {
    if (call.url.startsWith("/api/v1/market/candles")) return jsonResponse(200, page);
    if (call.url.startsWith("/api/v1/drawings")) return jsonResponse(200, { items: [] });
    if (call.url === "/api/v1/paper/account") return jsonResponse(200, SNAPSHOT);
    if (call.url.startsWith("/api/v1/paper/history")) return jsonResponse(200, { items: [] });
    if (call.url.startsWith("/api/v1/market/tickers")) return jsonResponse(200, { items: [] });
    throw new Error(`Unexpected request to ${call.url}`);
  });
}

describe("ChartWorkspace with paper trading", () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    window.localStorage.clear();
  });

  it("draws position, take-profit and open orders and opens the trading panel", async () => {
    backend();
    renderWithIntl(
      <PaperProvider>
        <ChartWorkspace />
      </PaperProvider>,
    );
    await screen.findByText("BTC/USDT");

    await waitFor(() => expect(screen.getByTestId("price-chart")).toHaveAttribute("data-levels", "Position Long@60000|TP@65000|Limit Verkaufen@70000"));
    await userEvent.setup().click(screen.getByRole("button", { name: de.chart.trade }));

    expect(screen.getByRole("complementary", { name: de.paper.panel })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: de.chart.trade })).toHaveAttribute("aria-pressed", "true");
  });

  it("offers no order ticket for a commodity contract, though it is quoted in USDT", async () => {
    window.localStorage.setItem("chart-workspace:v1", JSON.stringify({ symbol: "XAUUSDT", interval: "15m" }));
    backend({ ...PAGE, symbol: { symbol: "XAUUSDT", base: "XAU", quote: "USDT", pricePrecision: 2, assetClass: "commodity", name: "Gold" } });
    renderWithIntl(
      <PaperProvider>
        <ChartWorkspace />
      </PaperProvider>,
    );
    await screen.findByText("XAU/USDT");

    await userEvent.setup().click(screen.getByRole("button", { name: de.chart.trade }));

    expect(await screen.findByText("Paper-Trading geht nur mit Krypto-Paaren in USDT, nicht mit Rohstoffen.")).toBeInTheDocument();
    expect(screen.queryByRole("form", { name: de.paper.ticket })).not.toBeInTheDocument();
  });
});