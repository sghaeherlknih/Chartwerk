import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { SymbolSearch } from "@/components/chart/symbol-search";
import { errorResponse, jsonResponse, mockFetch, renderWithIntl } from "../../support/render";

const RESULTS = {
  items: [
    { symbol: "SOLUSDT", base: "SOL", quote: "USDT", pricePrecision: 2 },
    { symbol: "SOLEUR", base: "SOL", quote: "EUR", pricePrecision: 2 },
  ],
};

describe("SymbolSearch", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("searches as the user types and picks a result with the keyboard", async () => {
    // Initial empty search (no results, so the list below can only come from the typed search),
    // the typed search, and the reset after picking a result.
    const calls = mockFetch(jsonResponse(200, { items: [] }), jsonResponse(200, RESULTS), jsonResponse(200, RESULTS));
    const onSelect = vi.fn();
    const onOpenChange = vi.fn();
    renderWithIntl(<SymbolSearch open onOpenChange={onOpenChange} onSelect={onSelect} />);
    const user = userEvent.setup();

    await screen.findByText(de.chart.searchEmpty);
    // Typing before the initial search fired would replace it (one request for "sol" only).
    await waitFor(() => expect(calls).toHaveLength(1));
    await user.type(screen.getByRole("combobox", { name: de.chart.searchLabel }), "sol");
    await screen.findByText("SOLEUR");
    expect(calls.map((call) => call.url)).toContain("/api/v1/market/symbols?query=sol&limit=30");
    await user.keyboard("{ArrowDown}{Enter}");

    expect(onSelect).toHaveBeenCalledWith(RESULTS.items[1]);
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("strips characters that are not part of a symbol", async () => {
    mockFetch(jsonResponse(200, RESULTS), jsonResponse(200, RESULTS));
    renderWithIntl(<SymbolSearch open onOpenChange={() => {}} onSelect={() => {}} />);

    await userEvent.setup().type(screen.getByRole("combobox"), "s<o>l/ brk.b");

    // Spaces and dots stay for company names and share classes such as BRK.B.
    expect(screen.getByRole("combobox")).toHaveValue("sol brk.b");
  });

  it("selects a result by click", async () => {
    mockFetch(jsonResponse(200, RESULTS));
    const onSelect = vi.fn();
    renderWithIntl(<SymbolSearch open onOpenChange={() => {}} onSelect={onSelect} />);

    await userEvent.setup().click(await screen.findByRole("option", { name: /SOLUSDT/ }));

    expect(onSelect).toHaveBeenCalledWith(RESULTS.items[0]);
  });

  it("shows a translated error when the search fails", async () => {
    mockFetch(errorResponse(503, "market.unavailable"));
    renderWithIntl(<SymbolSearch open onOpenChange={() => {}} onSelect={() => {}} />);

    expect(await screen.findByText(de.errors.market.unavailable)).toBeInTheDocument();
  });
});

describe("SymbolSearch with stocks", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("marks stocks and shows their names", async () => {
    mockFetch(
      jsonResponse(200, {
        items: [
          { symbol: "QQQ", base: "QQQ", quote: "USD", pricePrecision: 2, assetClass: "stock", name: "Invesco QQQ Trust (Nasdaq-100)" },
          { symbol: "BTCUSDT", base: "BTC", quote: "USDT", pricePrecision: 2, assetClass: "crypto" },
        ],
      }),
    );
    renderWithIntl(<SymbolSearch open onOpenChange={vi.fn()} onSelect={vi.fn()} />);

    const qqq = await screen.findByRole("option", { name: /QQQ/ });
    expect(qqq).toHaveTextContent(de.chart.assetClass.stock);
    expect(qqq).toHaveTextContent("Invesco QQQ Trust (Nasdaq-100)");
    expect(screen.getByRole("option", { name: /BTCUSDT/ })).toHaveTextContent(de.chart.assetClass.crypto);
  });

  it("marks commodities and shows their names in the app's language", async () => {
    mockFetch(
      jsonResponse(200, {
        items: [
          { symbol: "XAGUSDT", base: "XAG", quote: "USDT", pricePrecision: 2, assetClass: "commodity", name: "Silver" },
          { symbol: "NEWUSDT", base: "NEW", quote: "USDT", pricePrecision: 2, assetClass: "commodity", name: "Something New" },
        ],
      }),
    );
    renderWithIntl(<SymbolSearch open onOpenChange={vi.fn()} onSelect={vi.fn()} />);

    const silver = await screen.findByRole("option", { name: /XAGUSDT/ });
    expect(silver).toHaveTextContent(de.chart.assetClass.commodity);
    expect(silver).toHaveTextContent("Silber");
    // A contract without a translation keeps the backend's name.
    expect(screen.getByRole("option", { name: /NEWUSDT/ })).toHaveTextContent("Something New");
  });
});
