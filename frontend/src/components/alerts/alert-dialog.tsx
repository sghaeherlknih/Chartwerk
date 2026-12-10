"use client";

/**
 * Dialog to create or edit an alert: symbol, what it watches (the price or a derivatives figure),
 * condition, level, frequency and a note. A new alert on a stock says when stock prices are
 * checked, one on a derivatives figure how often figures are.
 */
import { useTranslations } from "next-intl";
import { useState, type FormEvent, type ReactNode } from "react";
import { FormAlert } from "@/components/form-alert";
import { FormField } from "@/components/form-field";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useAlerts } from "@/features/alerts/alerts-provider";
import {
  ALERT_CONDITIONS,
  ALERT_FREQUENCIES,
  ALERT_METRICS,
  MAX_ALERT_MESSAGE,
  type Alert,
  type AlertCondition,
  type AlertFrequency,
  type AlertMetric,
} from "@/features/alerts/types";
import { fieldIssuesOf } from "@/lib/api";
import { useErrorMessage, useFieldErrorMessage } from "@/lib/use-error-message";

export type AlertDefaults = { symbol: string; price: number; condition?: AlertCondition; precision?: number; stock?: boolean };

/** The level a derivatives figure starts with: a high funding rate, a drop of open interest. */
const FIGURE_LEVELS: Record<Exclude<AlertMetric, "price">, string> = {
  funding: "0.05",
  openInterestChange1h: "-5",
  openInterestChange4h: "-5",
  openInterestChange24h: "-5",
};

type AlertDialogProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** The alert to edit; otherwise a new one is created from `defaults`. */
  alert?: Alert | null;
  defaults?: AlertDefaults | null;
};

export function AlertDialog({ open, onOpenChange, alert, defaults }: AlertDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        {open ? <AlertForm key={alert?.id ?? "new"} alert={alert ?? null} defaults={defaults ?? null} onDone={() => onOpenChange(false)} /> : null}
      </DialogContent>
    </Dialog>
  );
}

function AlertForm({ alert, defaults, onDone }: { alert: Alert | null; defaults: AlertDefaults | null; onDone: () => void }) {
  const t = useTranslations("alerts");
  const errorMessage = useErrorMessage();
  const fieldMessage = useFieldErrorMessage();
  const { create, update } = useAlerts();
  const precision = defaults?.precision ?? 8;
  const [symbol, setSymbol] = useState(alert?.symbol ?? defaults?.symbol ?? "");
  const [metric, setMetric] = useState<AlertMetric>(alert?.metric ?? "price");
  const [condition, setCondition] = useState<AlertCondition>(alert?.condition ?? defaults?.condition ?? "crossing");
  const levelText = (value: number | undefined) => (value === undefined ? "" : String(Number(value.toFixed(precision))));
  const [price, setPrice] = useState(() => levelText(alert?.price ?? defaults?.price));
  const [frequency, setFrequency] = useState<AlertFrequency>(alert?.frequency ?? "once");
  const [message, setMessage] = useState(alert?.message ?? "");
  const [error, setError] = useState<unknown>(null);
  const [submitting, setSubmitting] = useState(false);
  const issues = fieldIssuesOf(error);
  const watchesPrice = metric === "price";

  function changeMetric(next: AlertMetric) {
    setMetric(next);
    setPrice(next === "price" ? levelText(defaults?.price) : FIGURE_LEVELS[next]);
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSubmitting(true);
    setError(null);
    try {
      const level = Number(price.replace(",", "."));
      if (alert) {
        await update(alert.id, { condition, price: level, frequency, message });
      } else {
        await create({ symbol: symbol.trim().toUpperCase(), metric, condition, price: level, frequency, message });
      }
      onDone();
    } catch (failure) {
      setError(failure);
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <form onSubmit={submit} noValidate className="grid gap-4">
      <DialogHeader>
        <DialogTitle>{alert ? t("editTitle") : t("createTitle")}</DialogTitle>
        <DialogDescription>{t("dialogDescription")}</DialogDescription>
      </DialogHeader>
      <FormAlert message={error && Object.keys(issues).length === 0 ? errorMessage(error) : null} />
      <FormField
        id="alertSymbol"
        label={t("symbol")}
        value={symbol}
        readOnly={alert !== null}
        autoCapitalize="characters"
        error={issues.symbol ? t("invalidSymbol") : undefined}
        onChange={(event) => setSymbol(event.target.value.toUpperCase())}
      />
      {defaults?.stock && !alert && symbol === defaults.symbol && watchesPrice ? <p className="-mt-2 text-xs text-muted-foreground">{t("stockHint")}</p> : null}
      <SelectField id="alertMetric" label={t("metric")} value={metric} disabled={alert !== null} onChange={(value) => changeMetric(value as AlertMetric)}>
        {ALERT_METRICS.map((option) => (
          <option key={option} value={option}>
            {t(`metrics.${option}`)}
          </option>
        ))}
      </SelectField>
      {issues.metric ? (
        <p role="alert" className="-mt-2 text-xs text-destructive">
          {t("metricUnavailable")}
        </p>
      ) : !watchesPrice ? (
        <p className="-mt-2 text-xs text-muted-foreground">{t("metricHint")}</p>
      ) : null}
      <div className="grid grid-cols-2 gap-3">
        <SelectField id="alertCondition" label={t("condition")} value={condition} onChange={(value) => setCondition(value as AlertCondition)}>
          {ALERT_CONDITIONS.map((option) => (
            <option key={option} value={option}>
              {t(`conditions.${option}`)}
            </option>
          ))}
        </SelectField>
        <FormField
          id="alertPrice"
          label={watchesPrice ? t("price") : t("level")}
          type="text"
          // A figure may be negative, which the decimal keypad of phones cannot type.
          inputMode={watchesPrice ? "decimal" : "text"}
          value={price}
          error={issues.price ? (watchesPrice ? t("invalidPrice") : t("invalidLevel")) : undefined}
          onChange={(event) => setPrice(event.target.value)}
        />
      </div>
      <SelectField id="alertFrequency" label={t("frequency")} value={frequency} onChange={(value) => setFrequency(value as AlertFrequency)}>
        {ALERT_FREQUENCIES.map((option) => (
          <option key={option} value={option}>
            {t(`frequencies.${option}`)}
          </option>
        ))}
      </SelectField>
      <FormField
        id="alertMessage"
        label={t("message")}
        value={message}
        maxLength={MAX_ALERT_MESSAGE}
        error={fieldMessage(issues.message)}
        onChange={(event) => setMessage(event.target.value)}
      />
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          {t("cancel")}
        </Button>
        <Button type="submit" disabled={submitting}>
          {alert ? t("save") : t("create")}
        </Button>
      </DialogFooter>
    </form>
  );
}

type SelectFieldProps = { id: string; label: string; value: string; disabled?: boolean; onChange: (value: string) => void; children: ReactNode };

function SelectField({ id, label, value, disabled, onChange, children }: SelectFieldProps) {
  return (
    // A select is as wide as its longest option unless told otherwise; on a phone that is wider than the dialog.
    <div className="grid min-w-0 gap-2">
      <label htmlFor={id} className="eyebrow">
        {label}
      </label>
      <select
        id={id}
        value={value}
        disabled={disabled}
        onChange={(event) => onChange(event.target.value)}
        className="h-12 w-full min-w-0 border border-input bg-field px-3 text-base disabled:opacity-70"
      >
        {children}
      </select>
    </div>
  );
}
