import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { checkScript, ScriptPanel } from "@/components/script/script-panel";
import { parsePreferences } from "@/features/chart/preferences";
import type { Candle } from "@/features/chart/types";
import { scriptIndicators } from "@/features/script/script-indicators";
import { ScriptsProvider, type Script } from "@/features/script/scripts-provider";
import { jsonResponse, mockFetchWith, renderWithIntl, type FetchCall } from "../../support/render";

const SCRIPT: Script = { id: "1a1a1a1a-1a1a-4a1a-8a1a-1a1a1a1a1a1a", name: "EMA-Kreuz", source: "plot(ema(close, 3))\nbuy(close > open)", updatedAt: "2026-12-01T10:00:00Z" };
const NEW_ID = "2b2b2b2b-2b2b-4b2b-8b2b-2b2b2b2b2b2b";

function backend(scripts: Script[] = [SCRIPT]): FetchCall[] {
  return mockFetchWith((call) => {
    if (call.method === "GET") return jsonResponse(200, { items: scripts });
    if (call.method === "POST") return jsonResponse(201, { id: NEW_ID, updatedAt: "2026-12-01T11:00:00Z", ...(call.body as object) });
    if (call.method === "PUT") return jsonResponse(200, { id: SCRIPT.id, updatedAt: "2026-12-01T11:00:00Z", ...(call.body as object) });
    return new Response(null, { status: 204 });
  });
}

function renderPanel(props: Partial<Parameters<typeof ScriptPanel>[0]> = {}) {
  const handlers = { onToggleApplied: vi.fn(), onTest: vi.fn(), onClose: vi.fn() };
  renderWithIntl(
    <ScriptsProvider>
      <ScriptPanel applied={[]} initialId={null} {...handlers} {...props} />
    </ScriptsProvider>,
  );
  return { ...handlers, user: userEvent.setup() };
}

const candles: Candle[] = Array.from({ length: 30 }, (_, i) => ({ time: (i + 1) * 60, open: 100 + i, high: 102 + i, low: 99 + i, close: 101 + i, volume: 1 }));

describe("ScriptPanel", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("checks what a script produces", () => {
    expect(checkScript("plot(close)\nplot(open)\nbuy(close > open)")).toMatchObject({ error: null, plots: 2, signals: true });
    expect(checkScript("plot(foo)").error?.code).toBe("unknownName");
  });

  it("starts a new script from the template and saves it", async () => {
    const calls = backend([]);
    const { user } = renderPanel();
    const status = await screen.findByRole("status");
    expect(status).toHaveTextContent("Keine Fehler. 2 Linien, mit Strategie-Signalen.");

    const name = screen.getByRole("textbox", { name: de.script.name });
    await user.clear(name);
    await user.type(name, "Mein Kreuz");
    await user.click(screen.getByRole("button", { name: de.script.save }));

    await waitFor(() => expect(calls.some((call) => call.method === "POST")).toBe(true));
    expect(calls.find((call) => call.method === "POST")?.body).toMatchObject({ name: "Mein Kreuz" });
    await waitFor(() => expect(screen.getByRole("combobox", { name: de.script.choose })).toHaveDisplayValue("Mein Kreuz"));
  });

  it("shows errors with their position while typing", async () => {
    backend();
    const { user } = renderPanel({ initialId: SCRIPT.id });
    const source = await screen.findByRole("textbox", { name: de.script.source });
    await waitFor(() => expect(source).toHaveValue(SCRIPT.source));

    await user.clear(source);
    await user.type(source, "plot(sma(close))");

    expect(screen.getByRole("status")).toHaveTextContent("Zeile 1, Spalte 6: „sma“ braucht 2 bis 2 Angaben.");
    expect(screen.getByRole("button", { name: de.script.applyToChart })).toBeDisabled();
  });

  it("applies a saved script to the chart and opens it in the strategy tester", async () => {
    backend();
    const { user, onToggleApplied, onTest } = renderPanel({ initialId: SCRIPT.id });
    await waitFor(() => expect(screen.getByRole("textbox", { name: de.script.name })).toHaveValue(SCRIPT.name));

    await user.click(screen.getByRole("button", { name: de.script.applyToChart }));
    await user.click(screen.getByRole("button", { name: de.script.test }));

    expect(onToggleApplied).toHaveBeenCalledWith(SCRIPT.id);
    expect(onTest).toHaveBeenCalledWith(SCRIPT.id);
  });

  it("deletes a script after confirmation and removes it from the chart", async () => {
    const calls = backend();
    const { user, onToggleApplied } = renderPanel({ initialId: SCRIPT.id, applied: [SCRIPT.id] });
    await waitFor(() => expect(screen.getByRole("textbox", { name: de.script.name })).toHaveValue(SCRIPT.name));

    await user.click(screen.getByRole("button", { name: de.script.delete }));
    await user.click(within(screen.getByRole("dialog")).getByRole("button", { name: de.script.deleteConfirm }));

    expect(onToggleApplied).toHaveBeenCalledWith(SCRIPT.id);
    await waitFor(() => expect(calls.some((call) => call.method === "DELETE")).toBe(true));
  });
});

describe("scripts on the chart", () => {
  it("turns applied scripts into indicators and failing ones into errors", () => {
    const failing = { ...SCRIPT, id: "3c3c3c3c-3c3c-4c3c-8c3c-3c3c3c3c3c3c", name: "Kaputt", source: "plot(nope)" };
    const rendered = scriptIndicators(
      [
        { id: SCRIPT.id, visible: true },
        { id: failing.id, visible: false },
        { id: "4d4d4d4d-4d4d-4d4d-8d4d-4d4d4d4d4d4d", visible: true },
      ],
      [SCRIPT, failing],
      candles,
      (error) => `Fehler ${error.code}`,
    );

    expect(rendered).toHaveLength(2);
    expect(rendered[0]).toMatchObject({ label: "EMA-Kreuz", config: { id: `script-${SCRIPT.id}`, visible: true } });
    expect(rendered[0].definition.placement).toBe("overlay");
    expect(rendered[0].output.plots.p0).toHaveLength(candles.length);
    expect(rendered[1]).toMatchObject({ label: "Kaputt", error: "Fehler unknownName", config: { visible: false } });
  });

  it("keeps valid applied scripts in the chart settings", () => {
    const parsed = parsePreferences(JSON.stringify({ scripts: [{ id: SCRIPT.id, visible: false }, { id: SCRIPT.id }, { id: "bad" }, "x"] }));

    expect(parsed.scripts).toEqual([{ id: SCRIPT.id, visible: false }]);
  });
});
