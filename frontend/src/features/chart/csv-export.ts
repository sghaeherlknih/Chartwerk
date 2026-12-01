/**
 * Chart data as CSV: one row per loaded bar with time, OHLCV and the values of the visible
 * indicators. Two flavours: "excel" (semicolon, decimal comma, UTF-8 mark - opens directly in a
 * German Excel) and "standard" (comma, decimal point - for scripts and other tools).
 */
import type { Candle } from "./types";

export type CsvFormat = "excel" | "standard";

/** One exported column of an indicator: its header and one value per bar (NaN = empty). */
export type CsvColumn = { header: string; values: readonly number[] };

const SEPARATOR: Record<CsvFormat, string> = { excel: ";", standard: "," };
const BYTE_ORDER_MARK = "﻿";

export function buildCsv(candles: readonly Candle[], columns: readonly CsvColumn[], format: CsvFormat): string {
  const separator = SEPARATOR[format];
  const number = (value: number | undefined) => {
    if (value === undefined || !Number.isFinite(value)) return "";
    const text = String(value);
    return format === "excel" ? text.replace(".", ",") : text;
  };
  const cell = (text: string) => (/[";,\n\r]/.test(text) ? `"${text.replaceAll('"', '""')}"` : text);
  const header = ["time", "open", "high", "low", "close", "volume", ...columns.map((column) => column.header)].map(cell).join(separator);
  const rows = candles.map((candle, index) =>
    [
      new Date(candle.time * 1000).toISOString().replace(".000Z", "Z"),
      number(candle.open),
      number(candle.high),
      number(candle.low),
      number(candle.close),
      number(candle.volume),
      ...columns.map((column) => number(column.values[index])),
    ].join(separator),
  );
  const text = [header, ...rows].join("\r\n") + "\r\n";
  return format === "excel" ? BYTE_ORDER_MARK + text : text;
}

/** File name such as "BTCUSDT_1h_2026-12-01.csv". */
export function csvFileName(symbol: string, interval: string, now: Date): string {
  return `${symbol}_${interval}_${now.toISOString().slice(0, 10)}.csv`;
}

/** Offers text as a file download (no server round trip). */
export function downloadText(fileName: string, text: string, mimeType: string): void {
  const url = URL.createObjectURL(new Blob([text], { type: mimeType }));
  const link = document.createElement("a");
  link.href = url;
  link.download = fileName;
  link.style.display = "none";
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 0);
}
