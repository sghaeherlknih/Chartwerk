import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { CustomTimeframeDialog } from "@/components/chart/custom-timeframe-dialog";
import { renderWithIntl } from "../../support/render";

function open() {
  const onSubmit = vi.fn();
  const onOpenChange = vi.fn();
  renderWithIntl(<CustomTimeframeDialog open onOpenChange={onOpenChange} onSubmit={onSubmit} />);
  return { onSubmit, onOpenChange, user: userEvent.setup() };
}

describe("CustomTimeframeDialog", () => {
  it("submits a buildable timeframe as an interval code", async () => {
    const { onSubmit, user } = open();
    const count = screen.getByRole("spinbutton", { name: de.chart.customCount });

    await user.clear(count);
    await user.type(count, "45");
    await user.selectOptions(screen.getByRole("combobox", { name: de.chart.customUnit }), de.chart.units.m);
    await user.click(screen.getByRole("button", { name: de.chart.customApply }));

    expect(onSubmit).toHaveBeenCalledWith("45m");
  });

  it("explains why a timeframe cannot be built", async () => {
    const { onSubmit, user } = open();
    const count = screen.getByRole("spinbutton", { name: de.chart.customCount });

    await user.clear(count);
    await user.type(count, "97");
    await user.selectOptions(screen.getByRole("combobox", { name: de.chart.customUnit }), de.chart.units.m);
    await user.click(screen.getByRole("button", { name: de.chart.customApply }));

    expect(onSubmit).not.toHaveBeenCalled();
    expect(count).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByText(/Erlaubt sind 1 bis 720 Minuten/)).toBeInTheDocument();
  });

  it("closes on cancel", async () => {
    const { onOpenChange, user } = open();

    await user.click(screen.getByRole("button", { name: de.chart.customCancel }));

    expect(onOpenChange).toHaveBeenCalledWith(false);
  });
});
