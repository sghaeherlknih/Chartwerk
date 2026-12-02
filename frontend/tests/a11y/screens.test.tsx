import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import de from "../../locales/de.json";
import { UserManagement } from "@/components/admin/user-management";
import { AppHeader } from "@/components/app/app-header";
import { LoginForm } from "@/components/auth/login-form";
import { SecondStep } from "@/components/auth/second-step";
import { PushSettings } from "@/components/push/push-settings";
import { SecuritySettings } from "@/components/security/security-settings";
import { ChartWorkspace } from "@/components/chart/chart-workspace";
import { Screener } from "@/components/screener/screener";
import { SessionProvider } from "@/components/session-provider";
import { AlertsProvider } from "@/features/alerts/alerts-provider";
import { PaperProvider } from "@/features/paper/paper-provider";
import { ScriptsProvider } from "@/features/script/scripts-provider";
import { accessibilityViolations } from "../support/axe";
import { FakeEventSource } from "../support/event-source";
import { ALERT } from "../support/alerts";
import { SNAPSHOT } from "../support/paper";
import { device, fakeSubscription, installPushBrowser, SERVER_KEY, uninstallPushBrowser } from "../support/push";
import { jsonResponse, mockFetchWith, renderWithIntl } from "../support/render";

const router = vi.hoisted(() => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => router, usePathname: () => "/" }));
// The canvas chart cannot render in jsdom; its surroundings are what is checked here.
vi.mock("@/components/chart/price-chart", () => ({ PriceChart: () => <div data-testid="price-chart" /> }));

const ADMIN_ID = "11111111-1111-4111-8111-111111111111";
const CANDLES = Array.from({ length: 60 }, (_, i) => ({ time: (i + 1) * 900, open: 100 + i, high: 102 + i, low: 99 + i, close: 101 + i, volume: 3 }));

function backend() {
  return mockFetchWith((call) => {
    const url = call.url;
    if (url.startsWith("/api/v1/market/candles")) return jsonResponse(200, { symbol: { symbol: "BTCUSDT", base: "BTC", quote: "USDT", pricePrecision: 2 }, interval: "15m", candles: CANDLES });
    if (url.startsWith("/api/v1/market/tickers")) return jsonResponse(200, { items: [] });
    if (url.startsWith("/api/v1/market/symbols")) return jsonResponse(200, { items: [{ symbol: "ETHUSDT", base: "ETH", quote: "USDT", pricePrecision: 2 }] });
    if (url.startsWith("/api/v1/market/screener")) {
      const row = { symbol: "BTCUSDT", base: "BTC", quote: "USDT", pricePrecision: 2, lastPrice: 105, changePercent: 5, highPrice: 110, lowPrice: 90, quoteVolume: 1e9, trades: 5000, rangePercent: 22, rangePosition: 75 };
      return jsonResponse(200, { items: [row], total: 1, quotes: ["USDT"], updatedAt: "2026-12-01T11:00:00Z", stale: false });
    }
    if (url.startsWith("/api/v1/drawings")) return jsonResponse(200, { items: [] });
    if (url === "/api/v1/watchlists") return jsonResponse(200, { items: [{ id: "5e5e5e5e-5e5e-4e5e-8e5e-5e5e5e5e5e5e", name: "Krypto", symbols: ["BTCUSDT"] }] });
    if (url.startsWith("/api/v1/alerts/events")) return jsonResponse(200, { items: [], unseen: 0 });
    if (url === "/api/v1/alerts") return jsonResponse(200, { items: [ALERT] });
    if (url === "/api/v1/paper/account") return jsonResponse(200, SNAPSHOT);
    if (url.startsWith("/api/v1/paper/history")) return jsonResponse(200, { items: [] });
    if (url === "/api/v1/scripts") return jsonResponse(200, { items: [] });
    if (url === "/api/v1/push") {
      return jsonResponse(200, { enabled: true, publicKey: SERVER_KEY, subscriptions: [device("d1", { label: "Pixel" }), device("d22", { label: "iPad · Safari", service: "apple" })] });
    }
    if (url === "/api/v1/account/passkeys") {
      return jsonResponse(200, { items: [{ id: "p1", name: "Handy", createdAt: "2026-12-01T09:00:00Z", lastUsedAt: null }, { id: "p2", name: "", createdAt: "2026-12-01T09:00:00Z", lastUsedAt: null }] });
    }
    if (url === "/api/v1/account/recovery-codes") return jsonResponse(200, { unused: 2 });
    if (url === "/api/v1/account/sessions") {
      const session = { id: "s1", device: "chrome/windows", createdAt: "2026-12-01T09:00:00Z", lastSeenAt: "2026-12-01T09:00:00Z", verified: true, current: true };
      return jsonResponse(200, { items: [session, { ...session, id: "s2", device: "safari/ios", current: false, verified: false }, { ...session, id: "s3", current: false }] });
    }
    if (url.startsWith("/api/v1/admin/users")) {
      const admin = { id: ADMIN_ID, username: "admin", role: "admin", disabled: false, mustChangePassword: false, createdAt: "2026-12-01T09:00:00Z", lastLoginAt: null, passkeys: 1 };
      return jsonResponse(200, { items: [admin], total: 1, limit: 25, offset: 0 });
    }
    throw new Error(`Unexpected request to ${url}`);
  });
}

async function expectNoViolations() {
  expect(await accessibilityViolations()).toEqual([]);
}

describe("accessibility of the main screens", () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
    backend();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    window.localStorage.clear();
  });

  it("finds violations when there are some", async () => {
    renderWithIntl(
      <div>
        <button type="button">
          <svg aria-hidden="true" />
        </button>
        <input type="text" />
      </div>,
    );
    const violations = await accessibilityViolations();
    expect(violations.map((line) => line.split(":")[0])).toEqual(expect.arrayContaining(["button-name", "label"]));
  });

  it("sign-in form", async () => {
    renderWithIntl(<LoginForm />);
    await expectNoViolations();
  });

  it("header with navigation and account menu", async () => {
    renderWithIntl(
      <SessionProvider session={{ user: { id: ADMIN_ID, username: "admin", role: "admin", mustChangePassword: false }, csrfToken: "synthetic-csrf", secondFactor: "complete" }}>
        <AppHeader />
      </SessionProvider>,
    );
    await expectNoViolations();
  });

  it("user management", async () => {
    renderWithIntl(<UserManagement currentUserId={ADMIN_ID} />);
    await screen.findByText("admin");
    await expectNoViolations();
  });

  it("notifications", async () => {
    installPushBrowser({ subscription: fakeSubscription("https://fcm.googleapis.com/fcm/send/mine") });
    window.localStorage.setItem("chartwerk:push-device", JSON.stringify({ userId: ADMIN_ID, id: "d1", alerts: true, orders: true }));
    renderWithIntl(
      <SessionProvider session={{ user: { id: ADMIN_ID, username: "admin", role: "admin", mustChangePassword: false }, csrfToken: "synthetic-csrf", secondFactor: "complete" }}>
        <PushSettings />
      </SessionProvider>,
    );
    await screen.findByText("Push ist auf diesem Gerät eingeschaltet.", { exact: false });
    await expectNoViolations();
    uninstallPushBrowser();
  });

  it("second sign-in step", async () => {
    renderWithIntl(<SecondStep username="admin" secondFactor="verify" csrfToken="synthetic-csrf" />);
    await expectNoViolations();
    await userEvent.setup().click(screen.getByRole("button", { name: de.secondStep.useRecoveryCode }));
    await expectNoViolations();
  });

  it("security page", async () => {
    renderWithIntl(<SecuritySettings />);
    await screen.findByText("Handy");
    await screen.findByText("Noch 2 Codes übrig.");
    await screen.findByText("Safari auf iOS");
    await expectNoViolations();
  });

  it("screener", async () => {
    renderWithIntl(<Screener />);
    await screen.findByText("1–1 von 1");
    await expectNoViolations();
  });

  it("chart workspace with every panel", async () => {
    renderWithIntl(
      <AlertsProvider>
        <PaperProvider>
          <ScriptsProvider>
            <ChartWorkspace />
          </ScriptsProvider>
        </PaperProvider>
      </AlertsProvider>,
    );
    await screen.findByText("BTC/USDT");
    await expectNoViolations();

    const user = userEvent.setup();
    const panels: [string, string][] = [
      [de.chart.watchlist, de.watchlist.panel],
      [de.chart.alerts.replace("{count}", "0"), de.alerts.panel],
      [de.chart.trade, de.paper.panel],
    ];
    for (const [button, panel] of panels) {
      await user.click(screen.getByRole("button", { name: new RegExp(`^${button.split(",")[0]}`) }));
      await screen.findByRole("complementary", { name: panel });
      await expectNoViolations();
    }

    await user.click(screen.getByRole("button", { name: de.chart.strategy }));
    await screen.findByRole("region", { name: de.strategy.panel });
    await expectNoViolations();

    await user.click(screen.getByRole("button", { name: de.chart.scripts }));
    await waitFor(() => expect(screen.getByRole("region", { name: de.script.panel })).toBeInTheDocument());
    await expectNoViolations();
  });

  it("chart dialogs", async () => {
    renderWithIntl(<ChartWorkspace />);
    await screen.findByText("BTC/USDT");
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: de.chart.changeSymbol.replace("{symbol}", "BTCUSDT") }));
    await screen.findByRole("option", { name: /ETHUSDT/ });
    await expectNoViolations();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());

    await user.click(screen.getByRole("button", { name: de.chart.indicators }));
    await screen.findByRole("dialog");
    await expectNoViolations();
  });
});
