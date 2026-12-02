import { describe, expect, it } from "vitest";
import { deviceLabel } from "@/lib/device-label";

describe("deviceLabel", () => {
  it("splits the backend label into browser and system", () => {
    expect(deviceLabel("chrome/windows")).toEqual({ browser: "chrome", system: "windows" });
    expect(deviceLabel("safari/ios")).toEqual({ browser: "safari", system: "ios" });
  });

  it("treats unknown or malformed parts as other", () => {
    expect(deviceLabel("opera/haiku")).toEqual({ browser: "other", system: "other" });
    expect(deviceLabel("")).toEqual({ browser: "other", system: "other" });
    expect(deviceLabel("constructor/__proto__")).toEqual({ browser: "other", system: "other" });
  });
});
