"use client";

/**
 * Opens the symbol named in the address (/?symbol=BTCUSDT) in the active chart pane, then removes
 * the parameter. Push notifications link here, so a tap on an alert shows its chart. The symbol is
 * set once the settings saved on the server are in; they would replace it otherwise.
 */
import { useRouter } from "next/navigation";
import { useEffect } from "react";
import { panePatch, useChartPreferences } from "@/features/chart/preferences";
import { afterServerSettings } from "@/features/chart/preferences-sync";
import { ROUTES } from "@/lib/constants";

/** Symbols as the exchange spells them (BTCUSDT, F, BRK.B); anything else in the address is ignored. */
const SYMBOL_PATTERN = /^(?:[A-Z0-9]{1,20}|[A-Z0-9]{1,15}\.[A-Z0-9]{1,4})$/;

export function SymbolLink() {
  const router = useRouter();
  const [, updatePreferences] = useChartPreferences();

  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    if (!params.has("symbol")) {
      return;
    }
    const symbol = (params.get("symbol") ?? "").toUpperCase();
    if (SYMBOL_PATTERN.test(symbol)) {
      afterServerSettings(() => updatePreferences((current) => panePatch(current, current.activePane, { symbol })));
    }
    router.replace(ROUTES.home);
  }, [router, updatePreferences]);

  return null;
}
