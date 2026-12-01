"use client";

/**
 * Dialog for a custom timeframe: a count and a unit, checked against what the backend can build.
 */
import { useTranslations } from "next-intl";
import { useState, type FormEvent } from "react";
import { FormField } from "@/components/form-field";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { intervalCode, maxCount, parseInterval, TIMEFRAME_UNITS, type TimeframeUnit } from "@/features/chart/timeframes";

type CustomTimeframeDialogProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSubmit: (interval: string) => void;
};

export function CustomTimeframeDialog({ open, onOpenChange, onSubmit }: CustomTimeframeDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-sm">{open ? <CustomTimeframeForm onCancel={() => onOpenChange(false)} onSubmit={onSubmit} /> : null}</DialogContent>
    </Dialog>
  );
}

function CustomTimeframeForm({ onCancel, onSubmit }: { onCancel: () => void; onSubmit: (interval: string) => void }) {
  const t = useTranslations("chart");
  const [count, setCount] = useState("2");
  const [unit, setUnit] = useState<TimeframeUnit>("h");
  const [error, setError] = useState<string | undefined>();

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const value = Number(count);
    const code = intervalCode(value, unit);
    if (!Number.isInteger(value) || !parseInterval(code)) {
      setError(t("customInvalid", { max: maxCount(unit), unit: t(`units.${unit}`) }));
      return;
    }
    onSubmit(code);
  }

  return (
    <form onSubmit={submit} noValidate className="grid gap-5">
      <DialogHeader>
        <DialogTitle>{t("customTitle")}</DialogTitle>
        <DialogDescription>{t("customDescription")}</DialogDescription>
      </DialogHeader>
      <div className="grid grid-cols-[1fr_1.4fr] items-start gap-3">
        <FormField
          id="customCount"
          label={t("customCount")}
          type="number"
          inputMode="numeric"
          min={1}
          max={maxCount(unit)}
          value={count}
          error={error}
          autoFocus
          onChange={(event) => {
            setCount(event.target.value);
            setError(undefined);
          }}
        />
        <div className="grid gap-2">
          <label htmlFor="customUnit" className="eyebrow">
            {t("customUnit")}
          </label>
          <select
            id="customUnit"
            value={unit}
            onChange={(event) => {
              setUnit(event.target.value as TimeframeUnit);
              setError(undefined);
            }}
            className="h-12 border border-input bg-field px-3 text-base"
          >
            {TIMEFRAME_UNITS.map((option) => (
              <option key={option} value={option}>
                {t(`units.${option}`)}
              </option>
            ))}
          </select>
        </div>
      </div>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel}>
          {t("customCancel")}
        </Button>
        <Button type="submit">{t("customApply")}</Button>
      </DialogFooter>
    </form>
  );
}
