import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { SetupForm } from "@/components/auth/setup-form";
import { setCsrfToken } from "@/lib/api";
import { errorResponse, jsonResponse, mockFetch, renderWithIntl } from "../../support/render";

const router = vi.hoisted(() => ({ replace: vi.fn(), refresh: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => router }));

async function fill(values: { code: string; username: string; password: string; confirm: string }) {
  const user = userEvent.setup();
  await user.type(screen.getByLabelText(de.setup.code), values.code);
  await user.type(screen.getByLabelText(de.setup.username), values.username);
  await user.type(screen.getByLabelText(de.setup.password), values.password);
  await user.type(screen.getByLabelText(de.setup.passwordConfirm), values.confirm);
  await user.click(screen.getByRole("button", { name: de.setup.submit }));
}

describe("SetupForm", () => {
  afterEach(() => {
    setCsrfToken(null);
    vi.unstubAllGlobals();
    router.replace.mockReset();
  });

  it("checks the password confirmation before calling the backend", async () => {
    const calls = mockFetch();
    renderWithIntl(<SetupForm />);

    await fill({ code: "synthetic-code", username: "admin", password: "a long password", confirm: "a different one" });

    expect(await screen.findByText(de.fieldErrors.mismatch)).toBeInTheDocument();
    expect(calls).toHaveLength(0);
  });

  it("creates the administrator and continues with the passkey enrollment", async () => {
    const calls = mockFetch(
      jsonResponse(201, {
        user: { id: "1", username: "admin", role: "admin", mustChangePassword: false },
        csrfToken: "c",
        secondFactor: "enroll",
      }),
    );
    renderWithIntl(<SetupForm />);

    await fill({ code: "synthetic-code", username: "admin", password: "a long password", confirm: "a long password" });

    await waitFor(() => expect(router.replace).toHaveBeenCalledWith("/passkey"));
    expect(calls[0]).toMatchObject({
      url: "/auth/v1/setup",
      body: { code: "synthetic-code", username: "admin", password: "a long password" },
    });
  });

  it("shows a wrong setup code", async () => {
    mockFetch(errorResponse(403, "auth.setup_code_invalid"));
    renderWithIntl(<SetupForm />);

    await fill({ code: "wrong", username: "admin", password: "a long password", confirm: "a long password" });

    expect(await screen.findByRole("alert")).toHaveTextContent(de.errors.auth.setup_code_invalid);
  });
});
