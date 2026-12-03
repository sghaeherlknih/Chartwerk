import { act, renderHook } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { PORTFOLIO_REFRESH_MS, usePortfolio } from "@/features/portfolio/use-portfolio";
import { errorResponse, jsonResponse, mockFetchWith } from "../../support/render";

// Synthetic purchase, not a real holding.
const ANSWER = {
  lots: [{ acquiredAt: "2024-05-10T08:30:00Z", sats: 50_000_000, costCents: 1_000_000, costUsdCents: null, estimated: false, taxFreeFrom: "2025-05-11" }],
  fetchedAt: "2026-12-03T09:00:00Z",
  stale: false,
};

/** Lets pending promises settle and moves the fake clock on. */
async function advance(ms: number): Promise<void> {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("usePortfolio", () => {
  it("asks nothing while the chart shows another pair", () => {
    const calls = mockFetchWith(() => jsonResponse(200, ANSWER));

    const { result } = renderHook(() => usePortfolio(false));

    expect(result.current).toEqual({ status: "off" });
    expect(calls).toHaveLength(0);
  });

  it("loads the purchases and reads them again every minute", async () => {
    vi.useFakeTimers();
    const calls = mockFetchWith(() => jsonResponse(200, ANSWER));

    const { result } = renderHook(() => usePortfolio(true));
    await advance(0);

    expect(result.current).toEqual({ status: "ready", ...ANSWER });
    await advance(PORTFOLIO_REFRESH_MS);
    expect(calls).toHaveLength(2);
  });

  it("keeps the purchases when a refresh fails", async () => {
    vi.useFakeTimers();
    let answers = 0;
    mockFetchWith(() => (answers++ === 0 ? jsonResponse(200, ANSWER) : errorResponse(503, "portfolio.unavailable")));

    const { result } = renderHook(() => usePortfolio(true));
    await advance(0);
    await advance(PORTFOLIO_REFRESH_MS);

    expect(result.current.status).toBe("ready");
  });

  it("reports a failure before the first answer", async () => {
    vi.useFakeTimers();
    mockFetchWith(() => errorResponse(503, "portfolio.unavailable"));

    const { result } = renderHook(() => usePortfolio(true));
    await advance(0);

    expect(result.current).toEqual({ status: "error" });
  });

  it("stops asking after a 404", async () => {
    vi.useFakeTimers();
    const calls = mockFetchWith(() => errorResponse(404, "request.not_found"));

    const { result } = renderHook(() => usePortfolio(true));
    await advance(0);
    await advance(3 * PORTFOLIO_REFRESH_MS);

    expect(result.current).toEqual({ status: "off" });
    expect(calls).toHaveLength(1);
  });
});
