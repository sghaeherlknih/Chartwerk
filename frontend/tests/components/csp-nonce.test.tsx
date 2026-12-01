import { render } from "@testing-library/react";
import { getNonce, setNonce } from "get-nonce";
import { afterEach, describe, expect, it } from "vitest";
import { CspNonce } from "@/components/csp-nonce";

describe("CspNonce", () => {
  afterEach(() => {
    setNonce("");
  });

  it("hands the nonce to get-nonce for runtime style elements", () => {
    render(<CspNonce nonce="synthetic-nonce" />);

    expect(getNonce()).toBe("synthetic-nonce");
  });

  it("leaves get-nonce untouched without a nonce", () => {
    render(<CspNonce nonce={undefined} />);

    expect(getNonce()).toBeFalsy();
  });

  it("renders nothing", () => {
    const { container } = render(<CspNonce nonce="synthetic-nonce" />);

    expect(container).toBeEmptyDOMElement();
  });
});
