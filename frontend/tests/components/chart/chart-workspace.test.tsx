import { act, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { ChartWorkspace } from "@/components/chart/chart-workspace";
import { FakeEventSource } from "../../support/event-source";
import { errorResponse, jsonResponse, mockFetch, renderWithIntl } from "../../support/render";

// The canvas chart is covered by its own test; here it only reports what it would draw.
vi.mock("@/components/chart/price-chart", () => ({
  PriceChart: ({ candles, chartType }: { candles: unknown[]; chartType: string; indicators: unknown[] }) => (
    <div data-testid="price-chart" data-bars={candles.length} data-type={chartType} />
  ),
}));

const PAGE = {
  symbol: { symbol: "BTCUSDT", base: "BTC", quote: "USDT", pricePrecision: 2 },
  interval: "15m",
  candles: [{ time: 60, open: 100, high: 110, low: 90, close: 105, volume: 2 }],
};

describe("ChartWorkspace", () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    window.localStorage.clear();
  });

  it("loads the default symbol and shows its live state", async () => {
    mockFetch(jsonResponse(200, PAGE));
    renderWithIntl(<ChartWorkspace />);

    expect(screen.getByText(de.chart.loading)).toBeInTheDocument();
    expect(await screen.findByText("BTC/USDT")).toBeInTheDocument();
    expect(screen.queryByText(de.chart.loading)).not.toBeInTheDocument();
    expect(screen.getByTestId("price-chart")).toHaveAttribute("data-bars", "1");

    act(() => FakeEventSource.latest().emit("status", { state: "live" }));
    expect(screen.getByText(de.chart.connection.live)).toBeInTheDocument();
  });

  it("remembers the chosen timeframe and style", async () => {
    mockFetch(jsonResponse(200, PAGE), jsonResponse(200, { ...PAGE, interval: "1h" }));
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");

    await user.click(screen.getByRole("button", { name: "Zeitrahmen 1H" }));

    await waitFor(() => expect(FakeEventSource.latest().url).toContain("interval=1h"));
    expect(JSON.parse(window.localStorage.getItem("chart-workspace:v1") ?? "{}").interval).toBe("1h");
  });

  it("adds indicators from the picker and lists them in the legend", async () => {
    mockFetch(jsonResponse(200, PAGE));
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");

    await user.click(screen.getByRole("button", { name: de.chart.indicators }));
    await user.click(await screen.findByRole("button", { name: /^RSI\s*Relative Strength Index$/ }));
    await user.keyboard("{Escape}");

    expect(await screen.findByText("RSI 14 close")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "RSI entfernen" }));
    expect(screen.queryByText("RSI 14 close")).not.toBeInTheDocument();
  });

  it("offers retry and another symbol when loading fails", async () => {
    mockFetch(errorResponse(503, "market.unavailable"), jsonResponse(200, PAGE));
    renderWithIntl(<ChartWorkspace />);

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(de.errors.market.unavailable);
    await userEvent.setup().click(screen.getByRole("button", { name: de.chart.retry }));

    expect(await screen.findByText("BTC/USDT")).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });
});
