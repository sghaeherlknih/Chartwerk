import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { PurchasesPanel } from "@/components/portfolio/purchases-panel";
import { summarize, type Lot } from "@/features/portfolio/portfolio";
import type { PortfolioState } from "@/features/portfolio/use-portfolio";
import { renderWithIntl } from "../../support/render";

// Synthetic purchases, not real holdings.
const lots: Lot[] = [
  { acquiredAt: "2024-05-10T08:30:00Z", sats: 50_000_000, costCents: 1_000_000, costUsdCents: 1_080_000, estimated: false, taxFreeFrom: "2025-05-11" },
  { acquiredAt: "2026-02-01T12:00:00Z", sats: 25_000_000, costCents: 1_250_000, costUsdCents: null, estimated: true, taxFreeFrom: "2027-02-02" },
];
const ready: PortfolioState = { status: "ready", lots, fetchedAt: "2026-12-03T09:00:00Z", stale: false };

describe("PurchasesPanel", () => {
  it("lists every purchase with its gain or loss and the totals", () => {
    renderWithIntl(<PurchasesPanel state={ready} summary={summarize(lots, "EUR", 40_000, "2026-12-03")} currency="EUR" onClose={vi.fn()} />);

    const panel = screen.getByRole("region", { name: "Meine Käufe" });
    const totals = within(panel).getByLabelText("Summen");
    expect(within(totals).getByText("0,75000000 BTC")).toBeInTheDocument();
    expect(within(totals).getByText("22.500,00 €")).toBeInTheDocument();
    expect(within(totals).getByText("+7.500,00 € (+33,33 %)")).toBeInTheDocument();
    // Value and average price are both 30,000 €.
    expect(within(totals).getAllByText("30.000,00 €")).toHaveLength(2);

    const rows = within(panel).getAllByRole("row").slice(1);
    expect(rows).toHaveLength(2);
    // Newest first.
    expect(within(rows[0]).getByText("(geschätzt)")).toBeInTheDocument();
    expect(within(rows[0]).getByText("-2.500,00 € (-20,00 %)")).toBeInTheDocument();
    expect(within(rows[1]).getByText("+10.000,00 € (+100,00 %)")).toBeInTheDocument();
    // Buy price and value are both 20,000 €.
    expect(within(rows[1]).getAllByText("20.000,00 €")).toHaveLength(2);
    expect(within(rows[1]).getByText(/^seit /)).toBeInTheDocument();
    expect(within(panel).getByText(/Stand BTCTracker/)).toBeInTheDocument();
  });

  it("names purchases without a dollar rate", () => {
    renderWithIntl(<PurchasesPanel state={ready} summary={summarize(lots, "USD", 43_000, "2026-12-03")} currency="USD" onClose={vi.fn()} />);

    expect(screen.getByText(/1 Kauf ohne Dollarkurs des Kauftags, nicht in Einstand, Gewinn und Ø Kaufkurs/)).toBeInTheDocument();
    const rows = screen.getAllByRole("row").slice(1);
    // Buy price, cost and gain: one dash each, no "– (–)".
    expect(within(rows[0]).getAllByText("–")).toHaveLength(3);
    expect(within(rows[0]).queryByText(/\(–\)/)).not.toBeInTheDocument();
  });

  it("says when the purchases are an earlier answer", () => {
    renderWithIntl(<PurchasesPanel state={{ ...ready, stale: true }} summary={summarize(lots, "EUR", 40_000, "2026-12-03")} currency="EUR" onClose={vi.fn()} />);

    expect(screen.getByText(/BTCTracker nicht erreichbar, Stand/)).toBeInTheDocument();
  });

  it("shows loading, failure and an empty holding", () => {
    const loading = renderWithIntl(<PurchasesPanel state={{ status: "loading" }} summary={null} currency="EUR" onClose={vi.fn()} />);
    expect(screen.getByText("Käufe werden geladen …")).toBeInTheDocument();
    loading.unmount();

    const failed = renderWithIntl(<PurchasesPanel state={{ status: "error" }} summary={null} currency="EUR" onClose={vi.fn()} />);
    expect(screen.getByRole("alert")).toHaveTextContent("BTCTracker ist gerade nicht erreichbar.");
    failed.unmount();

    renderWithIntl(<PurchasesPanel state={{ ...ready, lots: [] }} summary={summarize([], "EUR", 40_000, "2026-12-03")} currency="EUR" onClose={vi.fn()} />);
    expect(screen.getByText("Laut BTCTracker sind keine Käufe mehr im Bestand.")).toBeInTheDocument();
  });

  it("closes", async () => {
    const onClose = vi.fn();
    renderWithIntl(<PurchasesPanel state={ready} summary={summarize(lots, "EUR", 40_000, "2026-12-03")} currency="EUR" onClose={onClose} />);

    await userEvent.click(screen.getByRole("button", { name: "Meine Käufe schließen" }));

    expect(onClose).toHaveBeenCalledOnce();
  });
});
