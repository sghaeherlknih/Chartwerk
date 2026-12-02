/**
 * Splits the backend's coarse device label ("chrome/windows") into translation keys. Unknown
 * parts become "other", so a newer backend never shows a missing translation.
 */
const BROWSERS = ["chrome", "edge", "firefox", "safari"] as const;
const SYSTEMS = ["windows", "macos", "linux", "android", "ios"] as const;

export type DeviceLabel = {
  browser: (typeof BROWSERS)[number] | "other";
  system: (typeof SYSTEMS)[number] | "other";
};

export function deviceLabel(device: string): DeviceLabel {
  const [browser = "", system = ""] = device.split("/");
  return {
    browser: (BROWSERS as readonly string[]).includes(browser) ? (browser as DeviceLabel["browser"]) : "other",
    system: (SYSTEMS as readonly string[]).includes(system) ? (system as DeviceLabel["system"]) : "other",
  };
}
