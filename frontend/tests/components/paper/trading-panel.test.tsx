import { act, renderHook, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { NextIntlClientProvider } from "next-intl";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { PaperToasts } from "@/components/paper/paper-toasts";
import { TradingPanel } from "@/components/paper/trading-panel";
import { PaperProvider, usePaper } from "@/features/paper/paper-provider";
import { equityOf, unrealizedOf } from "@/features/paper/types";
import { FakeEventSource } from "../../support/event-source";
import { FILL, paperBackend, POSITION, SNAPSHOT } from "../../support/paper";
import { renderWithIntl } from "../../support/render";

const paperStream = () => FakeEventSource.instances.find((source) => source.url === "/api/v1/paper/stream")!;

function renderPanel(symbol = "BTCUSDT") {
  renderWithIntl(
    <PaperProvider>
      <TradingPanel symbol={symbol} onClose={vi.fn()} />
      <PaperToasts />
    </PaperProvider>,
  );
  return userEvent.setup();
}

describe("paper trading", () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
  });

  afterEach(() => vi.unstubAllGlobals());

  it("values the account with live prices", () => {
    expect(equityOf(SNAPSHOT, { BTCUSDT: 62000 })).toBe(3994 + 6200);
    expect(equityOf(SNAPSHOT, {})).toBe(3994 + 6000);
    expect(unrealizedOf(POSITION, 62000)).toBeCloseTo(200);
    expect(unrealizedOf({ ...POSITION, quantity: -0.1 }, 62000)).toBeCloseTo(-200);
  });

  it("shows account value, profit, positions and open orders", async () => {
    paperBackend();
    renderPanel();

    await screen.findByLabelText(de.paper.summary);
    await waitFor(() => expect(screen.getByLabelText(de.paper.summary)).toHaveTextContent("10.194,00"));
    expect(screen.getByLabelText(de.paper.summary)).toHaveTextContent("194,00");
    const positions = screen.getByRole("list", { name: "Positionen (1)" });
    expect(positions).toHaveTextContent("Long");
    expect(positions).toHaveTextContent("200,00");
    expect(positions).toHaveTextContent("TP 65.000,00 · SL –");

    await userEvent.setup().click(screen.getByRole("tab", { name: "Orders (1)" }));
    expect(screen.getByRole("list", { name: "Orders (1)" })).toHaveTextContent("Limit 70.000,00");
  });

  it("places a market buy with a quantity from a share of the cash", async () => {
    const calls = paperBackend();
    const user = renderPanel();
    await screen.findByRole("form", { name: de.paper.ticket });
    await waitFor(() => expect(within(screen.getByRole("form", { name: de.paper.ticket })).getByText("62.000,00")).toBeInTheDocument());

    await user.click(screen.getByRole("button", { name: "50 %" }));
    expect(screen.getByRole("textbox", { name: de.paper.quantity })).toHaveValue(String(Number((3994 * 0.5 / (62000 * 1.001)).toFixed(6))));
    await user.type(screen.getByRole("textbox", { name: de.paper.stopLoss }), "58000");
    await user.click(screen.getByRole("button", { name: "BTCUSDT kaufen" }));

    await waitFor(() => expect(calls.some((call) => call.method === "POST")).toBe(true));
    expect(calls.find((call) => call.method === "POST")?.body).toMatchObject({ symbol: "BTCUSDT", side: "buy", type: "market", stopLoss: 58000 });
    expect(await screen.findByText(/Ausgeführt: Kaufen/)).toBeInTheDocument();
  });

  it("places a limit sell with its price", async () => {
    const calls = paperBackend();
    const user = renderPanel();
    await screen.findByRole("form", { name: de.paper.ticket });

    await user.click(screen.getByRole("radio", { name: de.paper.sides.sell }));
    await user.selectOptions(screen.getByRole("combobox", { name: de.paper.type }), de.paper.types.limit);
    await user.type(screen.getByRole("textbox", { name: de.paper.limitPrice }), "70000,5");
    await user.type(screen.getByRole("textbox", { name: de.paper.quantity }), "0.01");
    await user.click(screen.getByRole("button", { name: "BTCUSDT verkaufen" }));

    await waitFor(() => expect(calls.some((call) => call.method === "POST")).toBe(true));
    expect(calls.find((call) => call.method === "POST")?.body).toEqual({ symbol: "BTCUSDT", side: "sell", type: "limit", quantity: 0.01, limitPrice: 70000.5 });
    expect(await screen.findByText(/Limit-Order aufgegeben/)).toBeInTheDocument();
  });

  it("explains that only USDT pairs can be traded", async () => {
    paperBackend();
    renderPanel("ETHBTC");

    expect(await screen.findByText(/geht nur mit USDT-Paaren/)).toBeInTheDocument();
    expect(screen.queryByRole("form", { name: de.paper.ticket })).not.toBeInTheDocument();
  });

  it("closes positions, changes brackets, cancels orders and shows the history", async () => {
    const calls = paperBackend();
    const user = renderPanel();
    await screen.findByRole("list", { name: "Positionen (1)" });

    await user.click(screen.getByRole("button", { name: de.paper.editBrackets }));
    const takeProfit = screen.getByRole("textbox", { name: de.paper.takeProfit });
    await user.clear(takeProfit);
    await user.type(screen.getByRole("textbox", { name: de.paper.stopLoss }), "55000");
    await user.click(within(screen.getByRole("dialog")).getByRole("button", { name: de.paper.save }));
    await waitFor(() => expect(calls.some((call) => call.url.endsWith("/brackets"))).toBe(true));
    expect(calls.find((call) => call.url.endsWith("/brackets"))?.body).toEqual({ takeProfit: null, stopLoss: 55000 });

    await user.click(screen.getByRole("button", { name: "Position BTCUSDT schließen" }));
    await waitFor(() => expect(calls.some((call) => call.url === "/api/v1/paper/positions/BTCUSDT/close")).toBe(true));

    await user.click(screen.getByRole("tab", { name: "Orders (1)" }));
    await user.click(screen.getByRole("button", { name: "Order für BTCUSDT stornieren" }));
    await waitFor(() => expect(calls.some((call) => call.method === "DELETE")).toBe(true));

    await user.click(screen.getByRole("tab", { name: de.paper.tabs.history }));
    expect(await screen.findByRole("list", { name: de.paper.tabs.history })).toHaveTextContent("0,1 × 60.000,00");
  });

  it("resets the account with a new balance", async () => {
    const calls = paperBackend();
    const user = renderPanel();
    await screen.findByLabelText(de.paper.summary);

    await user.click(screen.getByRole("button", { name: de.paper.reset }));
    const balance = screen.getByRole("textbox", { name: "Startguthaben (USDT)" });
    await user.clear(balance);
    await user.type(balance, "50");
    await user.click(screen.getByRole("button", { name: de.paper.resetConfirm }));
    expect(screen.getByText(de.paper.invalidBalance)).toBeInTheDocument();
    await user.clear(balance);
    await user.type(balance, "25000");
    await user.click(screen.getByRole("button", { name: de.paper.resetConfirm }));

    await waitFor(() => expect(calls.some((call) => call.url === "/api/v1/paper/reset")).toBe(true));
    expect(calls.find((call) => call.url === "/api/v1/paper/reset")?.body).toEqual({ startingBalance: 25000 });
  });

  it("shows a toast and reloads the account when the backend fills an order", async () => {
    const calls = paperBackend();
    renderPanel();
    await screen.findByLabelText(de.paper.summary);
    const loads = calls.filter((call) => call.url === "/api/v1/paper/account").length;

    act(() => paperStream().emit("paper", { kind: "fill", fill: { ...FILL, side: "sell", reason: "takeProfit", price: 65000 } }));

    expect(await screen.findByText("Take-Profit: Verkaufen 0,1 BTCUSDT zu 65.000,00")).toBeInTheDocument();
    await waitFor(() => expect(calls.filter((call) => call.url === "/api/v1/paper/account").length).toBe(loads + 1));
  });

  it("is required for the panel", () => {
    expect(() =>
      renderHook(() => usePaper(), {
        wrapper: ({ children }: { children: ReactNode }) => (
          <NextIntlClientProvider locale="de" messages={de}>
            {children}
          </NextIntlClientProvider>
        ),
      }),
    ).toThrow();
  });
});
