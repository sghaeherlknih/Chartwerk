import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { ChartLegend } from "@/components/chart/chart-legend";
import { renderWithIntl } from "../../support/render";

const SYMBOL = { symbol: "BTCUSDT", base: "BTC", quote: "USDT", pricePrecision: 2 };

describe("ChartLegend", () => {
  it("shows pair, interval, live price with 24h change and the bar's values", () => {
    renderWithIntl(
      <ChartLegend
        symbolInfo={SYMBOL}
        intervalLabel="15m"
        candle={{ time: 60, open: 60000, high: 61000.5, low: 59500, close: 60500.25, volume: 12345 }}
        ticker={{ symbol: "BTCUSDT", lastPrice: 60524.01, openPrice: 0, highPrice: 0, lowPrice: 0, volume: 0, quoteVolume: 0, changePercent: -1.25 }}
      />,
    );

    expect(screen.getByText("BTC/USDT")).toBeInTheDocument();
    expect(screen.getByText("15m")).toBeInTheDocument();
    expect(screen.getByText("60.524,01")).toBeInTheDocument();
    expect(screen.getByText(/-1,25\s%/)).toHaveClass("text-market-down");
    expect(screen.getByText("61.000,50")).toBeInTheDocument();
    expect(screen.getByText("60.500,25")).toHaveClass("text-market-up");
    expect(screen.getByText("12.345")).toBeInTheDocument();
  });

  it("renders nothing until the symbol is known", () => {
    const { container } = renderWithIntl(<ChartLegend symbolInfo={null} intervalLabel="15m" candle={null} ticker={null} />);

    expect(container).toBeEmptyDOMElement();
  });
});

describe("ChartLegend for stocks", () => {
  it("shows the ticker with its name and the change of the day", () => {
    renderWithIntl(
      <ChartLegend
        symbolInfo={{ symbol: "AAPL", base: "AAPL", quote: "USD", pricePrecision: 2, assetClass: "stock", name: "Apple" }}
        intervalLabel="1H"
        candle={null}
        ticker={{ symbol: "AAPL", lastPrice: 104.5, openPrice: 97, highPrice: 0, lowPrice: 0, volume: 0, quoteVolume: 0, changePercent: 7.73 }}
      />,
    );

    expect(screen.getByText("AAPL")).toBeInTheDocument();
    expect(screen.getByText("Apple")).toBeInTheDocument();
    expect(screen.getByText(/7,73\s%\s+Tag/)).toBeInTheDocument();
  });
});

describe("ChartLegend for commodities", () => {
  it("shows the pair with the commodity's name and the 24h change", () => {
    renderWithIntl(
      <ChartLegend
        symbolInfo={{ symbol: "COPPERUSDT", base: "COPPER", quote: "USDT", pricePrecision: 4, assetClass: "commodity", name: "Copper" }}
        intervalLabel="1H"
        candle={null}
        ticker={{ symbol: "COPPERUSDT", lastPrice: 5.1234, openPrice: 5, highPrice: 0, lowPrice: 0, volume: 0, quoteVolume: 0, changePercent: 2.47 }}
      />,
    );

    expect(screen.getByText("COPPER/USDT")).toBeInTheDocument();
    expect(screen.getByText("Kupfer")).toBeInTheDocument();
    expect(screen.getByText(/2,47\s%\s+24\sh/)).toBeInTheDocument();
  });
});
