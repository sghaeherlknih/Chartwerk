import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { FormField } from "@/components/form-field";

describe("FormField", () => {
  it("associates label, hint and error with the input", () => {
    render(<FormField id="username" label="Benutzername" hint="3 bis 32 Zeichen" error="Zu kurz." />);

    const input = screen.getByLabelText("Benutzername");
    expect(input).toHaveAttribute("name", "username");
    expect(input).toHaveAttribute("aria-invalid", "true");
    expect(input).toHaveAccessibleDescription("Zu kurz. 3 bis 32 Zeichen");
  });

  it("is not marked invalid without an error", () => {
    render(<FormField id="password" label="Passwort" type="password" />);

    const input = screen.getByLabelText("Passwort");
    expect(input).not.toHaveAttribute("aria-invalid");
    expect(input).not.toHaveAttribute("aria-describedby");
  });
});
