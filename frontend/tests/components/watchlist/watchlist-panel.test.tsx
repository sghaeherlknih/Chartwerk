import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { formatTickerPrice, sortSymbols, WatchlistPanel } from "@/components/watchlist/watchlist-panel";
import { formatPercent } from "@/features/chart/format";
import { FakeEventSource } from "../../support/event-source";
import { jsonResponse, mockFetchWith, renderWithIntl, type FetchCall } from "../../support/render";

const LIST = { id: "5a5a5a5a-5a5a-4a5a-8a5a-5a5a5a5a5a5a", name: "Krypto", symbols: ["ETHUSDT", "BTCUSDT", "SOLUSDT"] };
const TICKERS = [
  { symbol: "BTCUSDT", lastPrice: 60649.66, changePercent: 3.2 },
  { symbol: "ETHUSDT", lastPrice: 2050.5, changePercent: -1.5 },
];

function backend(lists = [LIST]): FetchCall[] {
  return mockFetchWith((call) => {
    if (call.url.startsWith("/api/v1/market/tickers")) return jsonResponse(200, { items: TICKERS });
    if (call.url.startsWith("/api/v1/market/symbols")) return jsonResponse(200, { items: [{ symbol: "DOGEUSDT", base: "DOGE", quote: "USDT", pricePrecision: 5 }] });
    if (call.method === "GET") return jsonResponse(200, { items: lists });
    if (call.method === "POST") return jsonResponse(201, { id: "6b6b6b6b-6b6b-4b6b-8b6b-6b6b6b6b6b6b", ...(call.body as object) });
    if (call.method === "PATCH") return jsonResponse(200, { ...LIST, ...(call.body as object) });
    return new Response(null, { status: 204 });
  });
}

function renderPanel(onSelectSymbol = vi.fn()) {
  renderWithIntl(<WatchlistPanel activeSymbol="BTCUSDT" onSelectSymbol={onSelectSymbol} onClose={vi.fn()} />);
  return { onSelectSymbol, user: userEvent.setup() };
}

const symbolsInTable = () => within(screen.getByRole("table")).getAllByRole("button", { name: /USDT$/ }).map((button) => button.textContent);

describe("WatchlistPanel", () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
    window.localStorage.clear();
  });

  afterEach(() => vi.unstubAllGlobals());

  it("formats prices by size and sorts with symbols without prices last", () => {
    expect(formatTickerPrice(60649.66, "de")).toBe("60.649,66");
    expect(formatTickerPrice(2.5, "de")).toBe("2,50");
    expect(formatTickerPrice(0.08123, "de")).toBe("0,08123");
    const tickers = { A: { lastPrice: 2, changePercent: 1 }, B: { lastPrice: 1, changePercent: 5 } } as never;
    expect(sortSymbols(["C", "A", "B"], tickers, { key: "price", descending: false })).toEqual(["B", "A", "C"]);
    expect(sortSymbols(["C", "A", "B"], tickers, { key: "change", descending: true })).toEqual(["B", "A", "C"]);
    expect(sortSymbols(["C", "A", "B"], tickers, { key: "symbol", descending: false })).toEqual(["A", "B", "C"]);
    expect(sortSymbols(["C", "A", "B"], tickers, { key: "position", descending: false })).toEqual(["C", "A", "B"]);
  });

  it("shows the list with live prices and switches the chart on click", async () => {
    backend();
    const { onSelectSymbol, user } = renderPanel();

    expect(await screen.findByRole("cell", { name: "60.649,66" })).toBeInTheDocument();
    expect(screen.getByRole("cell", { name: formatPercent(-1.5, "de") })).toHaveClass("text-market-down");
    expect(screen.getByRole("button", { name: "BTCUSDT" })).toHaveAttribute("aria-current", "true");
    await user.click(screen.getByRole("button", { name: "ETHUSDT" }));

    expect(onSelectSymbol).toHaveBeenCalledWith("ETHUSDT");
  });

  it("sorts by a column and back to the list order", async () => {
    backend();
    const { user } = renderPanel();
    await screen.findByRole("cell", { name: "60.649,66" });
    expect(symbolsInTable()).toEqual(["ETHUSDT", "BTCUSDT", "SOLUSDT"]);

    await user.click(screen.getByRole("button", { name: de.watchlist.change }));
    expect(symbolsInTable()).toEqual(["ETHUSDT", "BTCUSDT", "SOLUSDT"]);
    expect(screen.getByRole("columnheader", { name: de.watchlist.change })).toHaveAttribute("aria-sort", "ascending");
    await user.click(screen.getByRole("button", { name: de.watchlist.change }));
    expect(symbolsInTable()).toEqual(["BTCUSDT", "ETHUSDT", "SOLUSDT"]);
    await user.click(screen.getByRole("button", { name: de.watchlist.change }));
    expect(symbolsInTable()).toEqual(["ETHUSDT", "BTCUSDT", "SOLUSDT"]);
  });

  it("adds and removes symbols", async () => {
    const calls = backend();
    const { user } = renderPanel();
    await screen.findByRole("table");

    await user.click(screen.getByRole("button", { name: "SOLUSDT entfernen" }));
    await waitFor(() => expect(calls.some((call) => call.method === "PATCH")).toBe(true));
    expect(calls.find((call) => call.method === "PATCH")?.body).toEqual({ symbols: ["ETHUSDT", "BTCUSDT"] });

    await user.click(screen.getByRole("button", { name: de.watchlist.addSymbol }));
    await user.click(within(await screen.findByRole("option", { name: /DOGEUSDT/ })).getByRole("button"));
    await waitFor(() => expect(calls.filter((call) => call.method === "PATCH")).toHaveLength(2));
    expect(calls.filter((call) => call.method === "PATCH")[1].body).toEqual({ symbols: ["ETHUSDT", "BTCUSDT", "DOGEUSDT"] });
  });

  it("creates a default list for new users", async () => {
    const calls = backend([]);
    const { user } = renderPanel();

    await user.click(await screen.findByRole("button", { name: de.watchlist.createDefault }));

    await waitFor(() => expect(calls.some((call) => call.method === "POST")).toBe(true));
    expect(calls.find((call) => call.method === "POST")?.body).toMatchObject({ name: "Krypto", symbols: expect.arrayContaining(["BTCUSDT", "ETHUSDT"]) });
    expect(await screen.findByRole("combobox", { name: de.watchlist.choose })).toHaveDisplayValue("Krypto");
  });

  it("creates, renames and deletes lists", async () => {
    const calls = backend();
    const { user } = renderPanel();
    await screen.findByRole("table");

    await user.click(screen.getByRole("button", { name: de.watchlist.newList }));
    await user.type(screen.getByRole("textbox", { name: de.watchlist.name }), "Altcoins{Enter}");
    await waitFor(() => expect(screen.getByRole("combobox", { name: de.watchlist.choose })).toHaveDisplayValue("Altcoins"));
    expect(window.localStorage.getItem("watchlist:selected")).toBe("6b6b6b6b-6b6b-4b6b-8b6b-6b6b6b6b6b6b");

    await user.selectOptions(screen.getByRole("combobox", { name: de.watchlist.choose }), "Krypto");
    await user.click(screen.getByRole("button", { name: "Krypto umbenennen" }));
    const name = screen.getByRole("textbox", { name: de.watchlist.name });
    await user.clear(name);
    await user.type(name, "Majors{Enter}");
    await waitFor(() => expect(calls.some((call) => call.method === "PATCH" && (call.body as { name?: string }).name === "Majors")).toBe(true));

    await user.click(screen.getByRole("button", { name: /löschen$/ }));
    await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: de.watchlist.deleteConfirm }));
    await waitFor(() => expect(calls.some((call) => call.method === "DELETE")).toBe(true));
  });
});
