import { describe, expect, it } from "vitest";
import { DEFAULT_PREFERENCES, panePatch, paneView, parsePreferences } from "@/features/chart/preferences";

describe("multi-chart preferences", () => {
  it("reads settings saved before layouts existed as the first pane", () => {
    const parsed = parsePreferences(JSON.stringify({ symbol: "ETHUSDT", interval: "1h", indicators: [] }));

    expect(parsed.symbol).toBe("ETHUSDT");
    expect(parsed.layout).toBe("1");
    expect(parsed.activePane).toBe(0);
    expect(parsed.extraPanes.map((pane) => pane.symbol)).toEqual(["ETHUSDT", "SOLUSDT", "BNBUSDT"]);
  });

  it("checks layout, active pane and every extra pane field by field", () => {
    const parsed = parsePreferences(
      JSON.stringify({
        layout: "4",
        activePane: 3,
        extraPanes: [{ symbol: "XRPUSDT", interval: "97m", chartType: "line" }, "garbage", { symbol: "bad symbol", autoScale: false }],
      }),
    );

    expect(parsed.layout).toBe("4");
    expect(parsed.activePane).toBe(3);
    expect(parsed.extraPanes[0]).toMatchObject({ symbol: "XRPUSDT", interval: DEFAULT_PREFERENCES.interval, chartType: "line" });
    expect(parsed.extraPanes[1].symbol).toBe("SOLUSDT");
    expect(parsed.extraPanes[2]).toMatchObject({ symbol: "BNBUSDT", autoScale: false });
    expect(parsePreferences(JSON.stringify({ layout: "9" })).layout).toBe("1");
    expect(parsePreferences(JSON.stringify({ layout: "2h", activePane: 3 })).activePane).toBe(0);
  });

  it("gives each pane its own view and routes its changes", () => {
    const preferences = { ...DEFAULT_PREFERENCES, layout: "2h" as const, customIntervals: ["45m"] };

    const second = paneView(preferences, 1);
    expect(second.symbol).toBe("ETHUSDT");
    expect(second.customIntervals).toEqual(["45m"]);
    expect(paneView(preferences, 0)).toBe(preferences);

    const patch = panePatch(preferences, 1, { symbol: "DOGEUSDT", customIntervals: ["10h", "45m"] });
    expect(patch.customIntervals).toEqual(["10h", "45m"]);
    expect(patch.symbol).toBeUndefined();
    expect(patch.extraPanes?.[0].symbol).toBe("DOGEUSDT");
    expect(patch.extraPanes?.[1]).toBe(preferences.extraPanes[1]);
    expect(panePatch(preferences, 0, { symbol: "DOGEUSDT" })).toEqual({ symbol: "DOGEUSDT" });
    expect(panePatch(preferences, 2, { layout: "1" })).toEqual({ layout: "1" });
  });
});
