import { act, fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { ClearDrawingsDialog, DrawingTextDialog } from "@/components/chart/drawing-dialogs";
import { DrawingProperties } from "@/components/chart/drawing-properties";
import { DrawingToolbar } from "@/components/chart/drawing-toolbar";
import { TOOL_GROUPS, type Drawing } from "@/features/drawings/types";
import { renderWithIntl } from "../../support/render";

const LINE: Drawing = {
  id: "3c2b1a0f-9e8d-4c7b-8a69-5f4e3d2c1b0a",
  symbol: "BTCUSDT",
  kind: "trendLine",
  points: [
    { time: 60, price: 100 },
    { time: 120, price: 110 },
  ],
  style: { color: "#f9ad2b", width: 2, lineStyle: "solid" },
  text: "Widerstand",
  locked: false,
  visible: true,
};

function toolbar(overrides: Partial<Parameters<typeof DrawingToolbar>[0]> = {}) {
  const props = {
    tool: null,
    magnet: false,
    hidden: false,
    canUndo: false,
    canRedo: false,
    hasDrawings: false,
    onToolChange: vi.fn(),
    onMagnetChange: vi.fn(),
    onHiddenChange: vi.fn(),
    onUndo: vi.fn(),
    onRedo: vi.fn(),
    onClearAll: vi.fn(),
    ...overrides,
  };
  renderWithIntl(<DrawingToolbar {...props} />);
  return props;
}

describe("DrawingToolbar", () => {
  it("lists every tool with a translated name in its group", async () => {
    const user = userEvent.setup();
    toolbar();

    for (const group of TOOL_GROUPS) {
      const groupName = de.drawings.groups[group.key as keyof typeof de.drawings.groups];
      await user.click(screen.getByRole("button", { name: `Alle Werkzeuge: ${groupName}` }));
      const menu = await screen.findByRole("menu");
      for (const kind of group.kinds) {
        expect(within(menu).getByRole("menuitemradio", { name: de.drawings.tools[kind] })).toBeInTheDocument();
      }
      await user.keyboard("{Escape}");
    }
    expect(screen.getByRole("button", { name: de.drawings.cursor })).toHaveAttribute("aria-pressed", "true");
  });

  it("picks a tool from a group's list and keeps it on the group's button", async () => {
    const user = userEvent.setup();
    const props = toolbar();

    await user.click(screen.getByRole("button", { name: "Alle Werkzeuge: Muster" }));
    await user.click(await screen.findByRole("menuitemradio", { name: de.drawings.tools.headShoulders }));

    expect(props.onToolChange).toHaveBeenCalledWith("headShoulders");
    await user.click(screen.getByRole("button", { name: de.drawings.tools.headShoulders }));
    expect(props.onToolChange).toHaveBeenLastCalledWith("headShoulders");
  });

  it("opens a group's list with a long press on a touch screen", () => {
    vi.useFakeTimers();
    try {
      const props = toolbar();
      const button = screen.getByRole("button", { name: de.drawings.tools.trendLine });

      fireEvent.pointerDown(button, { pointerType: "touch" });
      act(() => vi.advanceTimersByTime(500));
      fireEvent.pointerUp(button, { pointerType: "touch" });
      fireEvent.click(button);

      expect(screen.getByRole("menu")).toBeInTheDocument();
      expect(props.onToolChange).not.toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
    }
  });

  it("picks a tool", async () => {
    const user = userEvent.setup();
    const props = toolbar();
    await user.click(screen.getByRole("button", { name: de.drawings.tools.fibRetracement }));
    expect(props.onToolChange).toHaveBeenCalledWith("fibRetracement");
  });

  it("drops the active tool when it is clicked again", async () => {
    const user = userEvent.setup();
    const props = toolbar({ tool: "fibRetracement" });

    await user.click(screen.getByRole("button", { name: de.drawings.tools.fibRetracement }));

    expect(props.onToolChange).toHaveBeenCalledWith(null);
  });

  it("toggles magnet and visibility and disables what is unavailable", async () => {
    const user = userEvent.setup();
    const props = toolbar({ magnet: true, hidden: true, canUndo: true });

    await user.click(screen.getByRole("button", { name: de.drawings.magnet }));
    await user.click(screen.getByRole("button", { name: de.drawings.showAll }));
    await user.click(screen.getByRole("button", { name: de.drawings.undo }));

    expect(props.onMagnetChange).toHaveBeenCalledWith(false);
    expect(props.onHiddenChange).toHaveBeenCalledWith(false);
    expect(props.onUndo).toHaveBeenCalled();
    expect(screen.getByRole("button", { name: de.drawings.redo })).toBeDisabled();
    expect(screen.getByRole("button", { name: de.drawings.clearAll })).toBeDisabled();
  });
});

describe("DrawingProperties", () => {
  function properties(drawing: Drawing = LINE) {
    const props = { drawing, onChange: vi.fn(), onEditText: vi.fn(), onDuplicate: vi.fn(), onDelete: vi.fn() };
    renderWithIntl(<DrawingProperties {...props} />);
    return props;
  }

  it("changes width and line style", async () => {
    const user = userEvent.setup();
    const props = properties();

    await user.selectOptions(screen.getByRole("combobox", { name: de.drawings.width }), "4 px");

    expect(props.onChange).toHaveBeenCalledWith({ ...LINE, style: { ...LINE.style, width: 4 } });
  });

  it("reports the colour only once it is chosen", () => {
    const props = properties();
    const input = screen.getByLabelText(de.drawings.color);

    fireEvent.input(input, { target: { value: "#26a69a" } });
    expect(props.onChange).not.toHaveBeenCalled();
    fireEvent.change(input, { target: { value: "#26a69a" } });

    expect(props.onChange).toHaveBeenCalledWith({ ...LINE, style: { ...LINE.style, color: "#26a69a" } });
  });

  it("locks, duplicates and deletes", async () => {
    const user = userEvent.setup();
    const props = properties();

    await user.click(screen.getByRole("button", { name: de.drawings.lock }));
    await user.click(screen.getByRole("button", { name: de.drawings.duplicate }));
    await user.click(screen.getByRole("button", { name: de.drawings.delete }));
    await user.click(screen.getByRole("button", { name: de.drawings.editText }));

    expect(props.onChange).toHaveBeenCalledWith({ ...LINE, locked: true });
    expect(props.onDuplicate).toHaveBeenCalled();
    expect(props.onDelete).toHaveBeenCalled();
    expect(props.onEditText).toHaveBeenCalled();
  });

  it("disables style changes of a locked drawing", () => {
    properties({ ...LINE, locked: true });

    expect(screen.getByRole("combobox", { name: de.drawings.width })).toBeDisabled();
    expect(screen.getByLabelText(de.drawings.color)).toBeDisabled();
    expect(screen.getByRole("button", { name: de.drawings.unlock })).toHaveAttribute("aria-pressed", "true");
  });
});

describe("drawing dialogs", () => {
  it("edits the text, trimmed", async () => {
    const user = userEvent.setup();
    const onSave = vi.fn();
    renderWithIntl(<DrawingTextDialog drawing={LINE} onClose={vi.fn()} onSave={onSave} />);
    const input = screen.getByRole("textbox", { name: de.drawings.textLabel });
    expect(input).toHaveValue("Widerstand");

    await user.clear(input);
    await user.type(input, "  Unterstützung {Enter}");

    expect(onSave).toHaveBeenCalledWith("Unterstützung");
  });

  it("asks before deleting all drawings", async () => {
    const user = userEvent.setup();
    const onConfirm = vi.fn();
    const onClose = vi.fn();
    renderWithIntl(<ClearDrawingsDialog open symbol="ETHUSDT" count={3} onClose={onClose} onConfirm={onConfirm} />);

    expect(screen.getByRole("dialog")).toHaveTextContent("Alle 3 Zeichnungen auf ETHUSDT werden gelöscht.");
    await user.click(screen.getByRole("button", { name: de.drawings.cancel }));
    await user.click(screen.getByRole("button", { name: de.drawings.clearConfirm }));

    expect(onClose).toHaveBeenCalled();
    expect(onConfirm).toHaveBeenCalled();
  });
});
