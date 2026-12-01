import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { StrategyPanel } from "@/components/strategy/strategy-panel";
import { DEFAULT_BACKTEST_SETTINGS, runBacktest } from "@/features/backtest/engine";
import { defaultInputs, findStrategy } from "@/features/backtest/strategies";
import type { StrategyConfig } from "@/features/backtest/use-strategy-tester";
import type { Candle } from "@/features/chart/types";
import { renderWithIntl } from "../../support/render";

const candles: Candle[] = Array.from({ length: 200 }, (_, i) => {
  const close = 100 + 15 * Math.sin(i / 8);
  return { time: (i + 1) * 3600, open: close - 0.5, high: close + 1, low: close - 1, close, volume: 1 };
});

function Harness({ onChange }: { onChange: (config: StrategyConfig) => void }) {
  const strategy = findStrategy("maCross")!;
  const [config, setConfig] = useState<StrategyConfig>({ type: "maCross", inputs: defaultInputs(strategy), settings: DEFAULT_BACKTEST_SETTINGS });
  const result = runBacktest(candles, findStrategy(config.type)!.signals(candles, config.inputs), config.settings);
  return (
    <StrategyPanel
      config={config}
      onConfigChange={(next) => {
        setConfig(next);
        onChange(next);
      }}
      result={result}
      candles={candles}
      formatPrice={(price) => price.toFixed(2)}
      formatTime={(time) => String(time)}
      onClose={vi.fn()}
    />
  );
}

describe("StrategyPanel", () => {
  it("shows metrics, the equity curve and the trades", async () => {
    renderWithIntl(<Harness onChange={vi.fn()} />);
    const user = userEvent.setup();

    const metrics = screen.getByLabelText(de.strategy.metricsLabel);
    expect(metrics).toHaveTextContent(de.strategy.metrics.netProfit);
    expect(metrics).toHaveTextContent(de.strategy.metrics.profitFactor);
    expect(screen.getByRole("img", { name: de.strategy.equityLabel })).toBeInTheDocument();

    await user.click(screen.getByRole("tab", { name: /^Trades/ }));
    const rows = within(screen.getByRole("table")).getAllByRole("row");
    expect(rows.length).toBeGreaterThan(1);
    expect(rows[1]).toHaveTextContent(/Long/);
  });

  it("switches the strategy and changes its inputs and the backtest settings", async () => {
    const onChange = vi.fn();
    renderWithIntl(<Harness onChange={onChange} />);
    const user = userEvent.setup();

    await user.selectOptions(screen.getByRole("combobox", { name: de.strategy.strategy }), de.strategy.strategies.rsiReversion.name);
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ type: "rsiReversion", inputs: { length: 14, lower: 30, upper: 70 } }));

    await user.click(screen.getByRole("tab", { name: de.strategy.tabs.settings }));
    const lower = screen.getByRole("textbox", { name: de.strategy.inputLabels.lower });
    await user.clear(lower);
    await user.type(lower, "25");
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ inputs: expect.objectContaining({ lower: 25 }) }));

    await user.selectOptions(screen.getByRole("combobox", { name: de.strategy.direction }), de.strategy.directionOptions.both);
    await user.type(screen.getByRole("textbox", { name: de.strategy.stopLoss }), "4");
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ settings: expect.objectContaining({ direction: "both", stopLossPercent: 4 }) }));
    await user.clear(screen.getByRole("textbox", { name: de.strategy.fee }));
    await user.type(screen.getByRole("textbox", { name: de.strategy.fee }), "0,2");
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ settings: expect.objectContaining({ feeRate: 0.002 }) }));
  });
});
