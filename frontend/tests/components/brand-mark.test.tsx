import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { BrandMark } from "@/components/brand-mark";
import { BRAND } from "../../brand.config";

describe("BrandMark", () => {
  it("shows the configured product name", () => {
    render(<BrandMark />);

    expect(screen.getByText(BRAND.name)).toBeVisible();
  });

  it("hides the decorative mark from assistive technology", () => {
    render(<BrandMark />);

    expect(screen.getByText(BRAND.mark)).toHaveAttribute("aria-hidden", "true");
  });
});

describe("BrandMark, compact", () => {
  it("keeps the product name for screen readers", () => {
    render(<BrandMark compact />);

    expect(screen.getByText(BRAND.name)).toHaveClass("sr-only");
  });
});
