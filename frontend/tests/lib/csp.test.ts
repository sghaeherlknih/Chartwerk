import { describe, expect, it } from "vitest";
import { buildContentSecurityPolicy, createNonce } from "@/lib/csp";

function directives(policy: string): Record<string, string> {
  return Object.fromEntries(
    policy.split("; ").map((directive) => {
      const [name, ...sources] = directive.split(" ");
      return [name, sources.join(" ")];
    }),
  );
}

describe("createNonce", () => {
  it("creates a fresh base64 value every time", () => {
    const first = createNonce();

    expect(first).toMatch(/^[A-Za-z0-9+/=]{24,}$/);
    expect(createNonce()).not.toBe(first);
  });
});

describe("buildContentSecurityPolicy", () => {
  it("allows scripts only from this origin or with the nonce in production", () => {
    const policy = directives(buildContentSecurityPolicy("abc123", false));

    expect(policy["script-src"]).toBe("'self' 'nonce-abc123' 'strict-dynamic'");
    expect(policy["script-src"]).not.toContain("unsafe-inline");
    expect(policy["script-src"]).not.toContain("unsafe-eval");
    expect(policy["style-src-elem"]).toBe("'self' 'nonce-abc123'");
  });

  it("locks down framing, plugins, forms and network targets", () => {
    const policy = directives(buildContentSecurityPolicy("abc123", false));

    expect(policy["frame-ancestors"]).toBe("'none'");
    expect(policy["object-src"]).toBe("'none'");
    expect(policy["form-action"]).toBe("'self'");
    expect(policy["base-uri"]).toBe("'self'");
    expect(policy["connect-src"]).toBe("'self'");
    expect(policy["default-src"]).toBe("'self'");
  });

  it("relaxes scripts and styles in development only", () => {
    const policy = directives(buildContentSecurityPolicy("abc123", true));

    expect(policy["script-src"]).toContain("'unsafe-eval'");
    expect(policy["style-src-elem"]).toBe("'self' 'unsafe-inline'");
  });
});
