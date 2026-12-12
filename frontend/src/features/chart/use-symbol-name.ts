"use client";

import { useTranslations } from "next-intl";
import { useCallback } from "react";
import { isCommodity, isStock, type SymbolInfo } from "./types";

/**
 * The name shown next to a symbol: a stock's name, a commodity's in the app's language (the
 * backend sends the English one), none for a crypto pair.
 */
export function useSymbolName(): (info: SymbolInfo) => string | undefined {
  const t = useTranslations("chart.commodities");
  return useCallback(
    (info: SymbolInfo) => {
      if (isCommodity(info)) {
        return t.has(info.base) ? t(info.base) : info.name;
      }
      return isStock(info) ? info.name : undefined;
    },
    [t],
  );
}
