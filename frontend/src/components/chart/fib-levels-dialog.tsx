"use client";

/**
 * The levels of a Fibonacci tool: show or hide each level, change its value and colour, add and
 * remove levels, or go back to the defaults. Saving stores the list with the drawing, as one undo
 * step; a list equal to the defaults is not stored, so the drawing keeps following them.
 */
import { Plus, RotateCcw, Trash2 } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useState, type FormEvent } from "react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { defaultFibLevels, fibLevelsOf, isDefaultFibLevels, MAX_FIB_LEVEL_VALUE, MAX_FIB_LEVELS, type FibLevelKind } from "@/features/drawings/fib-levels";
import type { Drawing, FibLevel } from "@/features/drawings/types";

type FibLevelsDialogProps = {
  /** A drawing of one of the FIB_LEVEL_KINDS. */
  drawing: Drawing;
  open: boolean;
  onClose: () => void;
  onSave: (drawing: Drawing) => void;
};

export function FibLevelsDialog({ drawing, open, onClose, onSave }: FibLevelsDialogProps) {
  return (
    <Dialog open={open} onOpenChange={(next) => (next ? undefined : onClose())}>
      <DialogContent className="sm:max-w-md">{open ? <LevelsForm drawing={drawing} onClose={onClose} onSave={onSave} /> : null}</DialogContent>
    </Dialog>
  );
}

type Row = { key: string; text: string; visible: boolean; color?: string };

/** Reads a typed level ("0,618" or "0.618"); null when it is not a number within the limit. */
export function parseLevelValue(text: string): number | null {
  const trimmed = text.trim().replace(",", ".");
  if (trimmed === "") {
    return null;
  }
  const value = Number(trimmed);
  return Number.isFinite(value) && Math.abs(value) <= MAX_FIB_LEVEL_VALUE ? value : null;
}

function LevelsForm({ drawing, onClose, onSave }: Omit<FibLevelsDialogProps, "open">) {
  const t = useTranslations("drawings");
  const locale = useLocale();
  const kind = drawing.kind as FibLevelKind;
  const format = (value: number) => value.toLocaleString(locale, { maximumFractionDigits: 6, useGrouping: false });
  const toRows = (levels: FibLevel[]): Row[] => levels.map((level) => ({ key: crypto.randomUUID(), text: format(level.value), visible: level.visible, color: level.color }));
  const [rows, setRows] = useState<Row[]>(() => toRows(fibLevelsOf(drawing)));
  const values = rows.map((row) => parseLevelValue(row.text));
  const valid = values.every((value) => value !== null);

  const change = (key: string, patch: Partial<Row>) => setRows((current) => current.map((row) => (row.key === key ? { ...row, ...patch } : row)));
  const add = () => {
    // Start one above the largest level, so the new row is valid right away.
    const largest = Math.max(0, ...values.filter((value): value is number => value !== null));
    setRows((current) => [...current, { key: crypto.randomUUID(), text: format(Math.min(largest + 1, MAX_FIB_LEVEL_VALUE)), visible: true }]);
  };

  function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!valid) {
      return;
    }
    const levels: FibLevel[] = rows
      .map((row, i) => ({ value: values[i] as number, visible: row.visible, ...(row.color ? { color: row.color } : {}) }))
      .sort((a, b) => a.value - b.value);
    const next: Drawing = { ...drawing, levels };
    if (isDefaultFibLevels(kind, levels)) {
      delete next.levels;
    }
    onSave(next);
  }

  return (
    <form onSubmit={onSubmit} className="grid gap-4">
      <DialogHeader>
        <DialogTitle>{t("levelsTitle", { name: t(`tools.${drawing.kind}`) })}</DialogTitle>
        <DialogDescription>{t("levelsDescription", { max: MAX_FIB_LEVELS })}</DialogDescription>
      </DialogHeader>
      <ul aria-label={t("levels")} className="grid max-h-80 gap-1 overflow-y-auto pr-1">
        {rows.map((row, i) => (
          <li key={row.key} className="flex items-center gap-2">
            <input
              type="checkbox"
              checked={row.visible}
              aria-label={t("levelShow", { index: i + 1 })}
              onChange={(event) => change(row.key, { visible: event.target.checked })}
              className="size-4 accent-primary"
            />
            <input
              type="text"
              inputMode="decimal"
              value={row.text}
              aria-label={t("levelValue", { index: i + 1 })}
              aria-invalid={values[i] === null}
              onChange={(event) => change(row.key, { text: event.target.value })}
              className="h-8 w-24 border border-input bg-field px-2 font-mono text-sm aria-invalid:border-destructive"
            />
            <input
              type="color"
              value={row.color ?? drawing.style.color}
              aria-label={t("levelColor", { index: i + 1 })}
              onChange={(event) => change(row.key, { color: event.target.value })}
              className="h-8 w-10 cursor-pointer border border-input bg-field p-0.5"
            />
            <button
              type="button"
              aria-label={t("levelRemove", { index: i + 1 })}
              title={t("levelRemove", { index: i + 1 })}
              onClick={() => setRows((current) => current.filter((entry) => entry.key !== row.key))}
              className="grid size-8 place-items-center text-muted-foreground hover:text-destructive [&_svg]:size-4"
            >
              <Trash2 />
            </button>
          </li>
        ))}
      </ul>
      {valid ? null : (
        <p role="alert" className="text-xs text-destructive">
          {t("levelInvalid", { max: MAX_FIB_LEVEL_VALUE })}
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" size="sm" disabled={rows.length >= MAX_FIB_LEVELS} onClick={add}>
          <Plus />
          {t("levelAdd")}
        </Button>
        <Button type="button" variant="ghost" size="sm" onClick={() => setRows(toRows(defaultFibLevels(kind)))}>
          <RotateCcw />
          {t("levelsReset")}
        </Button>
      </div>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t("cancel")}
        </Button>
        <Button type="submit" disabled={!valid}>
          {t("save")}
        </Button>
      </DialogFooter>
    </form>
  );
}
