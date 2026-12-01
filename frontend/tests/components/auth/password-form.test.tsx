import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { PasswordForm } from "@/components/auth/password-form";
import { setCsrfToken } from "@/lib/api";
import { errorResponse, jsonResponse, mockFetch, renderWithIntl } from "../../support/render";

const router = vi.hoisted(() => ({ replace: vi.fn(), refresh: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => router }));

async function submit(current: string, next: string, confirm: string) {
  const user = userEvent.setup();
  await user.type(screen.getByLabelText(de.password.current), current);
  await user.type(screen.getByLabelText(de.password.new), next);
  await user.type(screen.getByLabelText(de.password.confirm), confirm);
  await user.click(screen.getByRole("button", { name: de.password.submit }));
}

describe("PasswordForm", () => {
  afterEach(() => {
    setCsrfToken(null);
    vi.unstubAllGlobals();
    router.replace.mockReset();
  });

  it("sends the change with the session's CSRF token", async () => {
    const calls = mockFetch(
      jsonResponse(200, { user: { id: "1", username: "a", role: "user", mustChangePassword: false }, csrfToken: "rotated" }),
    );
    renderWithIntl(<PasswordForm csrfToken="session-csrf" />);

    await submit("start password", "my own password", "my own password");

    await waitFor(() => expect(router.replace).toHaveBeenCalledWith("/"));
    expect(calls[0]).toMatchObject({
      url: "/auth/v1/password",
      body: { currentPassword: "start password", newPassword: "my own password" },
    });
    expect(calls[0].headers["X-CSRF-Token"]).toBe("session-csrf");
  });

  it("rejects a mismatched confirmation locally", async () => {
    const calls = mockFetch();
    renderWithIntl(<PasswordForm csrfToken="c" />);

    await submit("start password", "my own password", "typo password");

    expect(await screen.findByText(de.fieldErrors.mismatch)).toBeInTheDocument();
    expect(calls).toHaveLength(0);
  });

  it("explains why the backend refused", async () => {
    mockFetch(
      errorResponse(400, "auth.wrong_current_password"),
      errorResponse(400, "request.validation_failed", [{ field: "newPassword", code: "same_as_current" }]),
    );
    renderWithIntl(<PasswordForm csrfToken="c" />);

    await submit("wrong", "my own password", "my own password");
    expect(await screen.findByRole("alert")).toHaveTextContent(de.errors.auth.wrong_current_password);

    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: de.password.submit }));
    expect(await screen.findByText(de.fieldErrors.same_as_current)).toBeInTheDocument();
  });
});
