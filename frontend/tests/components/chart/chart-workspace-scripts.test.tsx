import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { ChartWorkspace } from "@/components/chart/chart-workspace";
import type { RenderedIndicator } from "@/features/indicators/types";
import { ScriptsProvider, type Script } from "@/features/script/scripts-provider";
import { FakeEventSource } from "../../support/event-source";
import { jsonResponse, mockFetchWith, renderWithIntl } from "../../support/render";

vi.mock("@/components/chart/price-chart", () => ({
  PriceChart: ({ indicators }: { indicators: RenderedIndicator[] }) => (
    <div data-testid="price-chart" data-indicators={indicators.map((indicator) => indicator.label ?? indicator.config.type).join("|")} />
  ),
}));

const SCRIPT: Script = { id: "1a1a1a1a-1a1a-4a1a-8a1a-1a1a1a1a1a1a", name: "Mein Kreuz", source: "plot(ema(close, 3))\nbuy(close > open)\nsell(close < open)", updatedAt: "2026-12-01T10:00:00Z" };
const STORAGE_KEY = "chart-workspace:v1";

const candles = Array.from({ length: 80 }, (_, i) => {
  const close = 100 + 10 * Math.sin(i / 4);
  return { time: (i + 1) * 900, open: close + (i % 2 ? 1 : -1), high: close + 2, low: close - 2, close, volume: 1 };
});

function backend() {
  return mockFetchWith((call) => {
    if (call.url.startsWith("/api/v1/market/candles")) return jsonResponse(200, { symbol: { symbol: "BTCUSDT", base: "BTC", quote: "USDT", pricePrecision: 2 }, interval: "15m", candles });
    if (call.url.startsWith("/api/v1/drawings")) return jsonResponse(200, { items: [] });
    if (call.url === "/api/v1/scripts") return jsonResponse(200, { items: [SCRIPT] });
    throw new Error(`Unexpected request to ${call.url}`);
  });
}

function renderWorkspace() {
  renderWithIntl(
    <ScriptsProvider>
      <ChartWorkspace />
    </ScriptsProvider>,
  );
  return userEvent.setup();
}

describe("ChartWorkspace with scripts", () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    window.localStorage.clear();
  });

  it("shows a script on the chart from the editor and removes it from the legend", async () => {
    backend();
    const user = renderWorkspace();
    await screen.findByText("BTC/USDT");

    await user.click(screen.getByRole("button", { name: de.chart.scripts }));
    await waitFor(() => expect(screen.getByRole("textbox", { name: de.script.name })).toHaveValue(SCRIPT.name));
    await user.click(screen.getByRole("button", { name: de.script.applyToChart }));

    await waitFor(() => expect(screen.getByTestId("price-chart")).toHaveAttribute("data-indicators", "Mein Kreuz"));
    expect(JSON.parse(window.localStorage.getItem(STORAGE_KEY) ?? "{}").scripts).toEqual([{ id: SCRIPT.id, visible: true }]);
    expect(screen.getByRole("list", { name: de.indicators.legend })).toHaveTextContent("Mein Kreuz");

    await user.click(screen.getByRole("button", { name: "Mein Kreuz entfernen" }));
    expect(screen.getByTestId("price-chart")).toHaveAttribute("data-indicators", "");
  });

  it("trades a script's signals in the strategy tester", async () => {
    backend();
    const user = renderWorkspace();
    await screen.findByText("BTC/USDT");

    await user.click(screen.getByRole("button", { name: de.chart.scripts }));
    await waitFor(() => expect(screen.getByRole("textbox", { name: de.script.name })).toHaveValue(SCRIPT.name));
    await user.click(screen.getByRole("button", { name: de.script.test }));

    const tester = screen.getByRole("region", { name: de.strategy.panel });
    expect(within(tester).getByRole("combobox", { name: de.strategy.strategy })).toHaveDisplayValue(SCRIPT.name);
    expect(within(tester).getByLabelText(de.strategy.metricsLabel)).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: de.script.panel })).not.toBeInTheDocument();
  });
});
