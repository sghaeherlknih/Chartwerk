// @vitest-environment node
import { describe, expect, it } from "vitest";
import { GET } from "@/app/sw.js/route";
import { config } from "@/proxy";

describe("GET /sw.js", () => {
  it("serves the worker as JavaScript that is never cached stale", async () => {
    const response = await GET(new Request("https://charts.example.test/sw.js?locale=en"));

    expect(response.status).toBe(200);
    expect(response.headers.get("content-type")).toBe("text/javascript; charset=utf-8");
    expect(response.headers.get("cache-control")).toBe("no-cache");
    const source = await response.text();
    expect(source).toContain('"Test message: push works on this device."');
    expect(source).toContain('"en"');
  });

  it("falls back to German for unknown languages", async () => {
    const source = await (await GET(new Request("https://charts.example.test/sw.js?locale=<script>"))).text();

    expect(source).toContain('"Testnachricht: Push funktioniert auf diesem Gerät."');
    expect(source).not.toContain("<script>");
  });

  it("is reachable without a session", () => {
    // Browsers re-fetch the worker on their own schedule; a redirect would break updates.
    expect(new RegExp(`^${config.matcher[0].source}$`).test("/sw.js")).toBe(false);
    expect(new RegExp(`^${config.matcher[0].source}$`).test("/notifications")).toBe(true);
  });
});
