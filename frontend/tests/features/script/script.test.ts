import { describe, expect, it } from "vitest";
import { runBacktest, DEFAULT_BACKTEST_SETTINGS } from "@/features/backtest/engine";
import type { Candle } from "@/features/chart/types";
import { ema, sma } from "@/features/indicators/math";
import { compileScript, executeScript, MAX_STEPS } from "@/features/script/interpreter";
import { MAX_SOURCE_LENGTH, parse, ScriptError, tokenize } from "@/features/script/language";

const candles: Candle[] = Array.from({ length: 60 }, (_, i) => {
  const close = 100 + 10 * Math.sin(i / 5);
  return { time: (i + 1) * 60, open: close - 1, high: close + 2, low: close - 2, close, volume: 10 + i };
});
const closes = candles.map((candle) => candle.close);

function errorOf(source: string): ScriptError {
  try {
    executeScript(source, candles);
  } catch (error) {
    if (error instanceof ScriptError) return error;
    throw error;
  }
  throw new Error("expected a ScriptError");
}

describe("ChartScript language", () => {
  it("tokenizes numbers, names, strings, operators and comments", () => {
    const kinds = tokenize('x = .5 + 2 // note\nplot(x, "A")').map((token) => `${token.kind}:${token.text}`);
    expect(kinds).toEqual(["name:x", "operator:=", "number:.5", "operator:+", "number:2", "newline:\n", "name:plot", "operator:(", "name:x", "operator:,", "string:A", "operator:)", "end:"]);
  });

  it("parses with the usual precedence", () => {
    const [statement] = parse("a = 1 + 2 * 3 > 6 and not 0 or 0 ? close[2] : -1").statements;
    expect(statement.kind).toBe("assign");
    const value = statement.kind === "assign" ? statement.value : null;
    expect(value?.kind).toBe("conditional");
    if (value?.kind === "conditional") {
      expect(value.condition).toMatchObject({ kind: "binary", operator: "or" });
      expect(value.then).toMatchObject({ kind: "history", offset: 2 });
      expect(value.otherwise).toMatchObject({ kind: "unary", operator: "-" });
    }
  });

  it("plots indicators computed with the same math as the chart", () => {
    const result = executeScript('fast = ema(close, 5)\nplot(fast, "Fast", "#38bdf8")\nplot(sma(close, 10))', candles);

    expect(result.pane).toBe(false);
    expect(result.signals).toBeNull();
    expect(result.plots[0]).toMatchObject({ title: "Fast", color: "#38bdf8" });
    expect(result.plots[0].values).toEqual(ema(closes, 5));
    expect(result.plots[1].title).toBe("Plot 2");
    expect(result.plots[1].values).toEqual(sma(closes, 10));
  });

  it("evaluates arithmetic, comparisons, conditions and history per bar", () => {
    const result = executeScript("pane()\nspread = high - low\nup = close > close[1] ? 1 : -1\nplot(spread * 2)\nplot(up)\nplot(nz(close[1], 0))\nplot(bar_index % 2 == 0)", candles);

    expect(result.pane).toBe(true);
    expect(result.plots[0].values.every((value) => Math.abs(value - 8) < 1e-9)).toBe(true);
    expect(result.plots[1].values[0]).toBe(-1); // close[1] is missing on the first bar: comparison false
    expect(result.plots[1].values[3]).toBe(closes[3] > closes[2] ? 1 : -1);
    expect(result.plots[2].values[0]).toBe(0);
    expect(result.plots[2].values[5]).toBe(closes[4]);
    expect(result.plots[3].values.slice(0, 4)).toEqual([1, 0, 1, 0]);
  });

  it("produces strategy signals the backtest engine can trade", () => {
    const result = executeScript("fast = ema(close, 3)\nslow = ema(close, 8)\nbuy(crossover(fast, slow))\nsell(crossunder(fast, slow))", candles);

    expect(result.signals).not.toBeNull();
    expect(result.signals!.longEntry.some(Boolean)).toBe(true);
    expect(result.signals!.shortEntry.every((flag) => !flag)).toBe(true);
    expect(runBacktest(candles, result.signals!, DEFAULT_BACKTEST_SETTINGS).trades.length).toBeGreaterThan(0);
  });

  it("reports mistakes with their position", () => {
    expect(errorOf("x = foo + 1")).toMatchObject({ code: "unknownName", line: 1, column: 5, detail: { name: "foo" } });
    expect(errorOf("plot(close)\ny = blub(close)")).toMatchObject({ code: "unknownFunction", line: 2, column: 5 });
    expect(errorOf("plot(sma(close))")).toMatchObject({ code: "argumentCount", detail: { name: "sma", min: 2, max: 2 } });
    expect(errorOf("plot(sma(close, 2.5))")).toMatchObject({ code: "badLength" });
    expect(errorOf("plot(sma(close, length))").code).toBe("unknownName");
    expect(errorOf('plot(close, "x", "red")')).toMatchObject({ code: "badColor" });
    expect(errorOf("x = (1 + 2")).toMatchObject({ code: "expected", detail: { expected: ")" } });
    expect(errorOf("close + 1")).toMatchObject({ code: "statementWithoutEffect" });
    expect(errorOf("x = plot(close)")).toMatchObject({ code: "outputInExpression" });
    expect(errorOf("close = 1")).toMatchObject({ code: "reservedName" });
    expect(errorOf("x = 1 $ 2")).toMatchObject({ code: "unexpectedCharacter", detail: { character: "$" } });
    expect(errorOf('plot(close, "open')).toMatchObject({ code: "unterminatedString" });
    expect(errorOf("x = close[-1]").code).toBe("badOffset");
    expect(errorOf("x = 1 2")).toMatchObject({ code: "expectedLineEnd" });
  });

  it("has limits for size, nesting and work", () => {
    expect(errorOf("x".repeat(MAX_SOURCE_LENGTH + 1)).code).toBe("tooLong");
    expect(errorOf(`x = ${"(".repeat(100)}1${")".repeat(100)}`).code).toBe("tooDeep");
    // About 240 lines × 14 series operations × 10,000 bars: beyond the step budget, within the size limit.
    const heavy = Array.from({ length: 240 }, (_, i) => `v${i}=sma(close,5)+sma(close,6)+sma(close,7)+sma(close,8)+sma(close,9)`).join("\n") + "\nplot(v1)";
    expect(heavy.length).toBeLessThan(MAX_SOURCE_LENGTH);
    const many: Candle[] = Array.from({ length: 10_000 }, (_, i) => ({ time: i * 60, open: 1, high: 1, low: 1, close: 1, volume: 1 }));
    let error: unknown;
    try {
      executeScript(heavy, many);
    } catch (caught) {
      error = caught;
    }
    expect(error).toBeInstanceOf(ScriptError);
    expect((error as ScriptError).code).toBe("tooMuchWork");
    expect(MAX_STEPS).toBeGreaterThan(0);
  });

  it("checks a script without bars", () => {
    expect(() => compileScript("buy(close > open)")).not.toThrow();
    expect(() => compileScript("buy(close > ope)")).toThrow(ScriptError);
  });
});
