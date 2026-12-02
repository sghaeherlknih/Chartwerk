import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { ChartToolbar } from "@/components/chart/chart-toolbar";
import { renderWithIntl } from "../../support/render";

function renderToolbar(overrides: Partial<Parameters<typeof ChartToolbar>[0]> = {}) {
  const props = {
    symbol: "BTCUSDT",
    interval: "15m",
    customIntervals: [] as string[],
    chartType: "candles" as const,
    scaleMode: "normal" as const,
    autoScale: true,
    connection: "live" as const,
    onOpenSearch: vi.fn(),
    onOpenIndicators: vi.fn(),
    onIntervalChange: vi.fn(),
    onOpenCustomInterval: vi.fn(),
    onChartTypeChange: vi.fn(),
    onScaleModeChange: vi.fn(),
    onAutoScaleChange: vi.fn(),
    ...overrides,
  };
  renderWithIntl(<ChartToolbar {...props} />);
  return props;
}

describe("ChartToolbar", () => {
  it("marks the active timeframe and switches on click", async () => {
    const props = renderToolbar();

    expect(screen.getByRole("button", { name: "Zeitrahmen 15m" })).toHaveAttribute("aria-pressed", "true");
    await userEvent.setup().click(screen.getByRole("button", { name: "Zeitrahmen 1s" }));

    expect(props.onIntervalChange).toHaveBeenCalledWith("1s");
  });

  it("opens the symbol search", async () => {
    const props = renderToolbar();

    await userEvent.setup().click(screen.getByRole("button", { name: "Symbol wechseln, aktuell BTCUSDT" }));

    expect(props.onOpenSearch).toHaveBeenCalled();
  });

  it("toggles log and percentage scales", async () => {
    const props = renderToolbar({ scaleMode: "log" });
    const user = userEvent.setup();

    expect(screen.getByRole("button", { name: de.chart.logScale })).toHaveAttribute("aria-pressed", "true");
    await user.click(screen.getByRole("button", { name: de.chart.logScale }));
    await user.click(screen.getByRole("button", { name: de.chart.percentScale }));
    await user.click(screen.getByRole("button", { name: de.chart.autoScale }));

    expect(props.onScaleModeChange).toHaveBeenNthCalledWith(1, "normal");
    expect(props.onScaleModeChange).toHaveBeenNthCalledWith(2, "percent");
    expect(props.onAutoScaleChange).toHaveBeenCalledWith(false);
  });

  it("changes the chart style through the menu", async () => {
    const props = renderToolbar();
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: de.chart.chartTypes.candles }));
    await user.click(await screen.findByRole("menuitemradio", { name: de.chart.chartTypes.heikinAshi }));

    expect(props.onChartTypeChange).toHaveBeenCalledWith("heikinAshi");
  });

  it("shows the connection state in words, not only colour", () => {
    renderToolbar({ connection: "reconnecting" });

    expect(screen.getByRole("status")).toHaveTextContent(de.chart.connection.reconnecting);
  });

  it("groups more timeframes, lists custom ones and offers a custom entry", async () => {
    const user = userEvent.setup();
    const props = renderToolbar({ interval: "10h", customIntervals: ["10h", "90m"] });

    const more = screen.getByRole("button", { name: de.chart.moreTimeframes });
    expect(more).toHaveTextContent("10H");
    await user.click(more);

    expect(screen.getByText(de.chart.timeframeGroups.seconds)).toBeInTheDocument();
    expect(screen.getByRole("menuitemradio", { name: "30s" })).toBeInTheDocument();
    expect(screen.getByText(de.chart.timeframeGroups.custom)).toBeInTheDocument();
    expect(screen.getByRole("menuitemradio", { name: "10H" })).toHaveAttribute("aria-checked", "true");
    await user.click(screen.getByRole("menuitemradio", { name: "90m" }));
    expect(props.onIntervalChange).toHaveBeenCalledWith("90m");

    await user.click(more);
    await user.click(screen.getByRole("menuitem", { name: de.chart.customTimeframe }));
    expect(props.onOpenCustomInterval).toHaveBeenCalled();
  });
});

describe("ChartToolbar for stocks", () => {
  it("offers no second timeframes", async () => {
    renderToolbar({ symbol: "AAPL", stock: true, customIntervals: ["10s", "45m"] });

    expect(screen.queryByRole("button", { name: "Zeitrahmen 1s" })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Zeitrahmen 1m" })).toBeInTheDocument();
    await userEvent.setup().click(screen.getByRole("button", { name: de.chart.moreTimeframes }));
    expect(screen.queryByRole("menuitemradio", { name: "10s" })).not.toBeInTheDocument();
    expect(screen.getAllByRole("menuitemradio", { name: "45m" }).length).toBeGreaterThan(0);
  });

  it("shows the closed market with its next opening", () => {
    renderToolbar({ symbol: "AAPL", stock: true, connection: "closed", nextOpen: 1796049000 });

    const badge = screen.getByRole("status");
    expect(badge).toHaveTextContent(de.chart.connection.closed);
    expect(badge.getAttribute("title")).toMatch(/^öffnet /);
  });

  it("explains the live limit of stocks", () => {
    renderToolbar({ symbol: "CRCL", stock: true, connection: "limited" });

    const badge = screen.getByRole("status");
    expect(badge).toHaveTextContent(de.chart.connection.limited);
    expect(badge).toHaveAttribute("title", de.chart.connection.limitedHint);
  });
});
