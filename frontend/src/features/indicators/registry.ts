/**
 * All available indicators, plus creating, validating and computing indicator configurations.
 */
import type { Candle } from "@/features/chart/types";
import { bandIndicators } from "./definitions/bands";
import { derivativesIndicators } from "./definitions/derivatives";
import { liquidityIndicators } from "./definitions/liquidity";
import { movingAverageIndicators } from "./definitions/moving-averages";
import { oscillatorIndicators } from "./definitions/oscillators";
import { trendIndicators } from "./definitions/trend";
import { volumeIndicators } from "./definitions/volume";
import { SOURCES, type Source } from "./math";
import { PANE_CHOICES, type IndicatorCategory, type IndicatorConfig, type IndicatorDefinition, type IndicatorOutput, type InputValues, type PaneChoice, type PlotStyleConfig } from "./types";

export const INDICATORS: readonly IndicatorDefinition[] = [
  ...movingAverageIndicators,
  ...bandIndicators,
  ...trendIndicators,
  ...oscillatorIndicators,
  ...volumeIndicators,
  ...liquidityIndicators,
  ...derivativesIndicators,
];

export const CATEGORIES: readonly IndicatorCategory[] = ["movingAverages", "bands", "trend", "oscillators", "volatility", "volume", "liquidity", "derivatives"];

/** Upper bound of indicators per chart; protects rendering and stored settings from runaway growth. */
export const MAX_INDICATORS = 50;

const BY_TYPE = new Map(INDICATORS.map((definition) => [definition.type, definition]));
const ID_PATTERN = /^[A-Za-z0-9-]{1,40}$/;
const COLOR_PATTERN = /^#[0-9a-fA-F]{6}$/;
const MIN_WIDTH = 1;
const MAX_WIDTH = 4;

export function findIndicator(type: string): IndicatorDefinition | undefined {
  return BY_TYPE.get(type);
}

/** A new indicator with default inputs and colours. */
export function createIndicatorConfig(definition: IndicatorDefinition, id: string): IndicatorConfig {
  const inputs: InputValues = {};
  for (const input of definition.inputs) {
    inputs[input.key] = input.default;
  }
  const plots: Record<string, PlotStyleConfig> = {};
  for (const plot of definition.plots) {
    plots[plot.key] = { color: plot.color, width: plot.width ?? 1 };
  }
  return { id, type: definition.type, inputs, plots, visible: true };
}

/**
 * Checks a stored configuration against its definition. Unknown indicators and malformed ids are
 * dropped; every input and style is replaced by its default when missing or out of range.
 */
export function sanitizeIndicatorConfig(raw: unknown): IndicatorConfig | null {
  if (typeof raw !== "object" || raw === null) {
    return null;
  }
  const candidate = raw as Partial<Record<keyof IndicatorConfig, unknown>>;
  const definition = typeof candidate.type === "string" ? findIndicator(candidate.type) : undefined;
  if (!definition || typeof candidate.id !== "string" || !ID_PATTERN.test(candidate.id)) {
    return null;
  }
  const config = createIndicatorConfig(definition, candidate.id);
  const storedInputs = (candidate.inputs ?? {}) as Record<string, unknown>;
  for (const input of definition.inputs) {
    config.inputs[input.key] = sanitizeInput(input, storedInputs[input.key]);
  }
  const storedPlots = (candidate.plots ?? {}) as Record<string, Partial<PlotStyleConfig> | undefined>;
  for (const plot of definition.plots) {
    const stored = storedPlots[plot.key];
    if (stored && typeof stored.color === "string" && COLOR_PATTERN.test(stored.color)) {
      config.plots[plot.key].color = stored.color.toLowerCase();
    }
    if (stored && Number.isInteger(stored.width) && Number(stored.width) >= MIN_WIDTH && Number(stored.width) <= MAX_WIDTH) {
      config.plots[plot.key].width = Number(stored.width);
    }
  }
  config.visible = candidate.visible !== false;
  if (definition.placement === "pane" && (PANE_CHOICES as readonly unknown[]).includes(candidate.pane)) {
    config.pane = candidate.pane as PaneChoice;
  }
  return config;
}

function sanitizeInput(input: IndicatorDefinition["inputs"][number], value: unknown): number | string {
  if (input.kind === "source") {
    return typeof value === "string" && (SOURCES as readonly string[]).includes(value) ? (value as Source) : input.default;
  }
  if (input.kind === "choice") {
    return typeof value === "string" && input.options.includes(value) ? value : input.default;
  }
  const number = typeof value === "number" ? value : Number.NaN;
  if (!Number.isFinite(number) || number < input.min || number > input.max) {
    return input.default;
  }
  return input.kind === "int" ? Math.round(number) : number;
}

/** Computes an indicator; returns null for unknown types. */
export function computeIndicator(config: IndicatorConfig, candles: readonly Candle[]): IndicatorOutput | null {
  const definition = findIndicator(config.type);
  return definition ? definition.compute(candles, config.inputs) : null;
}

/** Short legend label such as "SMA 20 close" or "MACD 12 26 9". */
export function indicatorLabel(config: IndicatorConfig, shortName: string): string {
  // Choices (a unit, a period) are words of the settings, not values; the legend's remark names them.
  const choices = new Set((findIndicator(config.type)?.inputs ?? []).filter((input) => input.kind === "choice").map((input) => input.key));
  const values = Object.entries(config.inputs)
    .filter(([key]) => !choices.has(key))
    .map(([, value]) => String(value));
  return [shortName, ...values].join(" ");
}
