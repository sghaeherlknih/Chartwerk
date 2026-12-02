import { fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { DrawingProperties } from "@/components/chart/drawing-properties";
import { parseLevelValue } from "@/components/chart/fib-levels-dialog";
import type { Drawing } from "@/features/drawings/types";
import { renderWithIntl } from "../../support/render";

const FIB: Drawing = {
  id: "4d3c2b1a-0f9e-4d8c-8b7a-6f5e4d3c2b1a",
  symbol: "BTCUSDT",
  kind: "fibRetracement",
  points: [
    { time: 60, price: 100 },
    { time: 120, price: 200 },
  ],
  style: { color: "#f9ad2b", width: 1, lineStyle: "solid" },
  text: "",
  locked: false,
  visible: true,
};

function properties(drawing: Drawing = FIB) {
  const props = { drawing, onChange: vi.fn(), onEditText: vi.fn(), onDuplicate: vi.fn(), onDelete: vi.fn() };
  renderWithIntl(<DrawingProperties {...props} />);
  return props;
}

async function openLevels() {
  const user = userEvent.setup();
  await user.click(screen.getByRole("button", { name: de.drawings.levels }));
  return { user, dialog: await screen.findByRole("dialog") };
}

describe("Fibonacci levels", () => {
  it("lists the default levels, the extra ones switched off", async () => {
    properties();
    const { dialog } = await openLevels();

    const values = within(dialog).getAllByRole("textbox").map((input) => (input as HTMLInputElement).value);
    expect(values).toEqual(["0", "0,236", "0,382", "0,5", "0,618", "0,786", "1", "1,272", "1,618", "2,618", "3,618", "4,236"]);
    expect(within(dialog).getByRole("checkbox", { name: "Stufe 7 anzeigen" })).toBeChecked();
    expect(within(dialog).getByRole("checkbox", { name: "Stufe 8 anzeigen" })).not.toBeChecked();
  });

  it("saves changed values, hidden levels, own colours and new levels", async () => {
    const props = properties();
    const { user, dialog } = await openLevels();

    await user.click(within(dialog).getByRole("checkbox", { name: "Stufe 2 anzeigen" }));
    await user.click(within(dialog).getByRole("checkbox", { name: "Stufe 9 anzeigen" }));
    const value = within(dialog).getByRole("textbox", { name: "Wert der Stufe 4" });
    await user.clear(value);
    await user.type(value, "0,65");
    fireEvent.change(within(dialog).getByLabelText("Farbe der Stufe 5"), { target: { value: "#26a69a" } });
    for (let i = 12; i > 7; i--) {
      await user.click(within(dialog).getByRole("button", { name: `Stufe ${i} entfernen` }));
    }
    await user.click(within(dialog).getByRole("button", { name: de.drawings.levelAdd }));
    await user.click(within(dialog).getByRole("button", { name: de.drawings.save }));

    expect(props.onChange).toHaveBeenCalledTimes(1);
    expect(props.onChange.mock.calls[0][0].levels).toEqual([
      { value: 0, visible: true },
      { value: 0.236, visible: false },
      { value: 0.382, visible: true },
      { value: 0.618, visible: true, color: "#26a69a" },
      { value: 0.65, visible: true },
      { value: 0.786, visible: true },
      { value: 1, visible: true },
      { value: 2, visible: true },
    ]);
  });

  it("blocks saving while a value is not a number in range", async () => {
    const props = properties();
    const { user, dialog } = await openLevels();
    const value = within(dialog).getByRole("textbox", { name: "Wert der Stufe 1" });

    await user.clear(value);
    await user.type(value, "abc");

    expect(within(dialog).getByRole("alert")).toHaveTextContent("zwischen -1000 und 1000");
    expect(value).toHaveAttribute("aria-invalid", "true");
    expect(within(dialog).getByRole("button", { name: de.drawings.save })).toBeDisabled();
    expect(props.onChange).not.toHaveBeenCalled();
  });

  it("drops a list equal to the defaults, so the drawing follows them", async () => {
    const props = properties({ ...FIB, levels: [{ value: 0.5, visible: true }] });
    const { user, dialog } = await openLevels();

    await user.click(within(dialog).getByRole("button", { name: de.drawings.levelsReset }));
    await user.click(within(dialog).getByRole("button", { name: de.drawings.save }));

    expect(props.onChange).toHaveBeenCalledWith(FIB);
    expect("levels" in props.onChange.mock.calls[0][0]).toBe(false);
  });

  it("is offered for Fibonacci tools only", () => {
    properties({ ...FIB, kind: "trendLine" });
    expect(screen.queryByRole("button", { name: de.drawings.levels })).not.toBeInTheDocument();
  });

  it("is disabled for a locked drawing", () => {
    properties({ ...FIB, locked: true });
    expect(screen.getByRole("button", { name: de.drawings.levels })).toBeDisabled();
  });

  it("reads decimal commas and points", () => {
    expect(parseLevelValue(" 0,618 ")).toBe(0.618);
    expect(parseLevelValue("1.272")).toBe(1.272);
    expect(parseLevelValue("-0.5")).toBe(-0.5);
    expect(parseLevelValue("")).toBeNull();
    expect(parseLevelValue("1001")).toBeNull();
    expect(parseLevelValue("x")).toBeNull();
  });
});
