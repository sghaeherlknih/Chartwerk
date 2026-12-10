import { render } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { SymbolLink } from "@/features/chart/symbol-link";

const router = vi.hoisted(() => ({ replace: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => router }));

const update = vi.hoisted(() => vi.fn());
vi.mock("@/features/chart/preferences", () => ({
  useChartPreferences: () => [{}, update],
  panePatch: (_current: unknown, _index: number, patch: object) => patch,
}));
// The server state counts as loaded here; preferences-sync.test.tsx covers the waiting.
vi.mock("@/features/chart/preferences-sync", () => ({ afterServerSettings: (change: () => void) => change() }));

describe("SymbolLink", () => {
  afterEach(() => {
    window.history.replaceState(null, "", "/");
    router.replace.mockReset();
    update.mockReset();
  });

  it("opens the symbol from the address in the active pane and tidies the address", () => {
    window.history.replaceState(null, "", "/?symbol=ethusdt");

    render(<SymbolLink />);

    expect(update).toHaveBeenCalledTimes(1);
    const patch = update.mock.calls[0][0] as (current: { activePane: number }) => object;
    expect(patch({ activePane: 1 })).toEqual({ symbol: "ETHUSDT" });
    expect(router.replace).toHaveBeenCalledWith("/");
  });

  it("opens stocks with one letter or a share class", () => {
    window.history.replaceState(null, "", "/?symbol=brk.b");

    render(<SymbolLink />);

    const patch = update.mock.calls[0][0] as (current: { activePane: number }) => object;
    expect(patch({ activePane: 0 })).toEqual({ symbol: "BRK.B" });
  });

  it("ignores anything that is not a symbol", () => {
    window.history.replaceState(null, "", "/?symbol=%3Cscript%3E");

    render(<SymbolLink />);

    expect(update).not.toHaveBeenCalled();
    expect(router.replace).toHaveBeenCalledWith("/");
  });

  it("does nothing without the parameter", () => {
    render(<SymbolLink />);

    expect(router.replace).not.toHaveBeenCalled();
  });
});
