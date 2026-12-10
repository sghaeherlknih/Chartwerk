"use client";

/**
 * Settings dialog of one indicator: its parameters, the colour and width of every line and, for
 * indicators below the chart, whether they share the pane above.
 */
import { useTranslations } from "next-intl";
import { useState, type FormEvent } from "react";
import { FormField } from "@/components/form-field";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { SOURCES } from "@/features/indicators/math";
import { createIndicatorConfig, findIndicator } from "@/features/indicators/registry";
import { PANE_CHOICES, type IndicatorConfig, type IndicatorInputDefinition, type PaneChoice, type PlotStyleConfig } from "@/features/indicators/types";

type IndicatorSettingsProps = {
  config: IndicatorConfig | null;
  onClose: () => void;
  onSave: (config: IndicatorConfig) => void;
};

export function IndicatorSettings({ config, onClose, onSave }: IndicatorSettingsProps) {
  return (
    <Dialog open={config !== null} onOpenChange={(open) => (open ? undefined : onClose())}>
      <DialogContent className="sm:max-w-md">
        {config ? <SettingsForm key={config.id} config={config} onClose={onClose} onSave={onSave} /> : null}
      </DialogContent>
    </Dialog>
  );
}

function SettingsForm({ config, onClose, onSave }: { config: IndicatorConfig; onClose: () => void; onSave: (config: IndicatorConfig) => void }) {
  const t = useTranslations("indicators");
  const tFields = useTranslations("fieldErrors");
  const definition = findIndicator(config.type);
  const [inputs, setInputs] = useState<Record<string, string>>(() =>
    Object.fromEntries(Object.entries(config.inputs).map(([key, value]) => [key, String(value)])),
  );
  const [plots, setPlots] = useState<Record<string, PlotStyleConfig>>(config.plots);
  const [pane, setPane] = useState<PaneChoice | undefined>(config.pane);
  const [errors, setErrors] = useState<Record<string, string>>({});
  if (!definition) {
    return null;
  }
  // Heatmaps and markers draw on the price pane whatever their placement says.
  const inPane = definition.placement === "pane" && (definition.render ?? "series") === "series";

  function reset() {
    const defaults = createIndicatorConfig(definition!, config.id);
    setInputs(Object.fromEntries(Object.entries(defaults.inputs).map(([key, value]) => [key, String(value)])));
    setPlots(defaults.plots);
    setPane(undefined);
    setErrors({});
  }

  function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const nextErrors: Record<string, string> = {};
    const nextInputs: IndicatorConfig["inputs"] = {};
    for (const input of definition!.inputs) {
      const parsed = parseInput(input, inputs[input.key] ?? "");
      if (parsed === null) {
        nextErrors[input.key] = input.kind === "source" || input.kind === "choice" ? tFields("invalid_value") : t("range", { min: input.min, max: input.max });
      } else {
        nextInputs[input.key] = parsed;
      }
    }
    setErrors(nextErrors);
    if (Object.keys(nextErrors).length === 0) {
      onSave({ ...config, inputs: nextInputs, plots, pane });
    }
  }

  return (
    <form onSubmit={onSubmit} noValidate className="grid gap-5">
      <DialogHeader>
        <DialogTitle>{t(`types.${definition.type}.name`)}</DialogTitle>
        <DialogDescription>{t("settingsDescription")}</DialogDescription>
      </DialogHeader>
      {definition.inputs.length > 0 ? (
        <fieldset className="grid gap-4">
          <legend className="eyebrow mb-3">{t("inputsHeading")}</legend>
          {definition.inputs.map((input) =>
            input.kind === "source" || input.kind === "choice" ? (
              <div key={input.key} className="grid gap-2">
                <label htmlFor={`input-${input.key}`} className="eyebrow">
                  {t(`inputs.${input.key}`)}
                </label>
                <select
                  id={`input-${input.key}`}
                  value={inputs[input.key]}
                  onChange={(event) => setInputs({ ...inputs, [input.key]: event.target.value })}
                  className="h-11 border border-input bg-field px-3"
                >
                  {(input.kind === "source" ? SOURCES : input.options).map((option) => (
                    <option key={option} value={option}>
                      {input.kind === "source" ? t(`sources.${option}`) : t(`choices.${input.key}.${option}`)}
                    </option>
                  ))}
                </select>
              </div>
            ) : (
              <FormField
                key={input.key}
                id={`input-${input.key}`}
                label={t(`inputs.${input.key}`)}
                type="number"
                inputMode="decimal"
                min={input.min}
                max={input.max}
                step={input.kind === "int" ? 1 : input.step}
                value={inputs[input.key] ?? ""}
                onChange={(event) => setInputs({ ...inputs, [input.key]: event.target.value })}
                error={errors[input.key]}
                className="h-11 font-mono"
              />
            ),
          )}
        </fieldset>
      ) : null}
      <fieldset className="grid gap-3">
        <legend className="eyebrow mb-3">{t("styleHeading")}</legend>
        {inPane ? (
          <div className="grid gap-2">
            <label htmlFor="indicator-pane" className="eyebrow">
              {t("paneLabel")}
            </label>
            <select
              id="indicator-pane"
              aria-describedby="indicator-pane-hint"
              value={pane ?? "own"}
              onChange={(event) => setPane(event.target.value === "own" ? undefined : (event.target.value as PaneChoice))}
              className="h-11 border border-input bg-field px-3"
            >
              {["own", ...PANE_CHOICES].map((choice) => (
                <option key={choice} value={choice}>
                  {t(`paneChoices.${choice}`)}
                </option>
              ))}
            </select>
            <p id="indicator-pane-hint" className="text-xs text-muted-foreground">
              {t("paneHint")}
            </p>
          </div>
        ) : null}
        {definition.plots.map((plot) => (
          <div key={plot.key} className="flex items-center justify-between gap-3">
            <span className="text-sm">{t(`plots.${plot.key}`)}</span>
            <div className="flex items-center gap-2">
              <input
                type="color"
                aria-label={t("colorOf", { plot: t(`plots.${plot.key}`) })}
                value={plots[plot.key]?.color ?? plot.color}
                onChange={(event) => setPlots({ ...plots, [plot.key]: { ...plots[plot.key], color: event.target.value } })}
                className="h-9 w-12 cursor-pointer border border-input bg-field p-1"
              />
              {/* Histograms and bar markers have no line to make wider. */}
              {plot.style !== "histogram" && definition.render !== "markers" ? (
                <select
                  aria-label={t("widthOf", { plot: t(`plots.${plot.key}`) })}
                  value={plots[plot.key]?.width ?? 1}
                  onChange={(event) => setPlots({ ...plots, [plot.key]: { ...plots[plot.key], width: Number(event.target.value) } })}
                  className="h-9 border border-input bg-field px-2 font-mono text-sm"
                >
                  {[1, 2, 3, 4].map((width) => (
                    <option key={width} value={width}>
                      {width} px
                    </option>
                  ))}
                </select>
              ) : null}
            </div>
          </div>
        ))}
      </fieldset>
      <DialogFooter className="gap-2 sm:justify-between">
        <Button type="button" variant="ghost" onClick={reset}>
          {t("reset")}
        </Button>
        <div className="flex gap-2">
          <Button type="button" variant="outline" onClick={onClose}>
            {t("cancel")}
          </Button>
          <Button type="submit">{t("save")}</Button>
        </div>
      </DialogFooter>
    </form>
  );
}

/** Parses one input field; null when it is outside the definition's bounds. */
export function parseInput(input: IndicatorInputDefinition, raw: string): number | string | null {
  if (input.kind === "source") {
    return (SOURCES as readonly string[]).includes(raw) ? raw : null;
  }
  if (input.kind === "choice") {
    return input.options.includes(raw) ? raw : null;
  }
  const value = Number(raw.replace(",", "."));
  if (raw.trim() === "" || !Number.isFinite(value) || value < input.min || value > input.max) {
    return null;
  }
  if (input.kind === "int" && !Number.isInteger(value)) {
    return null;
  }
  return value;
}
