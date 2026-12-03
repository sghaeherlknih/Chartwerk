import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { ChartWorkspace } from "@/components/chart/chart-workspace";
import type { ChartDrawings, PriceLevel } from "@/components/chart/price-chart";
import { AlertsProvider } from "@/features/alerts/alerts-provider";
import { ALERT } from "../../support/alerts";
import { FakeEventSource } from "../../support/event-source";
import { jsonResponse, mockFetchWith, renderWithIntl, type FetchCall } from "../../support/render";

vi.mock("@/features/alerts/notify", () => ({
  playAlertTone: vi.fn(),
  showDesktopNotification: vi.fn(),
  desktopPermission: () => "default",
  requestDesktopPermission: async () => "granted",
}));

const LINE_ID = "33333333-3333-4333-8333-333333333333";

// The canvas chart only reports alert levels and lets the test complete a horizontal line.
vi.mock("@/components/chart/price-chart", () => ({
  PriceChart: ({ drawings, levels }: { drawings: ChartDrawings; levels?: PriceLevel[] }) => (
    <div data-testid="price-chart" data-alert-levels={(levels ?? []).map((level) => level.price).join(",")}>
      <button
        type="button"
        onClick={() =>
          drawings.onCreate({
            id: LINE_ID,
            symbol: "BTCUSDT",
            kind: "horizontalLine",
            points: [{ time: 60, price: 104.5 }],
            style: { color: "#f9ad2b", width: 2, lineStyle: "solid" },
            text: "",
            locked: false,
            visible: true,
          })
        }
      >
        fake: place horizontal line
      </button>
    </div>
  ),
}));

const PAGE = {
  symbol: { symbol: "BTCUSDT", base: "BTC", quote: "USDT", pricePrecision: 2 },
  interval: "15m",
  candles: [{ time: 60, open: 100, high: 110, low: 90, close: 105, volume: 2 }],
};

const STOCK_PAGE = {
  symbol: { symbol: "AAPL", base: "AAPL", quote: "USD", pricePrecision: 2, assetClass: "stock", name: "Apple" },
  interval: "15m",
  candles: [{ time: 60, open: 200, high: 210, low: 190, close: 205, volume: 2 }],
};

function backend(page: object = PAGE): FetchCall[] {
  return mockFetchWith((call) => {
    if (call.url.startsWith("/api/v1/market/candles")) return jsonResponse(200, page);
    if (call.url.startsWith("/api/v1/drawings")) return call.method === "GET" ? jsonResponse(200, { items: [] }) : new Response(null, { status: 204 });
    if (call.url.startsWith("/api/v1/alerts/events")) return jsonResponse(200, { items: [], unseen: 2 });
    if (call.url === "/api/v1/alerts" && call.method === "GET") return jsonResponse(200, { items: [ALERT, { ...ALERT, id: "x", symbol: "ETHUSDT", price: 3000 }] });
    if (call.url === "/api/v1/alerts" && call.method === "POST") return jsonResponse(201, { ...ALERT, ...(call.body as object), id: "44444444-4444-4444-8444-444444444444" });
    throw new Error(`Unexpected request to ${call.url}`);
  });
}

function renderWorkspace() {
  return renderWithIntl(
    <AlertsProvider>
      <ChartWorkspace />
    </AlertsProvider>,
  );
}

describe("ChartWorkspace with alerts", () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    window.localStorage.clear();
  });

  it("draws the active alerts of the symbol and opens the panel from the toolbar", async () => {
    backend();
    renderWorkspace();
    await screen.findByText("BTC/USDT");

    await waitFor(() => expect(screen.getByTestId("price-chart")).toHaveAttribute("data-alert-levels", "106000"));
    const bell = screen.getByRole("button", { name: "Alarme, 2 neu" });
    await userEvent.setup().click(bell);

    expect(screen.getByRole("complementary", { name: de.alerts.panel })).toBeInTheDocument();
    expect(screen.getByRole("list", { name: de.alerts.listLabel })).toHaveTextContent("ETHUSDT");
  });

  it("creates an alert at the price of a selected horizontal line", async () => {
    const calls = backend();
    renderWorkspace();
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");

    await user.click(screen.getByRole("button", { name: "fake: place horizontal line" }));
    await user.click(screen.getByRole("button", { name: de.drawings.createAlert }));
    expect(screen.getByRole("textbox", { name: de.alerts.price })).toHaveValue("104.5");
    await user.click(screen.getByRole("button", { name: de.alerts.create }));

    await waitFor(() => expect(calls.some((call) => call.url === "/api/v1/alerts" && call.method === "POST")).toBe(true));
    expect(calls.find((call) => call.method === "POST" && call.url === "/api/v1/alerts")?.body).toMatchObject({ symbol: "BTCUSDT", price: 104.5, condition: "crossing" });
    await waitFor(() => expect(screen.getByTestId("price-chart").getAttribute("data-alert-levels")).toContain("104.5"));
  });

  it("opens a new alert at the last price with Alt+A", async () => {
    backend();
    renderWorkspace();
    const user = userEvent.setup();
    await screen.findByText("BTC/USDT");

    await user.keyboard("{Alt>}a{/Alt}");

    expect(await screen.findByRole("dialog")).toHaveTextContent(de.alerts.createTitle);
    expect(screen.getByRole("textbox", { name: de.alerts.price })).toHaveValue("105");
    expect(screen.getByRole("dialog")).not.toHaveTextContent(de.alerts.stockHint);
  });

  it("offers alerts on stocks and says when their prices are checked", async () => {
    window.localStorage.setItem("chart-workspace:v1", JSON.stringify({ symbol: "AAPL" }));
    backend(STOCK_PAGE);
    renderWorkspace();
    const user = userEvent.setup();
    await screen.findByText("Apple");

    await user.keyboard("{Alt>}a{/Alt}");

    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByRole("textbox", { name: de.alerts.symbol })).toHaveValue("AAPL");
    expect(within(dialog).getByRole("textbox", { name: de.alerts.price })).toHaveValue("205");
    expect(dialog).toHaveTextContent(de.alerts.stockHint);
  });
});
