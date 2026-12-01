// @vitest-environment node
import { NextRequest } from "next/server";
import { describe, expect, it } from "vitest";
import { proxy } from "@/proxy";

function requestFor(path: string, withSession: boolean): NextRequest {
  const headers = new Headers();
  if (withSession) {
    headers.set("cookie", "__Host-session=synthetic-token");
  }
  return new NextRequest(new URL(path, "https://charts.example.test"), { headers });
}

describe("proxy", () => {
  it("sends visitors without a session to the sign-in page", () => {
    for (const path of ["/", "/admin/users", "/password"]) {
      const response = proxy(requestFor(path, false));

      expect(response.status).toBe(307);
      expect(response.headers.get("location")).toBe("https://charts.example.test/login");
    }
  });

  it("lets everybody reach the sign-in and setup pages", () => {
    for (const path of ["/login", "/setup"]) {
      const response = proxy(requestFor(path, false));

      expect(response.headers.get("location")).toBeNull();
      expect(response.headers.get("content-security-policy")).toContain("script-src");
    }
  });

  it("adds a policy with a fresh nonce to every page", () => {
    const first = proxy(requestFor("/", true)).headers.get("content-security-policy") ?? "";
    const second = proxy(requestFor("/", true)).headers.get("content-security-policy") ?? "";

    const nonce = /'nonce-([^']+)'/.exec(first)?.[1];
    expect(nonce).toBeTruthy();
    expect(second).not.toContain(`'nonce-${nonce}'`);
    expect(first).toContain("frame-ancestors 'none'");
  });
});
