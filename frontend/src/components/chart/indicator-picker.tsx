"use client";

/**
 * Dialog listing every indicator by category, with a search field. Picking one adds it to the
 * chart with default settings; the dialog stays open so several can be added in a row.
 */
import { Plus, Search } from "lucide-react";
import { useTranslations } from "next-intl";
import { useState } from "react";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { CATEGORIES, INDICATORS, MAX_INDICATORS } from "@/features/indicators/registry";
import type { IndicatorDefinition } from "@/features/indicators/types";

type IndicatorPickerProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  activeCount: number;
  onAdd: (definition: IndicatorDefinition) => void;
};

export function IndicatorPicker({ open, onOpenChange, activeCount, onAdd }: IndicatorPickerProps) {
  const t = useTranslations("indicators");
  const [query, setQuery] = useState("");
  const [lastAdded, setLastAdded] = useState<string | null>(null);
  const needle = query.trim().toLowerCase();
  const full = activeCount >= MAX_INDICATORS;

  const matches = (definition: IndicatorDefinition) =>
    needle === "" ||
    t(`types.${definition.type}.name`).toLowerCase().includes(needle) ||
    t(`types.${definition.type}.short`).toLowerCase().includes(needle);

  function add(definition: IndicatorDefinition) {
    onAdd(definition);
    setLastAdded(t("added", { name: t(`types.${definition.type}.short`) }));
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          setQuery("");
          setLastAdded(null);
        }
        onOpenChange(next);
      }}
    >
      <DialogContent className="top-[8%] translate-y-0 gap-4 p-0 sm:max-w-lg">
        <DialogHeader className="px-5 pt-5">
          <DialogTitle>{t("pickerTitle")}</DialogTitle>
          <DialogDescription>{t("pickerDescription")}</DialogDescription>
        </DialogHeader>
        <div className="relative px-5">
          <Search aria-hidden="true" className="pointer-events-none absolute top-1/2 left-8 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            autoFocus
            aria-label={t("searchLabel")}
            placeholder={t("searchPlaceholder")}
            value={query}
            maxLength={40}
            onChange={(event) => setQuery(event.target.value)}
            className="h-12 bg-field pl-10 text-base md:text-base"
          />
        </div>
        <p role="status" aria-live="polite" className="min-h-5 px-5 font-mono text-xs text-market-up">
          {full ? <span className="text-destructive">{t("limit", { max: MAX_INDICATORS })}</span> : lastAdded}
        </p>
        <div className="max-h-[55vh] overflow-y-auto border-t pb-3">
          {CATEGORIES.map((category) => {
            const items = INDICATORS.filter((definition) => definition.category === category && matches(definition));
            if (items.length === 0) {
              return null;
            }
            return (
              <section key={category} aria-label={t(`categories.${category}`)}>
                <h3 className="eyebrow px-5 pt-4 pb-1">{t(`categories.${category}`)}</h3>
                <ul>
                  {items.map((definition) => (
                    <li key={definition.type}>
                      <button
                        type="button"
                        disabled={full}
                        onClick={() => add(definition)}
                        className="flex w-full items-center justify-between gap-3 px-5 py-2.5 text-left transition-colors hover:bg-accent disabled:opacity-50"
                      >
                        <span>
                          <span className="font-mono text-sm font-semibold">{t(`types.${definition.type}.short`)}</span>
                          <span className="ml-3 text-sm text-muted-foreground">{t(`types.${definition.type}.name`)}</span>
                        </span>
                        <Plus aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
                      </button>
                    </li>
                  ))}
                </ul>
              </section>
            );
          })}
        </div>
      </DialogContent>
    </Dialog>
  );
}
