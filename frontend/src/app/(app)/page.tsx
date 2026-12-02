/**
 * Chart workspace, the app's start page. `?symbol=` (used by push notifications) opens a symbol.
 */
import { ChartWorkspace } from "@/components/chart/chart-workspace";
import { SymbolLink } from "@/features/chart/symbol-link";

export default function WorkspacePage() {
  return (
    <>
      <SymbolLink />
      <ChartWorkspace />
    </>
  );
}
