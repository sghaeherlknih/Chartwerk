import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { ChartWorkspace } from "@/components/chart/chart-workspace";
import type { ChartDrawings } from "@/components/chart/price-chart";
import type { Drawing } from "@/features/drawings/types";
import { FakeEventSource } from "../../support/event-source";
import { errorResponse, jsonResponse, mockFetchWith, renderWithIntl, type FetchCall } from "../../support/render";

const TREND_ID = "11111111-1111-4111-8111-111111111111";
const TEXT_ID = "22222222-2222-4222-8222-222222222222";

const drawingOf = (id: string, kind: Drawing["kind"], points: Drawing["points"]): Drawing => ({
  id,
  symbol: "BTCUSDT",
  kind,
  points,
  style: { color: "#f9ad2b", width: 2, lineStyle: "solid" },
  text: "",
  locked: false,
  visible: true,
});

// The canvas chart is covered by its own test; here it only reports what it would draw and lets
// the test complete drawings as the drawing layer would.
vi.mock("@/components/chart/price-chart", () => ({
  PriceChart: ({ candles, chartType, drawings, markers }: { candles: unknown[]; chartType: string; indicators: unknown[]; drawings: ChartDrawings; markers?: unknown[] }) => (
    <div
      data-markers={markers?.length ?? 0}
      data-testid="price-chart"
      data-bars={candles.length}
      data-type={chartType}
      data-tool={drawings.tool ?? ""}
      data-drawings={drawings.items.length}
      data-selected={drawings.selectedId ?? ""}
      data-hidden={String(drawings.hidden)}
    >
      <button
        type="button"
        onClick={() =>
          drawings.onCreate(
            drawingOf(TREND_ID, "trendLine", [
              { time: 60, price: 100 },
              { time: 120, price: 110 },
            ]),
          )
        }
      >
        fake: finish trend line
      </button>
      <button type="button" onClick={() => drawings.onCreate(drawingOf(TEXT_ID, "text", [{ time: 60, price: 100 }]))}>
        fake: place text
      </button>
    </div>
  ),
}));

/** Market responses in order; drawing requests are answered from `stored` and recorded. */
function mockBackend(market: Response[], stored: Drawing[] = []): FetchCall[] {
  const queue = [...market];
  return mockFetchWith((call) => {
    if (call.url.startsWith("/api/v1/drawings")) {
      return call.method === "GET" ? jsonResponse(200, { items: stored }) : new Response(null, { status: 204 });
    }
    if (call.url.startsWith("/api/v1/watchlists")) {
      return jsonResponse(200, { items: [{ id: "5a5a5a5a-5a5a-4a5a-8a5a-5a5a5a5a5a5a", name: "Krypto", symbols: ["BTCUSDT", "ETHUSDT"] }] });
    }
    if (call.url.startsWith("/api/v1/market/tickers")) {
      return jsonResponse(200, { items: [] });
    }
    const next = queue.shift();
    if (!next) {
      throw new Error(`Unexpected request to ${call.url}`);
    }
    return next;
  });
}

const drawingWrites = (calls: FetchCall[]) =>
  calls.filter((call) => call.url.startsWith("/api/v1/drawings") && call.method !== "GET").map((call) => `${call.method} ${call.url}`);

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
    mockBackend([jsonResponse(200, PAGE)]);
    renderWithIntl(<ChartWorkspace />);

    expect(screen.getByText(de.chart.loading)).toBeInTheDocument();
    expect(await screen.findByText("BTC/USDT")).toBeInTheDocument();
    expect(screen.queryByText(de.chart.loading)).not.toBeInTheDocument();
    expect(screen.getByTestId("price-chart")).toHaveAttribute("data-bars", "1");

    act(() => FakeEventSource.latest().emit("status", { state: "live" }));
    expect(screen.getByText(de.chart.connection.live)).toBeInTheDocument();
  });

  it("remembers the chosen timeframe and style", async () => {
    mockBackend([jsonResponse(200, PAGE), jsonResponse(200, { ...PAGE, interval: "1h" })]);
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");

    await user.click(screen.getByRole("button", { name: "Zeitrahmen 1H" }));

    await waitFor(() => expect(FakeEventSource.latest().url).toContain("interval=1h"));
    expect(JSON.parse(window.localStorage.getItem("chart-workspace:v1") ?? "{}").interval).toBe("1h");
  });

  it("adds indicators from the picker and lists them in the legend", async () => {
    mockBackend([jsonResponse(200, PAGE)]);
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
    mockBackend([errorResponse(503, "market.unavailable"), jsonResponse(200, PAGE)]);
    renderWithIntl(<ChartWorkspace />);

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(de.errors.market.unavailable);
    await userEvent.setup().click(screen.getByRole("button", { name: de.chart.retry }));

    expect(await screen.findByText("BTC/USDT")).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("places a drawing with a tool, selects it and saves it", async () => {
    const calls = mockBackend([jsonResponse(200, PAGE)]);
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");
    const chart = screen.getByTestId("price-chart");

    await user.click(screen.getByRole("button", { name: de.drawings.tools.trendLine }));
    expect(chart).toHaveAttribute("data-tool", "trendLine");
    expect(screen.getByRole("button", { name: de.drawings.tools.trendLine })).toHaveAttribute("aria-pressed", "true");

    await user.click(screen.getByRole("button", { name: "fake: finish trend line" }));

    expect(chart).toHaveAttribute("data-tool", "");
    expect(chart).toHaveAttribute("data-drawings", "1");
    expect(chart).toHaveAttribute("data-selected", TREND_ID);
    expect(screen.getByRole("toolbar", { name: "Eigenschaften: Trendlinie" })).toBeInTheDocument();
    await waitFor(() => expect(drawingWrites(calls)).toEqual([`PUT /api/v1/drawings/${TREND_ID}`]));
    expect(calls.at(-1)?.body).toMatchObject({ id: TREND_ID, kind: "trendLine", symbol: "BTCUSDT" });
  });

  it("undoes, redoes and deletes with the keyboard", async () => {
    const calls = mockBackend([jsonResponse(200, PAGE)]);
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");
    const chart = screen.getByTestId("price-chart");
    await user.click(screen.getByRole("button", { name: "fake: finish trend line" }));

    await user.keyboard("{Control>}z{/Control}");
    expect(chart).toHaveAttribute("data-drawings", "0");
    await user.keyboard("{Control>}y{/Control}");
    expect(chart).toHaveAttribute("data-drawings", "1");
    await user.click(screen.getByRole("button", { name: "fake: finish trend line" }));
    await user.keyboard("{Delete}");
    expect(chart).toHaveAttribute("data-drawings", "0");

    await waitFor(() =>
      expect(drawingWrites(calls)).toEqual([
        `PUT /api/v1/drawings/${TREND_ID}`,
        `DELETE /api/v1/drawings/${TREND_ID}`,
        `PUT /api/v1/drawings/${TREND_ID}`,
        `PUT /api/v1/drawings/${TREND_ID}`,
        `DELETE /api/v1/drawings/${TREND_ID}`,
      ]),
    );
  });

  it("undoes indicator changes with the keyboard, in order with drawings", async () => {
    mockBackend([jsonResponse(200, PAGE)]);
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");
    const chart = screen.getByTestId("price-chart");
    await user.click(screen.getByRole("button", { name: de.chart.indicators }));
    await user.click(await screen.findByRole("button", { name: /^RSI\s*Relative Strength Index$/ }));
    await user.keyboard("{Escape}");
    expect(await screen.findByText("RSI 14 close")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "fake: finish trend line" }));

    await user.keyboard("{Control>}z{/Control}");
    expect(chart).toHaveAttribute("data-drawings", "0");
    expect(screen.getByText("RSI 14 close")).toBeInTheDocument();
    await user.keyboard("{Control>}z{/Control}");
    expect(screen.queryByText("RSI 14 close")).not.toBeInTheDocument();

    await user.keyboard("{Control>}y{/Control}");
    expect(screen.getByText("RSI 14 close")).toBeInTheDocument();
    expect(chart).toHaveAttribute("data-drawings", "0");
    await user.keyboard("{Control>}y{/Control}");
    expect(chart).toHaveAttribute("data-drawings", "1");

    // Removing it from the legend is undone as well, also with the toolbar button.
    await user.click(screen.getByRole("button", { name: "RSI entfernen" }));
    expect(screen.queryByText("RSI 14 close")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: de.drawings.undo }));
    expect(screen.getByText("RSI 14 close")).toBeInTheDocument();
  });

  it("changes the selected drawing from the properties bar", async () => {
    const calls = mockBackend([jsonResponse(200, PAGE)]);
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");
    await user.click(screen.getByRole("button", { name: "fake: finish trend line" }));
    const bar = screen.getByRole("toolbar", { name: "Eigenschaften: Trendlinie" });

    await user.selectOptions(within(bar).getByRole("combobox", { name: de.drawings.lineStyle }), de.drawings.lineStyles.dashed);
    await user.click(within(bar).getByRole("button", { name: de.drawings.lock }));

    await waitFor(() => expect(calls.filter((call) => call.method === "PUT")).toHaveLength(3));
    expect(calls.at(-1)?.body).toMatchObject({ locked: true, style: { lineStyle: "dashed" } });
    expect(within(bar).getByRole("combobox", { name: de.drawings.lineStyle })).toBeDisabled();
  });

  it("stores a text note only once it has a text", async () => {
    const calls = mockBackend([jsonResponse(200, PAGE)]);
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");

    await user.click(screen.getByRole("button", { name: "fake: place text" }));
    await user.click(screen.getByRole("button", { name: de.drawings.cancel }));
    expect(screen.getByTestId("price-chart")).toHaveAttribute("data-drawings", "0");

    await user.click(screen.getByRole("button", { name: "fake: place text" }));
    await user.type(screen.getByRole("textbox", { name: de.drawings.textLabel }), "  Ausbruch  ");
    await user.click(screen.getByRole("button", { name: de.drawings.save }));

    expect(screen.getByTestId("price-chart")).toHaveAttribute("data-drawings", "1");
    await waitFor(() => expect(drawingWrites(calls)).toEqual([`PUT /api/v1/drawings/${TEXT_ID}`]));
    expect(calls.at(-1)?.body).toMatchObject({ kind: "text", text: "Ausbruch" });
  });

  it("deletes all drawings of the symbol after confirmation", async () => {
    const stored = [
      drawingOf(TREND_ID, "trendLine", [
        { time: 60, price: 100 },
        { time: 120, price: 110 },
      ]),
    ];
    const calls = mockBackend([jsonResponse(200, PAGE)], stored);
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");
    await waitFor(() => expect(screen.getByTestId("price-chart")).toHaveAttribute("data-drawings", "1"));

    await user.click(screen.getByRole("button", { name: de.drawings.clearAll }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("Die 1 Zeichnung auf BTCUSDT");
    await user.click(within(dialog).getByRole("button", { name: de.drawings.clearConfirm }));

    expect(screen.getByTestId("price-chart")).toHaveAttribute("data-drawings", "0");
    await waitFor(() => expect(drawingWrites(calls)).toEqual(["DELETE /api/v1/drawings?symbol=BTCUSDT"]));
    expect(screen.getByRole("button", { name: de.drawings.undo })).toBeDisabled();
  });

  it("hides drawings and shows them again when a tool is picked", async () => {
    mockBackend([jsonResponse(200, PAGE)]);
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");
    const chart = screen.getByTestId("price-chart");

    await user.click(screen.getByRole("button", { name: de.drawings.hideAll }));
    expect(chart).toHaveAttribute("data-hidden", "true");
    await user.click(screen.getByRole("button", { name: de.drawings.tools.rectangle }));
    expect(chart).toHaveAttribute("data-hidden", "false");

    fireEvent.keyDown(window, { key: "Escape" });
    expect(chart).toHaveAttribute("data-tool", "");
  });

  it("opens the watchlist and shows a symbol from it in the chart", async () => {
    const eth = { ...PAGE, symbol: { symbol: "ETHUSDT", base: "ETH", quote: "USDT", pricePrecision: 2 } };
    mockBackend([jsonResponse(200, PAGE), jsonResponse(200, eth)]);
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");

    await user.click(screen.getByRole("button", { name: de.chart.watchlist }));
    const panel = screen.getByRole("complementary", { name: de.watchlist.panel });
    expect(screen.getByRole("button", { name: de.chart.watchlist })).toHaveAttribute("aria-pressed", "true");
    await user.click(await within(panel).findByRole("button", { name: "ETHUSDT" }));

    expect(await screen.findByText("ETH/USDT")).toBeInTheDocument();
    expect(JSON.parse(window.localStorage.getItem("chart-workspace:v1") ?? "{}").symbol).toBe("ETHUSDT");
    await user.click(screen.getByRole("button", { name: de.watchlist.close }));
    expect(screen.queryByRole("complementary", { name: de.watchlist.panel })).not.toBeInTheDocument();
  });

  it("replays the chart from a point in the past", async () => {
    const candles = Array.from({ length: 150 }, (_, i) => ({ time: (i + 1) * 60, open: 100, high: 110, low: 90, close: 105, volume: 2 }));
    mockBackend([jsonResponse(200, { ...PAGE, candles })]);
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");
    const chart = screen.getByTestId("price-chart");
    expect(chart).toHaveAttribute("data-bars", "150");

    await user.click(screen.getByRole("button", { name: de.chart.replay }));

    expect(chart).toHaveAttribute("data-bars", "50");
    const controls = screen.getByRole("toolbar", { name: de.replay.toolbar });
    await user.click(within(controls).getByRole("button", { name: de.replay.stepForward }));
    expect(chart).toHaveAttribute("data-bars", "51");
    await user.click(within(controls).getByRole("button", { name: de.replay.exit }));
    expect(chart).toHaveAttribute("data-bars", "150");
    expect(screen.queryByRole("toolbar", { name: de.replay.toolbar })).not.toBeInTheDocument();
  });

  it("opens the strategy tester and marks its trades in the chart", async () => {
    const candles = Array.from({ length: 200 }, (_, i) => {
      const close = 100 + 15 * Math.sin(i / 8);
      return { time: (i + 1) * 900, open: close - 0.5, high: close + 1, low: close - 1, close, volume: 2 };
    });
    mockBackend([jsonResponse(200, { ...PAGE, candles })]);
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");

    await user.click(screen.getByRole("button", { name: de.chart.strategy }));

    expect(screen.getByRole("region", { name: de.strategy.panel })).toBeInTheDocument();
    expect(Number(screen.getByTestId("price-chart").getAttribute("data-markers"))).toBeGreaterThan(0);
    await user.click(screen.getByRole("button", { name: de.strategy.close }));
    expect(screen.getByTestId("price-chart")).toHaveAttribute("data-markers", "0");
  });
});

describe("ChartWorkspace on phones", () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
    vi.stubGlobal("matchMedia", (query: string) => ({ matches: query.includes("max-width"), addEventListener: vi.fn(), removeEventListener: vi.fn() }));
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    window.localStorage.clear();
  });

  it("switches between the chart and the watchlist with the tab bar", async () => {
    const eth = { ...PAGE, symbol: { symbol: "ETHUSDT", base: "ETH", quote: "USDT", pricePrecision: 2 } };
    mockBackend([jsonResponse(200, PAGE), jsonResponse(200, eth)]);
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");

    const tabs = screen.getByRole("navigation", { name: de.chart.mobileNav });
    expect(within(tabs).getAllByRole("button").map((tab) => tab.textContent)).toEqual([de.chart.chartTab, de.chart.watchlist]);
    expect(within(tabs).getByRole("button", { name: de.chart.chartTab })).toHaveAttribute("aria-pressed", "true");
    await user.click(within(tabs).getByRole("button", { name: de.chart.watchlist }));
    const panel = screen.getByRole("complementary", { name: de.watchlist.panel });
    expect(within(tabs).getByRole("button", { name: de.chart.watchlist })).toHaveAttribute("aria-pressed", "true");
    await user.click(within(tabs).getByRole("button", { name: de.chart.chartTab }));
    expect(panel).not.toBeInTheDocument();

    // A symbol picked from the watchlist closes it to show the chart.
    await user.click(within(tabs).getByRole("button", { name: de.chart.watchlist }));
    await user.click(await within(screen.getByRole("complementary", { name: de.watchlist.panel })).findByRole("button", { name: "ETHUSDT" }));
    expect(await screen.findByText("ETH/USDT")).toBeInTheDocument();
    expect(screen.queryByRole("complementary", { name: de.watchlist.panel })).not.toBeInTheDocument();
  });

  it("shows the drawing tools on demand and returns to the cursor when they close", async () => {
    mockBackend([jsonResponse(200, PAGE)]);
    renderWithIntl(<ChartWorkspace />);
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");
    expect(screen.queryByRole("toolbar", { name: de.drawings.toolbar })).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: de.chart.drawingTools }));
    await user.click(within(screen.getByRole("toolbar", { name: de.drawings.toolbar })).getByRole("button", { name: de.drawings.tools.trendLine }));
    expect(screen.getByTestId("price-chart")).toHaveAttribute("data-tool", "trendLine");
    await user.click(screen.getByRole("button", { name: de.chart.drawingTools }));

    expect(screen.queryByRole("toolbar", { name: de.drawings.toolbar })).not.toBeInTheDocument();
    expect(screen.getByTestId("price-chart")).toHaveAttribute("data-tool", "");
  });
});
