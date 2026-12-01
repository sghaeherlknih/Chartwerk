// @vitest-environment node
/**
 * Contract test across the Next.js -> Go rewrite seam (testing.md).
 *
 * `contracts/routes.json` lists every backend route; the Go router test asserts the backend serves
 * exactly these. This test asserts the frontend's build-time rewrites forward each versioned route
 * to the backend unchanged and leave the operational routes to the frontend itself.
 */
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import nextConfig from "../../next.config";

type ContractRoute = { method: string; path: string };
type Rewrite = { source: string; destination: string };

const CONTRACT_URL = new URL("../../../contracts/routes.json", import.meta.url);
const BACKEND_URL = "http://localhost:3100";
const OPERATIONAL_PATHS = ["/healthz", "/readyz"];

const contract: ContractRoute[] = JSON.parse(readFileSync(CONTRACT_URL, "utf8"));

/** Returns the backend URL a rewrite sends `path` to, or undefined when no rewrite matches. */
function rewriteTarget(rewrites: Rewrite[], path: string): string | undefined {
  for (const rewrite of rewrites) {
    const prefix = rewrite.source.replace("/:path*", "");
    if (path === prefix || path.startsWith(`${prefix}/`)) {
      return rewrite.destination.replace("/:path*", "") + path.slice(prefix.length);
    }
  }
  return undefined;
}

describe("backend route contract", () => {
  it("lists only routes the platform rules allow", () => {
    for (const route of contract) {
      const isOperational = OPERATIONAL_PATHS.includes(route.path);
      const isVersioned = /^\/(api|auth)\/v\d+(\/|$)/.test(route.path);
      expect(isOperational || isVersioned, `${route.method} ${route.path}`).toBe(true);
    }
  });

  it("forwards every versioned route to the same path on the backend", async () => {
    const rewrites = (await nextConfig.rewrites?.()) as Rewrite[];
    for (const route of contract.filter((r) => !OPERATIONAL_PATHS.includes(r.path))) {
      expect(rewriteTarget(rewrites, route.path), route.path).toBe(`${BACKEND_URL}${route.path}`);
    }
  });

  it("keeps operational routes on the frontend", async () => {
    const rewrites = (await nextConfig.rewrites?.()) as Rewrite[];
    for (const path of OPERATIONAL_PATHS) {
      expect(rewriteTarget(rewrites, path), path).toBeUndefined();
    }
  });
});
