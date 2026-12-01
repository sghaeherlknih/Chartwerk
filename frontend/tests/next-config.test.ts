// @vitest-environment node
import { afterEach, describe, expect, it, vi } from "vitest";
import nextConfig from "../next.config";

type Rewrite = { source: string; destination: string };
type HeaderRule = { source: string; headers: { key: string; value: string }[] };

async function rewritesFor(apiInternalUrl: string | undefined): Promise<Rewrite[]> {
  vi.stubEnv("API_INTERNAL_URL", apiInternalUrl as string);
  const rewrites = await nextConfig.rewrites?.();
  if (!Array.isArray(rewrites)) {
    throw new Error("rewrites must return a flat array");
  }
  return rewrites as Rewrite[];
}

describe("next.config", () => {
  afterEach(() => {
    vi.unstubAllEnvs();
  });

  it("builds a standalone server for the container image", () => {
    expect(nextConfig.output).toBe("standalone");
  });

  it("does not advertise the framework", () => {
    expect(nextConfig.poweredByHeader).toBe(false);
  });

  it("proxies /api and /auth to the configured internal backend", async () => {
    expect(await rewritesFor("http://chartwerk-backend:3100")).toEqual([
      { source: "/api/:path*", destination: "http://chartwerk-backend:3100/api/:path*" },
      { source: "/auth/:path*", destination: "http://chartwerk-backend:3100/auth/:path*" },
    ]);
  });

  it("tolerates a trailing slash in the configured URL", async () => {
    const rewrites = await rewritesFor("http://chartwerk-backend:3100/");
    expect(rewrites[0].destination).toBe("http://chartwerk-backend:3100/api/:path*");
  });

  it("uses the local backend when no internal URL is configured", async () => {
    const rewrites = await rewritesFor("");
    expect(rewrites.map((rewrite) => rewrite.destination)).toEqual([
      "http://localhost:3100/api/:path*",
      "http://localhost:3100/auth/:path*",
    ]);
  });

  it("sends the security headers on every route", async () => {
    const rules = (await nextConfig.headers?.()) as HeaderRule[];
    expect(rules).toHaveLength(1);
    expect(rules[0].source).toBe("/:path*");
    const headers = Object.fromEntries(rules[0].headers.map((header) => [header.key, header.value]));
    expect(headers).toMatchObject({
      "X-Content-Type-Options": "nosniff",
      "X-Frame-Options": "DENY",
      "Referrer-Policy": "same-origin",
    });
    expect(headers["Permissions-Policy"]).toContain("camera=()");
  });
});
