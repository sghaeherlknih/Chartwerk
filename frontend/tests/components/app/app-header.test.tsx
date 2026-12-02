import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { AppHeader } from "@/components/app/app-header";
import { SessionProvider } from "@/components/session-provider";
import type { SessionResponse } from "@/lib/api-types";
import { mockFetch, renderWithIntl } from "../../support/render";

const router = vi.hoisted(() => ({ replace: vi.fn(), refresh: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => router, usePathname: () => "/" }));

function session(role: "admin" | "user"): SessionResponse {
  return { user: { id: "1", username: "alice", role, mustChangePassword: false }, csrfToken: "synthetic-csrf", secondFactor: "complete" };
}

function renderHeader(role: "admin" | "user") {
  return renderWithIntl(
    <SessionProvider session={session(role)}>
      <AppHeader />
    </SessionProvider>,
  );
}

describe("AppHeader", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    router.replace.mockReset();
  });

  it("shows the user management link to administrators only", () => {
    const { unmount } = renderHeader("admin");
    expect(screen.getByRole("link", { name: de.nav.users })).toHaveAttribute("href", "/admin/users");
    unmount();

    renderHeader("user");
    expect(screen.queryByRole("link", { name: de.nav.users })).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: de.nav.screener })).toHaveAttribute("href", "/screener");
  });

  it("marks the current page in the navigation", () => {
    renderHeader("user");

    expect(screen.getByRole("link", { name: de.nav.chart })).toHaveAttribute("aria-current", "page");
  });

  it("signs out with the CSRF token and returns to the sign-in page", async () => {
    const calls = mockFetch(new Response(null, { status: 204 }));
    renderHeader("user");
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: "Kontomenü von alice" }));
    await user.click(await screen.findByRole("menuitem", { name: de.nav.logout }));

    await waitFor(() => expect(router.replace).toHaveBeenCalledWith("/login"));
    expect(calls[0]).toMatchObject({ url: "/auth/v1/logout", method: "POST" });
    expect(calls[0].headers["X-CSRF-Token"]).toBe("synthetic-csrf");
  });
});
