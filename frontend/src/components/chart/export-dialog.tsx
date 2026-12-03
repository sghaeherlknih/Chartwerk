"use client";

/**
 * Dialog to download the loaded chart data (bars plus visible indicators) as CSV.
 */
import { Download } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { buildCsv, csvFileName, downloadText, type CsvColumn, type CsvFormat } from "@/features/chart/csv-export";
import type { Candle } from "@/features/chart/types";
import { indicatorLabel } from "@/features/indicators/registry";
import type { RenderedIndicator } from "@/features/indicators/types";

type ExportDialogProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  symbol: string;
  interval: string;
  candles: readonly Candle[];
  indicators: readonly RenderedIndicator[];
};

export function ExportDialog({ open, onOpenChange, symbol, interval, candles, indicators }: ExportDialogProps) {
  const t = useTranslations("export");
  const ti = useTranslations("indicators");
  const locale = useLocale();
  const [format, setFormat] = useState<CsvFormat>(locale.startsWith("de") ? "excel" : "standard");
  const exported = indicators.filter((indicator) => indicator.config.visible && (indicator.definition.render ?? "series") === "series");

  function download() {
    const columns: CsvColumn[] = exported.flatMap(({ config, definition, output }) => {
      const label = indicatorLabel(config, ti(`types.${config.type}.short`));
      return definition.plots.map((plot) => ({
        header: definition.plots.length > 1 ? `${label} ${ti(`plots.${plot.key}`)}` : label,
        values: output.plots[plot.key] ?? [],
      }));
    });
    downloadText(csvFileName(symbol, interval, new Date()), buildCsv(candles, columns, format), "text/csv;charset=utf-8");
    onOpenChange(false);
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t("title")}</DialogTitle>
          <DialogDescription>{t("description", { bars: candles.length, indicators: exported.length, symbol })}</DialogDescription>
        </DialogHeader>
        <fieldset className="grid gap-2">
          <legend className="eyebrow mb-1">{t("format")}</legend>
          {(["excel", "standard"] as const).map((option) => (
            <label key={option} className="flex items-start gap-2 text-sm">
              <input type="radio" name="csvFormat" value={option} checked={format === option} onChange={() => setFormat(option)} className="mt-1 accent-primary" />
              <span>
                <span className="font-medium">{t(`formats.${option}.label`)}</span>
                <span className="block text-xs text-muted-foreground">{t(`formats.${option}.hint`)}</span>
              </span>
            </label>
          ))}
        </fieldset>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t("cancel")}
          </Button>
          <Button onClick={download} disabled={candles.length === 0}>
            <Download aria-hidden="true" className="size-4" />
            {t("download")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
