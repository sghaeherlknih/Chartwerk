/**
 * Evaluates a ChartScript program over bars. Every value is a series (one number per bar); the
 * built-in functions reuse the indicator math. A step budget bounds the work, so a script can
 * neither hang the page nor use unbounded memory.
 */
import type { Signals } from "@/features/backtest/engine";
import type { Candle } from "@/features/chart/types";
import { atr, change, ema, highest, hma, lowest, rma, rsi, sma, sourceOf, stdev, wma } from "@/features/indicators/math";
import { parse, ScriptError, type Expression, type Program } from "./language";

/** Upper bound of series operations × bars per run. */
export const MAX_STEPS = 20_000_000;
const MAX_PLOTS = 10;
const MAX_LENGTH_ARGUMENT = 5_000;
const COLOR_PATTERN = /^#[0-9a-fA-F]{6}$/;
const DEFAULT_COLORS = ["#f9ad2b", "#38bdf8", "#a78bfa", "#f472b6", "#a3e635", "#fb923c", "#2dd4bf", "#94a3b8", "#26a69a", "#ef5350"];

export type ScriptPlot = { title: string; color: string; values: number[] };

export type ScriptResult = {
  plots: ScriptPlot[];
  /** Plots go into their own pane below the chart (pane() was called). */
  pane: boolean;
  /** Present when the script called buy, sell, short or cover. */
  signals: Signals | null;
};

type Series = number[];

const SERIES_NAMES = ["open", "high", "low", "close", "volume", "hl2", "hlc3", "ohlc4"] as const;
const SIGNAL_CALLS: Record<string, keyof Signals> = { buy: "longEntry", sell: "longExit", short: "shortEntry", cover: "shortExit" };

/** Names the editor offers and the docs list. */
export const BUILTIN_NAMES = [
  ...SERIES_NAMES,
  "bar_index",
  "sma", "ema", "wma", "rma", "hma", "rsi", "atr", "stdev", "highest", "lowest", "change",
  "crossover", "crossunder", "abs", "min", "max", "sqrt", "log", "pow", "round", "nz",
  "plot", "pane", "buy", "sell", "short", "cover",
] as const;

/** Parses and checks a script without running it (names, argument counts). */
export function compileScript(source: string): Program {
  const program = parse(source);
  const defined = new Set<string>([...SERIES_NAMES, "bar_index"]);
  const visit = (node: Expression) => {
    switch (node.kind) {
      case "name":
        if (!defined.has(node.name)) throw new ScriptError("unknownName", node.line, node.column, { name: node.name });
        break;
      case "unary":
        visit(node.operand);
        break;
      case "binary":
        visit(node.left);
        visit(node.right);
        break;
      case "conditional":
        visit(node.condition);
        visit(node.then);
        visit(node.otherwise);
        break;
      case "history":
        visit(node.series);
        break;
      case "call": {
        const spec = FUNCTIONS[node.name] ?? OUTPUTS[node.name];
        if (!spec) throw new ScriptError("unknownFunction", node.line, node.column, { name: node.name });
        if (node.args.length < spec.min || node.args.length > spec.max) {
          throw new ScriptError("argumentCount", node.line, node.column, { name: node.name, min: spec.min, max: spec.max });
        }
        node.args.forEach((arg, index) => {
          if (arg.kind === "string" && !spec.strings?.includes(index)) throw new ScriptError("unexpectedString", arg.line, arg.column);
          if (arg.kind !== "string") visit(arg);
        });
        break;
      }
    }
  };
  for (const statement of program.statements) {
    if (statement.kind === "assign") {
      if ((SERIES_NAMES as readonly string[]).includes(statement.name) || statement.name === "bar_index" || FUNCTIONS[statement.name] || OUTPUTS[statement.name]) {
        throw new ScriptError("reservedName", statement.line, statement.column, { name: statement.name });
      }
      checkNoOutputs(statement.value);
      visit(statement.value);
      defined.add(statement.name);
    } else {
      const value = statement.value;
      if (value.kind === "call" && OUTPUTS[value.name]) {
        value.args.forEach((arg) => checkNoOutputs(arg));
        visit(value);
      } else {
        throw new ScriptError("statementWithoutEffect", statement.line, statement.column);
      }
    }
  }
  return program;
}

function checkNoOutputs(node: Expression): void {
  if (node.kind === "call" && OUTPUTS[node.name]) {
    throw new ScriptError("outputInExpression", node.line, node.column, { name: node.name });
  }
  if (node.kind === "unary") checkNoOutputs(node.operand);
  if (node.kind === "binary") {
    checkNoOutputs(node.left);
    checkNoOutputs(node.right);
  }
  if (node.kind === "conditional") {
    checkNoOutputs(node.condition);
    checkNoOutputs(node.then);
    checkNoOutputs(node.otherwise);
  }
  if (node.kind === "history") checkNoOutputs(node.series);
  if (node.kind === "call") node.args.forEach(checkNoOutputs);
}

type FunctionSpec = { min: number; max: number; strings?: number[] };

const FUNCTIONS: Record<string, FunctionSpec> = {
  sma: { min: 2, max: 2 },
  ema: { min: 2, max: 2 },
  wma: { min: 2, max: 2 },
  rma: { min: 2, max: 2 },
  hma: { min: 2, max: 2 },
  rsi: { min: 2, max: 2 },
  atr: { min: 1, max: 1 },
  stdev: { min: 2, max: 2 },
  highest: { min: 2, max: 2 },
  lowest: { min: 2, max: 2 },
  change: { min: 1, max: 2 },
  crossover: { min: 2, max: 2 },
  crossunder: { min: 2, max: 2 },
  abs: { min: 1, max: 1 },
  min: { min: 2, max: 2 },
  max: { min: 2, max: 2 },
  sqrt: { min: 1, max: 1 },
  log: { min: 1, max: 1 },
  pow: { min: 2, max: 2 },
  round: { min: 1, max: 1 },
  nz: { min: 1, max: 2 },
};

const OUTPUTS: Record<string, FunctionSpec> = {
  plot: { min: 1, max: 3, strings: [1, 2] },
  pane: { min: 0, max: 0 },
  buy: { min: 1, max: 1 },
  sell: { min: 1, max: 1 },
  short: { min: 1, max: 1 },
  cover: { min: 1, max: 1 },
};

/** Runs a compiled program over bars. */
export function runScript(program: Program, candles: readonly Candle[]): ScriptResult {
  const length = candles.length;
  let steps = 0;
  const spend = (node: Expression) => {
    steps += Math.max(1, length);
    if (steps > MAX_STEPS) throw new ScriptError("tooMuchWork", node.line, node.column);
  };
  const constant = (value: number): Series => new Array<number>(length).fill(value);
  const variables = new Map<string, Series>();
  for (const name of SERIES_NAMES) {
    variables.set(name, sourceOf(candles, name));
  }
  variables.set(
    "bar_index",
    candles.map((_, i) => i),
  );
  const plots: ScriptPlot[] = [];
  let pane = false;
  let signals: Signals | null = null;

  const lengthArgument = (node: Expression): number => {
    if (node.kind !== "number" || !Number.isInteger(node.value) || node.value < 1 || node.value > MAX_LENGTH_ARGUMENT) {
      throw new ScriptError("badLength", node.line, node.column, { max: MAX_LENGTH_ARGUMENT });
    }
    return node.value;
  };
  const map2 = (a: Series, b: Series, fn: (x: number, y: number) => number): Series => a.map((x, i) => fn(x, b[i]));
  const truthy = (value: number) => Number.isFinite(value) && value !== 0;

  const evaluate = (node: Expression): Series => {
    spend(node);
    switch (node.kind) {
      case "number":
        return constant(node.value);
      case "string":
        throw new ScriptError("unexpectedString", node.line, node.column);
      case "name": {
        const value = variables.get(node.name);
        if (!value) throw new ScriptError("unknownName", node.line, node.column, { name: node.name });
        return value;
      }
      case "unary": {
        const operand = evaluate(node.operand);
        return node.operator === "-" ? operand.map((x) => -x) : operand.map((x) => (truthy(x) ? 0 : 1));
      }
      case "history": {
        const series = evaluate(node.series);
        return series.map((_, i) => (i - node.offset >= 0 ? series[i - node.offset] : Number.NaN));
      }
      case "conditional": {
        const condition = evaluate(node.condition);
        const then = evaluate(node.then);
        const otherwise = evaluate(node.otherwise);
        return condition.map((c, i) => (truthy(c) ? then[i] : otherwise[i]));
      }
      case "binary": {
        const left = evaluate(node.left);
        const right = evaluate(node.right);
        switch (node.operator) {
          case "+":
            return map2(left, right, (x, y) => x + y);
          case "-":
            return map2(left, right, (x, y) => x - y);
          case "*":
            return map2(left, right, (x, y) => x * y);
          case "/":
            return map2(left, right, (x, y) => (y === 0 ? Number.NaN : x / y));
          case "%":
            return map2(left, right, (x, y) => (y === 0 ? Number.NaN : x % y));
          case "<":
            return map2(left, right, (x, y) => (x < y ? 1 : 0));
          case "<=":
            return map2(left, right, (x, y) => (x <= y ? 1 : 0));
          case ">":
            return map2(left, right, (x, y) => (x > y ? 1 : 0));
          case ">=":
            return map2(left, right, (x, y) => (x >= y ? 1 : 0));
          case "==":
            return map2(left, right, (x, y) => (x === y ? 1 : 0));
          case "!=":
            return map2(left, right, (x, y) => (Number.isFinite(x) && Number.isFinite(y) && x !== y ? 1 : 0));
          case "and":
            return map2(left, right, (x, y) => (truthy(x) && truthy(y) ? 1 : 0));
          case "or":
            return map2(left, right, (x, y) => (truthy(x) || truthy(y) ? 1 : 0));
        }
        throw new ScriptError("unexpected", node.line, node.column, { found: node.operator });
      }
      case "call":
        return call(node);
    }
  };

  const call = (node: Extract<Expression, { kind: "call" }>): Series => {
    const [a, b] = node.args;
    const series = (arg: Expression) => evaluate(arg);
    switch (node.name) {
      case "sma":
        return sma(series(a), lengthArgument(b));
      case "ema":
        return ema(series(a), lengthArgument(b));
      case "wma":
        return wma(series(a), lengthArgument(b));
      case "rma":
        return rma(series(a), lengthArgument(b));
      case "hma":
        return hma(series(a), lengthArgument(b));
      case "rsi":
        return rsi(series(a), lengthArgument(b));
      case "stdev":
        return stdev(series(a), lengthArgument(b));
      case "highest":
        return highest(series(a), lengthArgument(b));
      case "lowest":
        return lowest(series(a), lengthArgument(b));
      case "atr":
        return atr(candles, lengthArgument(a));
      case "change":
        return change(series(a), b ? lengthArgument(b) : 1);
      case "crossover": {
        const x = series(a);
        const y = series(b);
        return x.map((value, i) => (i > 0 && x[i - 1] <= y[i - 1] && value > y[i] ? 1 : 0));
      }
      case "crossunder": {
        const x = series(a);
        const y = series(b);
        return x.map((value, i) => (i > 0 && x[i - 1] >= y[i - 1] && value < y[i] ? 1 : 0));
      }
      case "abs":
        return series(a).map(Math.abs);
      case "sqrt":
        return series(a).map((x) => (x < 0 ? Number.NaN : Math.sqrt(x)));
      case "log":
        return series(a).map((x) => (x <= 0 ? Number.NaN : Math.log(x)));
      case "round":
        return series(a).map(Math.round);
      case "min":
        return map2(series(a), series(b), Math.min);
      case "max":
        return map2(series(a), series(b), Math.max);
      case "pow":
        return map2(series(a), series(b), Math.pow);
      case "nz": {
        const fallback = b ? series(b) : constant(0);
        return series(a).map((x, i) => (Number.isFinite(x) ? x : fallback[i]));
      }
    }
    throw new ScriptError("unknownFunction", node.line, node.column, { name: node.name });
  };

  for (const statement of program.statements) {
    if (statement.kind === "assign") {
      variables.set(statement.name, evaluate(statement.value));
      continue;
    }
    const node = statement.value;
    if (node.kind !== "call") continue;
    if (node.name === "pane") {
      pane = true;
    } else if (node.name === "plot") {
      if (plots.length >= MAX_PLOTS) throw new ScriptError("tooManyPlots", node.line, node.column, { max: MAX_PLOTS });
      const [value, title, color] = node.args;
      const colorText = color?.kind === "string" ? color.value : undefined;
      if (colorText !== undefined && !COLOR_PATTERN.test(colorText)) throw new ScriptError("badColor", color.line, color.column);
      plots.push({
        title: title?.kind === "string" ? title.value.slice(0, 40) : `Plot ${plots.length + 1}`,
        color: colorText ?? DEFAULT_COLORS[plots.length % DEFAULT_COLORS.length],
        values: evaluate(value).map((x) => (Number.isFinite(x) ? x : Number.NaN)),
      });
    } else if (SIGNAL_CALLS[node.name]) {
      signals ??= { longEntry: new Array(length).fill(false), longExit: new Array(length).fill(false), shortEntry: new Array(length).fill(false), shortExit: new Array(length).fill(false) };
      const target = signals[SIGNAL_CALLS[node.name]];
      evaluate(node.args[0]).forEach((value, i) => {
        if (truthy(value)) target[i] = true;
      });
    }
  }
  return { plots, pane, signals };
}

/** Compiles and runs in one go; errors come back as ScriptError. */
export function executeScript(source: string, candles: readonly Candle[]): ScriptResult {
  return runScript(compileScript(source), candles);
}
