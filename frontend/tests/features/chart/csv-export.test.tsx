import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { ExportDialog } from "@/components/chart/export-dialog";
import { buildCsv, csvFileName } from "@/features/chart/csv-export";
import type { Candle } from "@/features/chart/types";
import { createIndicatorConfig, findIndicator } from "@/features/indicators/registry";
import type { RenderedIndicator } from "@/features/indicators/types";
import { renderWithIntl } from "../../support/render";

const download = vi.hoisted(() => vi.fn());
vi.mock("@/features/chart/csv-export", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/features/chart/csv-export")>()),
  downloadText: download,
}));

const CANDLES: Candle[] = [
  { time: 1_764_597_600, open: 100.5, high: 110, low: 99, close: 105.25, volume: 12.5 },
  { time: 1_764_601_200, open: 105.25, high: 106, low: 104, close: 105, volume: 3 },
];

describe("buildCsv", () => {
  it("writes standard CSV with ISO times and empty cells for missing values", () => {
    const csv = buildCsv(CANDLES, [{ header: "SMA 2 close", values: [Number.NaN, 105.125] }], "standard");

    expect(csv).toBe(
      "time,open,high,low,close,volume,SMA 2 close\r\n" +
        "2025-12-01T14:00:00Z,100.5,110,99,105.25,12.5,\r\n" +
        "2025-12-01T15:00:00Z,105.25,106,104,105,3,105.125\r\n",
    );
  });

  it("writes Excel CSV with semicolons, decimal commas and a UTF-8 mark", () => {
    const csv = buildCsv(CANDLES.slice(0, 1), [{ header: 'Bollinger "20"; oben', values: [111.5] }], "excel");

    expect(csv.startsWith("﻿")).toBe(true);
    expect(csv.slice(1).split("\r\n")).toEqual([
      'time;open;high;low;close;volume;"Bollinger ""20""; oben"',
      "2025-12-01T14:00:00Z;100,5;110;99;105,25;12,5;111,5",
      "",
    ]);
  });

  it("names the file after symbol, interval and day", () => {
    expect(csvFileName("BTCUSDT", "45m", new Date("2026-12-01T10:00:00Z"))).toBe("BTCUSDT_45m_2026-12-01.csv");
  });
});

describe("ExportDialog", () => {
  function rendered(type: string, plots: Record<string, number[]>, visible = true): RenderedIndicator {
    const definition = findIndicator(type)!;
    const config = { ...createIndicatorConfig(definition, type), visible };
    return { config, definition, output: { plots } };
  }

  it("exports bars and the visible indicators in the chosen format", async () => {
    const user = userEvent.setup();
    const onOpenChange = vi.fn();
    renderWithIntl(
      <ExportDialog
        open
        onOpenChange={onOpenChange}
        symbol="BTCUSDT"
        interval="1h"
        candles={CANDLES}
        indicators={[
          rendered("rsi", { value: [55, 60] }),
          rendered("macd", { macd: [1, 2], signal: [0.5, 1], histogram: [0.5, 1] }),
          rendered("sma", { value: [1, 2] }, false),
          rendered("vrvp", {}),
        ]}
      />,
    );

    expect(screen.getByRole("dialog")).toHaveTextContent("2 geladene Kerzen von BTCUSDT mit 2 Indikatoren");
    expect(screen.getByRole("radio", { name: /Excel/ })).toBeChecked();
    await user.click(screen.getByRole("radio", { name: /Standard-CSV/ }));
    await user.click(screen.getByRole("button", { name: de.export.download }));

    const [fileName, text, mime] = download.mock.calls[0];
    expect(fileName).toMatch(/^BTCUSDT_1h_\d{4}-\d{2}-\d{2}\.csv$/);
    expect(mime).toBe("text/csv;charset=utf-8");
    expect(text.split("\r\n")[0]).toBe("time,open,high,low,close,volume,RSI 14 close,MACD 12 26 9 close Histogramm,MACD 12 26 9 close MACD,MACD 12 26 9 close Signal");
    // Columns follow the definition: histogram, MACD, signal.
    expect(text.split("\r\n")[2].endsWith(",60,1,2,1")).toBe(true);
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });
});
