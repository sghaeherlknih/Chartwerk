import { describe, expect, it } from "vitest";
import de from "../../../locales/de.json";
import en from "../../../locales/en.json";
import { computeIndicator, createIndicatorConfig, findIndicator, indicatorLabel, INDICATORS, sanitizeIndicatorConfig } from "@/features/indicators/registry";

const bollinger = findIndicator("bollinger")!;

describe("createIndicatorConfig", () => {
  it("uses the definition's defaults", () => {
    expect(createIndicatorConfig(bollinger, "abc")).toEqual({
      id: "abc",
      type: "bollinger",
      inputs: { length: 20, multiplier: 2, source: "close" },
      plots: {
        upper: { color: "#38bdf8", width: 1 },
        middle: { color: "#f9ad2b", width: 1 },
        lower: { color: "#38bdf8", width: 1 },
      },
      visible: true,
    });
  });
});

describe("sanitizeIndicatorConfig", () => {
  it("keeps valid stored settings", () => {
    const stored = { ...createIndicatorConfig(bollinger, "abc"), inputs: { length: 50, multiplier: 2.5, source: "hl2" }, visible: false };

    expect(sanitizeIndicatorConfig(stored)).toEqual({ ...stored, plots: createIndicatorConfig(bollinger, "abc").plots });
  });

  it("drops unknown indicators, malformed ids and non-objects", () => {
    expect(sanitizeIndicatorConfig({ id: "abc", type: "unknown" })).toBeNull();
    expect(sanitizeIndicatorConfig({ id: "<script>", type: "rsi" })).toBeNull();
    expect(sanitizeIndicatorConfig({ type: "rsi" })).toBeNull();
    expect(sanitizeIndicatorConfig("rsi")).toBeNull();
    expect(sanitizeIndicatorConfig(null)).toBeNull();
  });

  it("replaces out-of-range or wrongly typed inputs with defaults", () => {
    const config = sanitizeIndicatorConfig({ id: "abc", type: "bollinger", inputs: { length: 100_000, multiplier: "2", source: "evil" } });

    expect(config?.inputs).toEqual({ length: 20, multiplier: 2, source: "close" });
  });

  it("rounds integer inputs and validates colours and widths", () => {
    const config = sanitizeIndicatorConfig({
      id: "abc",
      type: "rsi",
      inputs: { length: 14.6 },
      plots: { value: { color: "red; background:url(x)", width: 9 } },
    });

    expect(config?.inputs.length).toBe(15);
    expect(config?.plots.value).toEqual({ color: "#a78bfa", width: 2 });
  });

  it("keeps a choice only among its options", () => {
    const unit = (value: unknown) => sanitizeIndicatorConfig({ id: "abc", type: "openInterestAll", inputs: { unit: value } })?.inputs.unit;

    expect(unit("quote")).toBe("quote");
    expect(unit("usd")).toBe("base");
    expect(unit(1)).toBe("base");
  });

  it("keeps a valid pane choice of indicators below the chart only", () => {
    const pane = (type: string, value: unknown) => sanitizeIndicatorConfig({ id: "abc", type, pane: value })?.pane;

    expect(pane("rsi", "above")).toBe("above");
    expect(pane("funding", "aboveOwnScale")).toBe("aboveOwnScale");
    expect(pane("rsi", "below")).toBeUndefined();
    expect(pane("rsi", 1)).toBeUndefined();
    expect(pane("sma", "above"), "on the price chart").toBeUndefined();
  });

  it("accepts custom colours in lower case", () => {
    const config = sanitizeIndicatorConfig({ id: "abc", type: "rsi", plots: { value: { color: "#FF00AA", width: 3 } } });

    expect(config?.plots.value).toEqual({ color: "#ff00aa", width: 3 });
  });

  it("lets the liquidation heatmap look back up to a year", () => {
    const lookback = (days: number) => sanitizeIndicatorConfig({ id: "abc", type: "liqHeatmap", inputs: { days } })?.inputs.days;

    expect(lookback(365)).toBe(365);
    expect(lookback(90)).toBe(90);
    expect(lookback(366)).toBe(7);
    expect(lookback(0)).toBe(7);
  });
});

describe("computeIndicator and labels", () => {
  it("returns null for unknown types", () => {
    expect(computeIndicator({ id: "x", type: "nope", inputs: {}, plots: {}, visible: true }, [])).toBeNull();
  });

  it("builds a short label from the inputs", () => {
    expect(indicatorLabel(createIndicatorConfig(bollinger, "abc"), "BB")).toBe("BB 20 2 close");
  });

  it("leaves choices out of the label; the legend's remark names them", () => {
    const interest = { ...createIndicatorConfig(findIndicator("openInterestAll")!, "abc"), inputs: { unit: "quote" } };

    expect(indicatorLabel(interest, "OI alle Börsen")).toBe("OI alle Börsen");
  });
});

describe("translations", () => {
  for (const [locale, messages] of [["de", de], ["en", en]] as const) {
    it(`${locale} names every indicator, input, plot and source`, () => {
      const block = messages.indicators as unknown as {
        types: Record<string, { short: string; name: string }>;
        inputs: Record<string, string>;
        choices: Record<string, Record<string, string>>;
        plots: Record<string, string>;
        categories: Record<string, string>;
      };
      for (const definition of INDICATORS) {
        expect(block.types[definition.type]?.short, definition.type).toBeTruthy();
        expect(block.types[definition.type]?.name, definition.type).toBeTruthy();
        expect(block.categories[definition.category], definition.category).toBeTruthy();
        definition.inputs.forEach((input) => expect(block.inputs[input.key], input.key).toBeTruthy());
        for (const input of definition.inputs) {
          if (input.kind === "choice") input.options.forEach((option) => expect(block.choices[input.key]?.[option], `${input.key}.${option}`).toBeTruthy());
        }
        definition.plots.forEach((plot) => expect(block.plots[plot.key], plot.key).toBeTruthy());
      }
    });
  }
});
