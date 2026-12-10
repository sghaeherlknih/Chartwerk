import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { IndicatorLegend } from "@/components/chart/indicator-legend";
import { IndicatorPicker } from "@/components/chart/indicator-picker";
import { IndicatorSettings, parseInput } from "@/components/chart/indicator-settings";
import { createIndicatorConfig, findIndicator, MAX_INDICATORS } from "@/features/indicators/registry";
import { renderWithIntl } from "../../support/render";

describe("IndicatorPicker", () => {
  it("filters by name and adds the picked indicator", async () => {
    const onAdd = vi.fn();
    renderWithIntl(<IndicatorPicker open onOpenChange={() => {}} activeCount={0} onAdd={onAdd} />);
    const user = userEvent.setup();

    await user.type(screen.getByLabelText(de.indicators.searchLabel), "bollinger");
    const results = within(screen.getByRole("dialog")).getAllByRole("button").filter((b) => b.textContent?.includes("BB"));
    expect(results).toHaveLength(1);
    expect(screen.queryByText(de.indicators.types.rsi.name)).not.toBeInTheDocument();
    await user.click(results[0]);

    expect(onAdd).toHaveBeenCalledWith(findIndicator("bollinger"));
    expect(screen.getByRole("status")).toHaveTextContent("BB hinzugefügt.");
  });

  it("groups indicators by category", () => {
    renderWithIntl(<IndicatorPicker open onOpenChange={() => {}} activeCount={0} onAdd={() => {}} />);

    expect(screen.getByRole("region", { name: de.indicators.categories.oscillators })).toHaveTextContent("RSI");
  });

  it("explains and blocks adding beyond the limit", () => {
    renderWithIntl(<IndicatorPicker open onOpenChange={() => {}} activeCount={MAX_INDICATORS} onAdd={() => {}} />);

    expect(screen.getByRole("status")).toHaveTextContent(`Höchstens ${MAX_INDICATORS}`);
    expect(screen.getByRole("button", { name: /^RSI\s*Relative Strength Index$/ })).toBeDisabled();
  });
});

describe("IndicatorSettings", () => {
  const rsi = createIndicatorConfig(findIndicator("rsi")!, "rsi-1");

  it("saves changed parameters and colours", async () => {
    const onSave = vi.fn();
    renderWithIntl(<IndicatorSettings config={rsi} onClose={() => {}} onSave={onSave} />);
    const user = userEvent.setup();
    const length = screen.getByLabelText(de.indicators.inputs.length);

    await user.clear(length);
    await user.type(length, "21");
    await user.selectOptions(screen.getByLabelText(de.indicators.inputs.source), "hl2");
    await user.click(screen.getByRole("button", { name: de.indicators.save }));

    expect(onSave).toHaveBeenCalledWith({ ...rsi, inputs: { length: 21, source: "hl2" } });
  });

  it("rejects values outside the allowed range", async () => {
    const onSave = vi.fn();
    renderWithIntl(<IndicatorSettings config={rsi} onClose={() => {}} onSave={onSave} />);
    const user = userEvent.setup();
    const length = screen.getByLabelText(de.indicators.inputs.length);

    await user.clear(length);
    await user.type(length, "0");
    await user.click(screen.getByRole("button", { name: de.indicators.save }));

    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByText("Erlaubt: 1 bis 500.")).toBeInTheDocument();
    expect(length).toHaveAttribute("aria-invalid", "true");
  });

  it("restores the defaults", async () => {
    const onSave = vi.fn();
    const changed = { ...rsi, inputs: { length: 30, source: "open" } };
    renderWithIntl(<IndicatorSettings config={changed} onClose={() => {}} onSave={onSave} />);
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: de.indicators.reset }));
    await user.click(screen.getByRole("button", { name: de.indicators.save }));

    expect(onSave).toHaveBeenCalledWith(rsi);
  });

  it("lets an indicator below the chart join the pane above, and back", async () => {
    const onSave = vi.fn();
    const { unmount } = renderWithIntl(<IndicatorSettings config={rsi} onClose={() => {}} onSave={onSave} />);
    const user = userEvent.setup();
    const pane = screen.getByLabelText(de.indicators.paneLabel);
    expect(pane).toHaveAccessibleDescription(de.indicators.paneHint);

    await user.selectOptions(pane, de.indicators.paneChoices.aboveOwnScale);
    await user.click(screen.getByRole("button", { name: de.indicators.save }));
    expect(onSave).toHaveBeenLastCalledWith({ ...rsi, pane: "aboveOwnScale" });
    unmount();

    renderWithIntl(<IndicatorSettings config={{ ...rsi, pane: "above" }} onClose={() => {}} onSave={onSave} />);
    await user.selectOptions(screen.getByLabelText(de.indicators.paneLabel), de.indicators.paneChoices.own);
    await user.click(screen.getByRole("button", { name: de.indicators.save }));
    expect(onSave.mock.lastCall?.[0].pane).toBeUndefined();
  });

  it("offers the named options of a choice and saves the picked one", async () => {
    const onSave = vi.fn();
    const funding = createIndicatorConfig(findIndicator("funding")!, "funding-1");
    renderWithIntl(<IndicatorSettings config={funding} onClose={() => {}} onSave={onSave} />);
    const user = userEvent.setup();
    const rate = screen.getByLabelText(de.indicators.inputs.rate);

    expect(within(rate).getAllByRole("option").map((option) => option.textContent)).toEqual([de.indicators.choices.rate["8h"], de.indicators.choices.rate.year]);
    await user.selectOptions(rate, de.indicators.choices.rate.year);
    await user.click(screen.getByRole("button", { name: de.indicators.save }));

    expect(onSave).toHaveBeenCalledWith({ ...funding, inputs: { rate: "year" } });
  });

  it("offers no pane choice for indicators on the price chart", () => {
    renderWithIntl(<IndicatorSettings config={createIndicatorConfig(findIndicator("sma")!, "sma-1")} onClose={() => {}} onSave={() => {}} />);

    expect(screen.queryByLabelText(de.indicators.paneLabel)).not.toBeInTheDocument();
  });

  it("offers colours but no line width for bar markers", () => {
    const markers = createIndicatorConfig(findIndicator("liqEvents")!, "liq-1");
    renderWithIntl(<IndicatorSettings config={markers} onClose={() => {}} onSave={() => {}} />);

    expect(screen.getByLabelText(de.indicators.inputs.minValue)).toHaveValue(10_000);
    expect(screen.getByLabelText(`Farbe von ${de.indicators.plots.longs}`)).toBeInTheDocument();
    expect(screen.queryByLabelText(`Linienstärke von ${de.indicators.plots.longs}`)).not.toBeInTheDocument();
    expect(screen.queryAllByRole("combobox")).toHaveLength(0);
  });
});

describe("parseInput", () => {
  const length = { key: "length", kind: "int" as const, default: 14, min: 1, max: 500 };
  const factor = { key: "factor", kind: "float" as const, default: 2, min: 0.1, max: 10, step: 0.1 };

  it("accepts values within bounds, including German decimal commas", () => {
    expect(parseInput(length, "21")).toBe(21);
    expect(parseInput(factor, "2,5")).toBe(2.5);
  });

  it("rejects empty, fractional, out-of-range and non-numeric values", () => {
    expect(parseInput(length, "")).toBeNull();
    expect(parseInput(length, "2.5")).toBeNull();
    expect(parseInput(length, "501")).toBeNull();
    expect(parseInput(factor, "abc")).toBeNull();
    expect(parseInput({ key: "source", kind: "source", default: "close" }, "evil")).toBeNull();
  });
});

describe("IndicatorLegend", () => {
  it("shows label and values and passes the id to every action", async () => {
    const definition = findIndicator("sma")!;
    const config = createIndicatorConfig(definition, "sma-1");
    const handlers = { onToggle: vi.fn(), onSettings: vi.fn(), onRemove: vi.fn() };
    renderWithIntl(
      <IndicatorLegend
        indicators={[{ config, definition, output: { plots: { value: [NaN, 101.239] } } }]}
        index={1}
        pricePrecision={2}
        {...handlers}
      />,
    );
    const user = userEvent.setup();

    expect(screen.getByText("SMA 20 close")).toBeInTheDocument();
    expect(screen.getByText("101,24")).toHaveStyle({ color: "#f9ad2b" });
    await user.click(screen.getByRole("button", { name: "SMA ausblenden" }));
    await user.click(screen.getByRole("button", { name: "Einstellungen von SMA" }));
    await user.click(screen.getByRole("button", { name: "SMA entfernen" }));

    expect(handlers.onToggle).toHaveBeenCalledWith("sma-1");
    expect(handlers.onSettings).toHaveBeenCalledWith("sma-1");
    expect(handlers.onRemove).toHaveBeenCalledWith("sma-1");

    await user.click(screen.getByRole("button", { name: "Indikatoren (1)" }));
    expect(screen.queryByText("SMA 20 close")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Indikatoren (1)" })).toHaveAttribute("aria-expanded", "false");
  });

  it("shows a remark and, as an alert, why an indicator draws nothing", () => {
    const definition = findIndicator("sma")!;
    const handlers = { onToggle: vi.fn(), onSettings: vi.fn(), onRemove: vi.fn() };
    renderWithIntl(
      <IndicatorLegend
        indicators={[
          { config: createIndicatorConfig(definition, "a"), definition, output: { plots: {} }, note: "Aus anderer Quelle." },
          { config: createIndicatorConfig(definition, "b"), definition, output: { plots: {} }, error: "Keine Daten." },
        ]}
        index={0}
        pricePrecision={2}
        {...handlers}
      />,
    );

    expect(screen.getByText("Aus anderer Quelle.")).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent("Keine Daten.");
  });

  it("shows small percentages with four decimals and larger ones with two", () => {
    const funding = findIndicator("funding")!;
    const volatility = findIndicator("realizedVol")!;
    const handlers = { onToggle: vi.fn(), onSettings: vi.fn(), onRemove: vi.fn() };
    renderWithIntl(
      <IndicatorLegend
        indicators={[
          { config: createIndicatorConfig(funding, "a"), definition: funding, output: { plots: { value: [0.01] } } },
          { config: createIndicatorConfig(volatility, "b"), definition: volatility, output: { plots: { value: [45.2] } } },
        ]}
        index={0}
        pricePrecision={2}
        {...handlers}
      />,
    );

    expect(screen.getByText("0,0100 %")).toBeInTheDocument();
    expect(screen.getByText("45,20 %")).toBeInTheDocument();
  });
});
