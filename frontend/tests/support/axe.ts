/**
 * Accessibility check with axe-core against the WCAG 2.2 A and AA rules.
 *
 * jsdom has no layout, so rules that need rendering (colour contrast, target size) cannot run
 * here; contrast is covered by the fixed theme colours (README, "Barrierefreiheit").
 */
import axe from "axe-core";
import { vi } from "vitest";

const WCAG_TAGS = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22a", "wcag22aa"];

/** Returns one line per violation (rule id and the offending elements); empty when clean. */
export async function accessibilityViolations(root: Element = document.body): Promise<string[]> {
  // axe probes a canvas for icon fonts; jsdom has none and would log an error for every call.
  const canvas = vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(null);
  const results = await axe.run(root, {
    runOnly: { type: "tag", values: WCAG_TAGS },
    rules: { "color-contrast": { enabled: false }, "target-size": { enabled: false } },
    resultTypes: ["violations"],
  });
  canvas.mockRestore();
  return results.violations.map((violation) => `${violation.id}: ${violation.nodes.map((node) => node.target.join(" ")).join(", ")}`);
}
