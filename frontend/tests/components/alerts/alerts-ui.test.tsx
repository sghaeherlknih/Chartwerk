import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { AlertDialog } from "@/components/alerts/alert-dialog";
import { AlertToasts, TOAST_DURATION } from "@/components/alerts/alert-toasts";
import { AlertsPanel } from "@/components/alerts/alerts-panel";
import { AlertsProvider } from "@/features/alerts/alerts-provider";
import { formatAlertPrice } from "@/features/alerts/format";
import { FakeEventSource } from "../../support/event-source";
import { errorResponse, mockFetchWith, renderWithIntl } from "../../support/render";
import { ALERT, alertBackend, EVENT } from "../../support/alerts";

vi.mock("@/features/alerts/notify", () => ({
  playAlertTone: vi.fn(),
  showDesktopNotification: vi.fn(),
  desktopPermission: () => "default",
  requestDesktopPermission: async () => "granted",
}));

const alertStream = () => FakeEventSource.instances.find((source) => source.url === "/api/v1/alerts/stream")!;

describe("alerts UI", () => {
  beforeEach(() => {
    FakeEventSource.instances = [];
    vi.stubGlobal("EventSource", FakeEventSource);
    window.localStorage.clear();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it("formats prices of any precision", () => {
    expect(formatAlertPrice(106000, "de")).toBe("106.000,00");
    expect(formatAlertPrice(0.00001234, "de")).toBe("0,00001234");
  });

  it("shows a toast for a fired alert that closes after a while", async () => {
    alertBackend([ALERT]);
    renderWithIntl(
      <AlertsProvider>
        <AlertToasts />
      </AlertsProvider>,
    );
    await waitFor(() => expect(alertStream()).toBeDefined());
    vi.useFakeTimers();

    act(() => alertStream().emit("alert", { event: EVENT, alert: ALERT }));

    const toast = screen.getByRole("alert");
    expect(toast).toHaveTextContent("BTCUSDT kreuzt nach oben 106.000,00");
    expect(toast).toHaveTextContent("Kurs 106.012,50");
    expect(toast).toHaveTextContent("Ausbruch");
    act(() => vi.advanceTimersByTime(TOAST_DURATION));
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("creates an alert from the dialog with the given defaults", async () => {
    const calls = alertBackend([]);
    const onOpenChange = vi.fn();
    renderWithIntl(
      <AlertsProvider>
        <AlertDialog open onOpenChange={onOpenChange} defaults={{ symbol: "BTCUSDT", price: 61234.567, precision: 2 }} />
      </AlertsProvider>,
    );
    const user = userEvent.setup();

    expect(screen.getByRole("textbox", { name: de.alerts.price })).toHaveValue("61234.57");
    await user.selectOptions(screen.getByRole("combobox", { name: de.alerts.condition }), de.alerts.conditions.crossingDown);
    await user.type(screen.getByRole("textbox", { name: de.alerts.message }), "Unterstützung");
    await user.click(screen.getByRole("button", { name: de.alerts.create }));

    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));
    expect(calls.find((call) => call.method === "POST")?.body).toEqual({
      symbol: "BTCUSDT",
      condition: "crossingDown",
      price: 61234.57,
      frequency: "once",
      message: "Unterstützung",
    });
  });

  it("shows field errors from the backend", async () => {
    mockFetchWith((call) =>
      call.method === "POST" ? errorResponse(400, "request.validation_failed", [{ field: "symbol", code: "invalid_value" }]) : new Response(JSON.stringify({ items: [], unseen: 0 }), { status: 200, headers: { "Content-Type": "application/json" } }),
    );
    renderWithIntl(
      <AlertsProvider>
        <AlertDialog open onOpenChange={vi.fn()} defaults={{ symbol: "NOPE", price: 1 }} />
      </AlertsProvider>,
    );

    await userEvent.setup().click(screen.getByRole("button", { name: de.alerts.create }));

    expect(await screen.findByText(de.alerts.invalidSymbol)).toBeInTheDocument();
  });

  it("edits an existing alert without changing its symbol", async () => {
    const calls = alertBackend([ALERT]);
    renderWithIntl(
      <AlertsProvider>
        <AlertDialog open onOpenChange={vi.fn()} alert={ALERT} />
      </AlertsProvider>,
    );
    const user = userEvent.setup();

    expect(screen.getByRole("textbox", { name: de.alerts.symbol })).toHaveAttribute("readonly");
    await user.clear(screen.getByRole("textbox", { name: de.alerts.price }));
    await user.type(screen.getByRole("textbox", { name: de.alerts.price }), "107000,5");
    await user.click(screen.getByRole("button", { name: de.alerts.save }));

    await waitFor(() => expect(calls.some((call) => call.method === "PATCH")).toBe(true));
    expect(calls.find((call) => call.method === "PATCH")?.body).toEqual({ condition: "crossingUp", price: 107000.5, frequency: "once", message: "Ausbruch" });
  });

  it("lists alerts with actions, shows the log and marks it seen", async () => {
    const calls = alertBackend([ALERT], [EVENT], 1);
    const onEdit = vi.fn();
    renderWithIntl(
      <AlertsProvider>
        <AlertsPanel onClose={vi.fn()} onCreate={vi.fn()} onEdit={onEdit} />
      </AlertsProvider>,
    );
    const user = userEvent.setup();

    const list = await screen.findByRole("list", { name: de.alerts.listLabel });
    expect(within(list).getByText("Aktiv")).toBeInTheDocument();
    await user.click(within(list).getByRole("button", { name: /pausieren$/ }));
    await waitFor(() => expect(calls.some((call) => call.method === "PATCH")).toBe(true));
    await user.click(within(list).getByRole("button", { name: /bearbeiten$/ }));
    expect(onEdit).toHaveBeenCalledWith(expect.objectContaining({ id: ALERT.id }));

    expect(screen.getByRole("tab", { name: /Protokoll/ })).toHaveTextContent("1");
    await user.click(screen.getByRole("tab", { name: /Protokoll/ }));
    expect(screen.getByRole("list", { name: de.alerts.tabLog })).toHaveTextContent("106.012,50");
    await waitFor(() => expect(calls.some((call) => call.url === "/api/v1/alerts/events/seen")).toBe(true));
    expect(screen.getByRole("tab", { name: /Protokoll/ })).not.toHaveTextContent("1");
  });

  it("explains an empty list", async () => {
    alertBackend([]);
    const onCreate = vi.fn();
    renderWithIntl(
      <AlertsProvider>
        <AlertsPanel onClose={vi.fn()} onCreate={onCreate} onEdit={vi.fn()} />
      </AlertsProvider>,
    );

    expect(await screen.findByText(de.alerts.empty)).toBeInTheDocument();
  });
});
