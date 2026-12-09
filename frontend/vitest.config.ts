import { fileURLToPath } from "node:url";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      "@": fileURLToPath(new URL("./src", import.meta.url)),
    },
  },
  test: {
    environment: "jsdom",
    // One jsdom per worker instead of one per test file (files stay isolated from each other):
    // the suite runs in about a third of the time.
    pool: "vmThreads",
    // A worker per logical CPU starves the jsdom tests on hybrid CPUs (20 threads: 37 s and tests
    // past their 5 s timeout); half of them runs the suite in about 19 s.
    maxWorkers: "50%",
    include: ["tests/**/*.test.{ts,tsx}"],
    setupFiles: ["./tests/setup.ts"],
    restoreMocks: true,
  },
});
