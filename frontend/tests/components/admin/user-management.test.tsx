import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { UserManagement } from "@/components/admin/user-management";
import type { ManagedUser, UserPage } from "@/lib/api-types";
import { errorResponse, jsonResponse, mockFetch, renderWithIntl } from "../../support/render";

const ADMIN_ID = "11111111-1111-4111-8111-111111111111";
const COLLEAGUE_ID = "22222222-2222-4222-8222-222222222222";

function user(overrides: Partial<ManagedUser>): ManagedUser {
  return {
    id: COLLEAGUE_ID,
    username: "colleague",
    role: "user",
    disabled: false,
    mustChangePassword: false,
    createdAt: "2026-12-01T09:00:00Z",
    lastLoginAt: null,
    passkeys: 1,
    ...overrides,
  };
}

function pageOf(items: ManagedUser[]): UserPage {
  return { items, total: items.length, limit: 25, offset: 0 };
}

const admin = user({ id: ADMIN_ID, username: "admin", role: "admin", lastLoginAt: "2026-12-01T10:30:00Z" });

describe("UserManagement", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("lists accounts with role, status and last sign-in", async () => {
    mockFetch(jsonResponse(200, pageOf([admin, user({ mustChangePassword: true, disabled: true })])));
    renderWithIntl(<UserManagement currentUserId={ADMIN_ID} />);

    const colleagueRow = (await screen.findByText("colleague")).closest("tr") as HTMLElement;
    expect(within(colleagueRow).getByText(de.users.statusDisabled)).toBeInTheDocument();
    expect(within(colleagueRow).getByText(de.users.statusMustChange)).toBeInTheDocument();
    expect(within(colleagueRow).getByText(de.users.never)).toBeInTheDocument();

    expect(within(colleagueRow).getByText("1 Passkey")).toBeInTheDocument();

    const adminRow = screen.getByText("admin").closest("tr") as HTMLElement;
    expect(within(adminRow).getByText(de.users.you)).toBeInTheDocument();
    expect(within(adminRow).queryByRole("button")).not.toBeInTheDocument();
    expect(within(adminRow).getByText(/01\.12\.2026/)).toBeInTheDocument();
  });

  it("offers a retry when the list cannot be loaded", async () => {
    vi.spyOn(console, "warn").mockImplementation(() => {});
    mockFetch(errorResponse(500, "internal.error"), jsonResponse(200, pageOf([admin])));
    renderWithIntl(<UserManagement currentUserId={ADMIN_ID} />);

    await userEvent.setup().click(await screen.findByRole("button", { name: de.users.retry }));

    expect(await screen.findByText("admin")).toBeInTheDocument();
  });

  it("creates an account with a generated start password", async () => {
    const created = user({ username: "newbie", mustChangePassword: true });
    const calls = mockFetch(
      jsonResponse(200, pageOf([admin])),
      jsonResponse(201, created),
      jsonResponse(200, pageOf([admin, created])),
    );
    renderWithIntl(<UserManagement currentUserId={ADMIN_ID} />);
    const actor = userEvent.setup();
    await screen.findByText("admin");

    await actor.click(screen.getByRole("button", { name: de.users.create }));
    const dialog = await screen.findByRole("dialog");
    await actor.type(within(dialog).getByLabelText(de.users.fieldUsername), "newbie");
    const generated = (within(dialog).getByLabelText(de.users.fieldPassword) as HTMLInputElement).value;
    await actor.click(within(dialog).getByRole("button", { name: de.users.createSubmit }));

    expect(await screen.findByRole("status")).toHaveTextContent("newbie wurde angelegt.");
    expect(generated).toHaveLength(16);
    expect(calls[1]).toMatchObject({
      url: "/api/v1/admin/users",
      method: "POST",
      body: { username: "newbie", password: generated, role: "user" },
    });
    expect(await screen.findByText("newbie")).toBeInTheDocument();
  });

  it("keeps the dialog open and explains a taken username", async () => {
    mockFetch(jsonResponse(200, pageOf([admin])), errorResponse(409, "users.username_taken"));
    renderWithIntl(<UserManagement currentUserId={ADMIN_ID} />);
    const actor = userEvent.setup();
    await screen.findByText("admin");

    await actor.click(screen.getByRole("button", { name: de.users.create }));
    const dialog = await screen.findByRole("dialog");
    await actor.type(within(dialog).getByLabelText(de.users.fieldUsername), "admin");
    await actor.click(within(dialog).getByRole("button", { name: de.users.createSubmit }));

    expect(await within(dialog).findByRole("alert")).toHaveTextContent(de.errors.users.username_taken);
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("disables an account through the row menu", async () => {
    const colleague = user({});
    const calls = mockFetch(
      jsonResponse(200, pageOf([admin, colleague])),
      jsonResponse(200, { ...colleague, disabled: true }),
      jsonResponse(200, pageOf([admin, { ...colleague, disabled: true }])),
    );
    renderWithIntl(<UserManagement currentUserId={ADMIN_ID} />);
    const actor = userEvent.setup();

    await actor.click(await screen.findByRole("button", { name: "Aktionen für colleague" }));
    await actor.click(await screen.findByRole("menuitem", { name: de.users.disable }));

    await waitFor(() => expect(calls[1]).toMatchObject({ method: "PATCH", body: { disabled: true } }));
    expect(calls[1].url).toBe(`/api/v1/admin/users/${COLLEAGUE_ID}`);
    expect(await screen.findByText(de.users.statusDisabled)).toBeInTheDocument();
  });

  it("asks for confirmation before deleting", async () => {
    const colleague = user({});
    const calls = mockFetch(
      jsonResponse(200, pageOf([admin, colleague])),
      new Response(null, { status: 204 }),
      jsonResponse(200, pageOf([admin])),
    );
    renderWithIntl(<UserManagement currentUserId={ADMIN_ID} />);
    const actor = userEvent.setup();

    await actor.click(await screen.findByRole("button", { name: "Aktionen für colleague" }));
    await actor.click(await screen.findByRole("menuitem", { name: de.users.delete }));
    const dialog = await screen.findByRole("dialog");
    expect(calls).toHaveLength(1);
    await actor.click(within(dialog).getByRole("button", { name: de.users.deleteSubmit }));

    expect(await screen.findByRole("status")).toHaveTextContent("colleague wurde gelöscht.");
    expect(calls[1]).toMatchObject({ method: "DELETE", url: `/api/v1/admin/users/${COLLEAGUE_ID}` });
  });

  it("resets the passkeys of another account after confirmation", async () => {
    const calls = mockFetch(
      jsonResponse(200, pageOf([admin, user({ passkeys: 2 })])),
      new Response(null, { status: 204 }),
      jsonResponse(200, pageOf([admin, user({ passkeys: 0 })])),
    );
    renderWithIntl(<UserManagement currentUserId={ADMIN_ID} />);
    const actor = userEvent.setup();

    await actor.click(await screen.findByRole("button", { name: "Aktionen für colleague" }));
    await actor.click(await screen.findByRole("menuitem", { name: de.users.resetPasskeys }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText(/Beim nächsten Login richtet colleague einen neuen Passkey ein/)).toBeInTheDocument();
    await actor.click(within(dialog).getByRole("button", { name: de.users.resetPasskeysSubmit }));

    expect(await screen.findByRole("status")).toHaveTextContent("Die Passkeys von colleague wurden zurückgesetzt.");
    expect(calls[1]).toMatchObject({ method: "DELETE", url: `/api/v1/admin/users/${COLLEAGUE_ID}/passkeys` });
    expect(await screen.findByText(de.users.statusNoPasskey)).toBeInTheDocument();
  });

  it("does not offer a passkey reset for accounts without passkeys", async () => {
    mockFetch(jsonResponse(200, pageOf([admin, user({ passkeys: 0 })])));
    renderWithIntl(<UserManagement currentUserId={ADMIN_ID} />);
    const actor = userEvent.setup();

    await actor.click(await screen.findByRole("button", { name: "Aktionen für colleague" }));

    expect(await screen.findByRole("menuitem", { name: de.users.resetPasskeys })).toHaveAttribute("aria-disabled", "true");
  });

  it("shows why a change was refused", async () => {
    mockFetch(jsonResponse(200, pageOf([admin, user({ role: "admin" })])), errorResponse(409, "users.last_administrator"));
    renderWithIntl(<UserManagement currentUserId={ADMIN_ID} />);
    const actor = userEvent.setup();

    await actor.click(await screen.findByRole("button", { name: "Aktionen für colleague" }));
    await actor.click(await screen.findByRole("menuitem", { name: de.users.makeUser }));

    expect(await screen.findByRole("alert")).toHaveTextContent(de.errors.users.last_administrator);
  });
});
