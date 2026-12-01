// @vitest-environment node
import { existsSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import manifest from "@/app/manifest";
import { config } from "@/proxy";

const PUBLIC_DIR = join(__dirname, "..", "..", "public");

/** The proxy's matcher as a regular expression (the source is plain regex syntax). */
function proxyMatches(path: string): boolean {
  return new RegExp(`^${config.matcher[0].source}$`).test(path);
}

function pngSize(file: string): [number, number] {
  const data = readFileSync(join(PUBLIC_DIR, file));
  expect(data.subarray(1, 4).toString("ascii")).toBe("PNG");
  return [data.readUInt32BE(16), data.readUInt32BE(20)];
}

describe("web app manifest", () => {
  it("describes an installable app", () => {
    const app = manifest();

    expect(app).toMatchObject({ name: "Chartwerk", start_url: "/", scope: "/", display: "standalone" });
    expect(app.icons?.some((icon) => icon.purpose === "maskable")).toBe(true);
    expect(app.icons?.some((icon) => icon.sizes === "192x192")).toBe(true);
    expect(app.icons?.some((icon) => icon.sizes === "512x512")).toBe(true);
  });

  it("points at icon files of the stated size", () => {
    for (const icon of manifest().icons ?? []) {
      const file = icon.src.replace(/^\//, "");
      expect(existsSync(join(PUBLIC_DIR, file)), file).toBe(true);
      if (icon.type === "image/png") {
        const [width, height] = pngSize(file);
        expect(`${width}x${height}`).toBe(icon.sizes);
      }
    }
    expect(pngSize("apple-touch-icon.png")).toEqual([180, 180]);
  });

  it("is reachable without a session, like its icons", () => {
    // Browsers fetch the manifest and icons without cookies; a redirect to the sign-in page would
    // make the app impossible to install.
    for (const path of ["/manifest.webmanifest", "/icon.svg", "/icon-192.png", "/icon-512.png", "/icon-maskable-512.png", "/apple-touch-icon.png"]) {
      expect(proxyMatches(path), path).toBe(false);
    }
    for (const path of ["/", "/screener", "/admin/users", "/login"]) {
      expect(proxyMatches(path), path).toBe(true);
    }
  });
});
