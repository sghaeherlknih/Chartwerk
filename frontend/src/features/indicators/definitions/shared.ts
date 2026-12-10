/**
 * Helpers shared by the indicator definitions: common inputs, colours and input access.
 */
import type { Source } from "../math";
import type { ChoiceInputDefinition, InputDefinition, InputValues } from "../types";

export const MAX_LENGTH = 500;

export const COLORS = {
  amber: "#f9ad2b",
  sky: "#38bdf8",
  violet: "#a78bfa",
  pink: "#f472b6",
  lime: "#a3e635",
  orange: "#fb923c",
  teal: "#2dd4bf",
  slate: "#94a3b8",
  up: "#26a69a",
  upLight: "#80cbc4",
  down: "#ef5350",
  downLight: "#ef9a9a",
} as const;

export function lengthInput(key: string, defaultValue: number, min = 1, max = MAX_LENGTH): InputDefinition {
  return { key, kind: "int", default: defaultValue, min, max };
}

export function factorInput(key: string, defaultValue: number, min: number, max: number, step: number): InputDefinition {
  return { key, kind: "float", default: defaultValue, min, max, step };
}

export function sourceInput(defaultValue: Source = "close"): InputDefinition {
  return { key: "source", kind: "source", default: defaultValue };
}

/** A choice among named options; the first is the default. */
export function choiceInput(key: string, options: readonly [string, ...string[]]): ChoiceInputDefinition {
  return { key, kind: "choice", default: options[0], options };
}

/** Reads a numeric input (already validated against its definition). */
export function num(inputs: InputValues, key: string): number {
  return Number(inputs[key]);
}

/** Reads the source input. */
export function src(inputs: InputValues): Source {
  return inputs.source as Source;
}

/** Shifts values by `offset` bars (positive: later), padding with NaN. */
export function shift(values: readonly number[], offset: number, length = values.length): number[] {
  const out = new Array<number>(length).fill(NaN);
  values.forEach((value, i) => {
    const target = i + offset;
    if (target >= 0 && target < length) {
      out[target] = value;
    }
  });
  return out;
}
