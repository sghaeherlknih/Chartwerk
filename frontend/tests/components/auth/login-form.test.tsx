import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import de from "../../../locales/de.json";
import { LoginForm } from "@/components/auth/login-form";
import { setCsrfToken } from "@/lib/api";
import { errorResponse, jsonResponse, mockFetch, renderWithIntl } from "../../support/render";

const router = vi.hoisted(() => ({ replace: vi.fn(), refresh: vi.fn() }));
vi.mock("next/navigation", () => ({ useRouter: () => router }));

async function fillAndSubmit(username: string, password: string) {
  const user = userEvent.setup();
  await user.type(screen.getByLabelText(de.login.username), username);
  await user.type(screen.getByLabelText(de.login.password), password);
  await user.click(screen.getByRole("button", { name: de.login.submit }));
}

describe("LoginForm", () => {
  beforeEach(() => {
    router.replace.mockReset();
    router.refresh.mockReset();
  });

  afterEach(() => {
    setCsrfToken(null);
    vi.unstubAllGlobals();
  });

  it("labels its fields for assistive technology and password managers", () => {
    renderWithIntl(<LoginForm />);

    expect(screen.getByLabelText(de.login.username)).toHaveAttribute("autocomplete", "username");
    expect(screen.getByLabelText(de.login.password)).toHaveAttribute("type", "password");
    expect(screen.getByLabelText(de.login.password)).toHaveAttribute("autocomplete", "current-password");
  });

  it("checks the password and continues with the passkey step", async () => {
    const calls = mockFetch(
      jsonResponse(200, {
        user: { id: "1", username: "alice", role: "user", mustChangePassword: false },
        csrfToken: "c",
        secondFactor: "verify",
      }),
    );
    renderWithIntl(<LoginForm />);

    await fillAndSubmit("alice", "a long password");

    await waitFor(() => expect(router.replace).toHaveBeenCalledWith("/passkey"));
    expect(calls[0]).toMatchObject({ url: "/auth/v1/login", method: "POST", body: { username: "alice", password: "a long password" } });
    expect(router.refresh).toHaveBeenCalled();
  });

  it("sends users with a start password to the passkey step first", async () => {
    mockFetch(
      jsonResponse(200, {
        user: { id: "1", username: "bob", role: "user", mustChangePassword: true },
        csrfToken: "c",
        secondFactor: "enroll",
      }),
    );
    renderWithIntl(<LoginForm />);

    await fillAndSubmit("bob", "start password");

    await waitFor(() => expect(router.replace).toHaveBeenCalledWith("/passkey"));
  });

  it("shows the translated error for wrong credentials and stays on the page", async () => {
    mockFetch(errorResponse(401, "auth.invalid_credentials"));
    renderWithIntl(<LoginForm />);

    await fillAndSubmit("alice", "wrong password");

    expect(await screen.findByRole("alert")).toHaveTextContent(de.errors.auth.invalid_credentials);
    expect(router.replace).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: de.login.submit })).toBeEnabled();
  });

  it("explains rate limiting", async () => {
    mockFetch(errorResponse(429, "request.rate_limited"));
    renderWithIntl(<LoginForm />);

    await fillAndSubmit("alice", "wrong password");

    expect(await screen.findByRole("alert")).toHaveTextContent(de.errors.request.rate_limited);
  });

  it("marks invalid fields from the backend", async () => {
    mockFetch(errorResponse(400, "request.validation_failed", [{ field: "password", code: "required" }]));
    renderWithIntl(<LoginForm />);

    await fillAndSubmit("alice", "x");

    await waitFor(() => expect(screen.getByLabelText(de.login.password)).toHaveAttribute("aria-invalid", "true"));
    expect(screen.getByText(de.fieldErrors.required)).toBeInTheDocument();
  });
});
