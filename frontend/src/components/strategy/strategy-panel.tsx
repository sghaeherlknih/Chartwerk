"use client";

/**
 * Strategy tester below the chart: overview (metrics and equity curve against buy and hold),
 * the list of trades, and the settings (strategy, its inputs, capital, size, fees, direction,
 * stop-loss and take-profit). It tests the bars loaded in the chart.
 */
import { X } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useState, type ReactNode } from "react";
import type { BacktestResult, BacktestSettings, Direction } from "@/features/backtest/engine";
import { defaultInputs, findStrategy, STRATEGIES } from "@/features/backtest/strategies";
import { SCRIPT_STRATEGY_PREFIX, type StrategyConfig } from "@/features/backtest/use-strategy-tester";
import type { ScriptError } from "@/features/script/language";
import { formatPercent } from "@/features/chart/format";
import type { Candle } from "@/features/chart/types";
import { cn } from "@/lib/utils";

type Tab = "overview" | "trades" | "settings";

type StrategyPanelProps = {
  /** Scripts with signals, offered as strategies. */
  scripts?: { id: string; name: string }[];
  scriptError?: ScriptError | "missing" | null;
  config: StrategyConfig;
  onConfigChange: (config: StrategyConfig) => void;
  result: BacktestResult | null;
  candles: readonly Candle[];
  formatPrice: (price: number) => string;
  formatTime: (time: number) => string;
  onClose: () => void;
};

export function StrategyPanel({ scripts = [], scriptError = null, config, onConfigChange, result, candles, formatPrice, formatTime, onClose }: StrategyPanelProps) {
  const t = useTranslations("strategy");
  const ts = useTranslations("script");
  const [tab, setTab] = useState<Tab>("overview");
  return (
    <section aria-label={t("panel")} className="flex h-[45vh] shrink-0 flex-col border-t bg-card md:h-72">
      <div className="flex items-center gap-2 border-b px-2 py-1">
        <h2 className="eyebrow shrink-0 px-1">{t("panel")}</h2>
        <select
          aria-label={t("strategy")}
          value={config.type}
          onChange={(event) => {
            if (event.target.value.startsWith(SCRIPT_STRATEGY_PREFIX)) {
              onConfigChange({ ...config, type: event.target.value, inputs: {} });
              return;
            }
            const strategy = findStrategy(event.target.value) ?? STRATEGIES[0];
            onConfigChange({ ...config, type: strategy.type, inputs: defaultInputs(strategy) });
          }}
          className="h-8 min-w-0 border border-input bg-field px-2 text-sm"
        >
          <optgroup label={t("builtIn")}>
            {STRATEGIES.map((strategy) => (
              <option key={strategy.type} value={strategy.type}>
                {t(`strategies.${strategy.type}.name`)}
              </option>
            ))}
          </optgroup>
          {scripts.length > 0 || config.type.startsWith(SCRIPT_STRATEGY_PREFIX) ? (
            <optgroup label={t("scripts")}>
              {scripts.map((script) => (
                <option key={script.id} value={`${SCRIPT_STRATEGY_PREFIX}${script.id}`}>
                  {script.name}
                </option>
              ))}
              {config.type.startsWith(SCRIPT_STRATEGY_PREFIX) && !scripts.some((script) => `${SCRIPT_STRATEGY_PREFIX}${script.id}` === config.type) ? (
                <option value={config.type}>{t("missingScript")}</option>
              ) : null}
            </optgroup>
          ) : null}
        </select>
        <div role="tablist" aria-label={t("panel")} className="ml-auto flex text-xs">
          {(["overview", "trades", "settings"] as const).map((key) => (
            <button
              key={key}
              type="button"
              role="tab"
              aria-selected={tab === key}
              onClick={() => setTab(key)}
              className={cn("px-2 py-1.5 text-muted-foreground", tab === key && "border-b-2 border-primary text-foreground")}
            >
              {t(`tabs.${key}`, { count: result?.trades.length ?? 0 })}
            </button>
          ))}
        </div>
        <button type="button" onClick={onClose} aria-label={t("close")} className="text-muted-foreground hover:text-foreground">
          <X aria-hidden="true" className="size-4" />
        </button>
      </div>
      <div role="tabpanel" className="min-h-0 flex-1 overflow-auto">
        {tab === "settings" ? (
          <Settings config={config} onConfigChange={onConfigChange} />
        ) : scriptError ? (
          <p role="alert" className="p-3 text-sm text-destructive">
            {scriptError === "missing"
              ? t("missingScript")
              : ts("errorAt", { line: scriptError.line, column: scriptError.column, message: ts(`errors.${scriptError.code}`, scriptError.detail) })}
          </p>
        ) : !result ? (
          <p className="p-3 text-sm text-muted-foreground">{t("noData")}</p>
        ) : tab === "overview" ? (
          <Overview result={result} candles={candles} initialCapital={config.settings.initialCapital} />
        ) : (
          <Trades result={result} formatPrice={formatPrice} formatTime={formatTime} />
        )}
      </div>
    </section>
  );
}

function Overview({ result, candles, initialCapital }: { result: BacktestResult; candles: readonly Candle[]; initialCapital: number }) {
  const t = useTranslations("strategy");
  const locale = useLocale();
  const money = (value: number) => new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(value);
  const percent = (value: number) => formatPercent(value, locale);
  const m = result.metrics;
  const items: [string, string, "up" | "down" | null][] = [
    [t("metrics.netProfit"), `${money(m.netProfit)} (${percent(m.netProfitPercent)})`, m.netProfit >= 0 ? "up" : "down"],
    [t("metrics.buyAndHold"), percent(m.buyAndHoldPercent), m.buyAndHoldPercent >= 0 ? "up" : "down"],
    [t("metrics.trades"), `${m.trades} (${t("metrics.winsLosses", { wins: m.wins, losses: m.losses })})`, null],
    [t("metrics.winRate"), `${new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(m.winRate)} %`, null],
    [t("metrics.profitFactor"), Number.isFinite(m.profitFactor) ? new Intl.NumberFormat(locale, { maximumFractionDigits: 2 }).format(m.profitFactor) : "∞", null],
    [t("metrics.maxDrawdown"), `${money(m.maxDrawdown)} (${new Intl.NumberFormat(locale, { maximumFractionDigits: 2 }).format(m.maxDrawdownPercent)} %)`, m.maxDrawdown > 0 ? "down" : null],
    [t("metrics.averageTrade"), money(m.averageTrade), m.averageTrade >= 0 ? "up" : "down"],
    [t("metrics.largestWinLoss"), `${money(m.largestWin)} / ${money(m.largestLoss)}`, null],
    [t("metrics.fees"), money(m.totalFees), null],
    [t("metrics.exposure"), `${new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(m.exposurePercent)} %`, null],
  ];
  return (
    <div className="grid gap-3 p-3 md:grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)]">
      <dl aria-label={t("metricsLabel")} className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-sm">
        {items.map(([label, value, tone]) => (
          <div key={label} className="contents">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className={cn("text-right font-mono tabular-nums", tone === "up" && "text-market-up", tone === "down" && "text-market-down")}>{value}</dd>
          </div>
        ))}
      </dl>
      <EquityChart equity={result.equity} candles={candles} initialCapital={initialCapital} />
    </div>
  );
}

/** Equity of the strategy and of simply holding, as two lines. */
export function EquityChart({ equity, candles, initialCapital }: { equity: readonly number[]; candles: readonly Candle[]; initialCapital: number }) {
  const t = useTranslations("strategy");
  if (equity.length < 2 || candles.length < 2) return null;
  const hold = candles.map((candle) => (initialCapital * candle.close) / candles[0].close);
  const all = [...equity, ...hold];
  const min = Math.min(...all);
  const max = Math.max(...all);
  const span = max - min || 1;
  const points = (values: readonly number[]) =>
    values.map((value, i) => `${((i / (values.length - 1)) * 100).toFixed(2)},${(100 - ((value - min) / span) * 100).toFixed(2)}`).join(" ");
  return (
    <figure className="grid gap-1">
      <svg role="img" aria-label={t("equityLabel")} viewBox="0 0 100 100" preserveAspectRatio="none" className="h-36 w-full border bg-background md:h-44">
        <polyline points={points(hold)} fill="none" stroke="var(--muted-foreground)" strokeWidth="0.6" strokeDasharray="2 1.5" vectorEffect="non-scaling-stroke" />
        <polyline points={points(equity)} fill="none" stroke="var(--primary)" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
      </svg>
      <figcaption className="flex gap-3 text-xs text-muted-foreground">
        <span className="text-primary">— {t("equity")}</span>
        <span>- - {t("buyAndHold")}</span>
      </figcaption>
    </figure>
  );
}

function Trades({ result, formatPrice, formatTime }: { result: BacktestResult; formatPrice: (price: number) => string; formatTime: (time: number) => string }) {
  const t = useTranslations("strategy");
  const locale = useLocale();
  if (result.trades.length === 0) {
    return <p className="p-3 text-sm text-muted-foreground">{t("noTrades")}</p>;
  }
  const money = (value: number) => new Intl.NumberFormat(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(value);
  return (
    <table className="w-full text-xs">
      <thead className="eyebrow sticky top-0 bg-card text-muted-foreground">
        <tr>
          <th scope="col" className="px-2 py-1 text-left font-normal">#</th>
          <th scope="col" className="px-2 py-1 text-left font-normal">{t("columns.direction")}</th>
          <th scope="col" className="px-2 py-1 text-left font-normal">{t("columns.entry")}</th>
          <th scope="col" className="px-2 py-1 text-left font-normal">{t("columns.exit")}</th>
          <th scope="col" className="px-2 py-1 text-right font-normal">{t("columns.profit")}</th>
        </tr>
      </thead>
      <tbody className="font-mono">
        {[...result.trades].reverse().map((trade, index) => (
          <tr key={`${trade.entryIndex}-${trade.exitIndex}`} className="border-t">
            <td className="px-2 py-1 text-muted-foreground">{result.trades.length - index}</td>
            <td className={cn("px-2 py-1", trade.direction === "long" ? "text-market-up" : "text-market-down")}>{t(`directions.${trade.direction}`)}</td>
            <td className="px-2 py-1">
              {formatTime(trade.entryTime)} · {formatPrice(trade.entryPrice)}
            </td>
            <td className="px-2 py-1">
              {formatTime(trade.exitTime)} · {formatPrice(trade.exitPrice)} <span className="text-muted-foreground">({t(`reasons.${trade.exitReason}`)})</span>
            </td>
            <td className={cn("px-2 py-1 text-right", trade.pnl >= 0 ? "text-market-up" : "text-market-down")}>
              {money(trade.pnl)} ({formatPercent(trade.pnlPercent, locale)})
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function Settings({ config, onConfigChange }: { config: StrategyConfig; onConfigChange: (config: StrategyConfig) => void }) {
  const t = useTranslations("strategy");
  const isScript = config.type.startsWith(SCRIPT_STRATEGY_PREFIX);
  const strategy = findStrategy(config.type) ?? STRATEGIES[0];
  const setSettings = (patch: Partial<BacktestSettings>) => onConfigChange({ ...config, settings: { ...config.settings, ...patch } });
  const numberField = (id: string, label: string, value: number | null, onChange: (value: number | null) => void, optional = false) => (
    <NumberField key={id} id={id} label={label} value={value} optional={optional} onChange={onChange} />
  );
  return (
    <div className="grid gap-4 p-3 md:grid-cols-2">
      <fieldset className="grid content-start gap-2">
        <legend className="eyebrow mb-1">{t("inputs")}</legend>
        <p className="text-xs text-muted-foreground">{isScript ? t("scriptDescription") : t(`strategies.${strategy.type}.description`)}</p>
        {(isScript ? [] : strategy.inputs).map((input) =>
          input.kind === "source"
            ? null
            : numberField(`strategy-${strategy.type}-${input.key}`, t(`inputLabels.${input.key}`), Number(config.inputs[input.key]), (value) =>
                onConfigChange({ ...config, inputs: { ...config.inputs, [input.key]: value === null ? input.default : Math.min(input.max, Math.max(input.min, value)) } }),
              ),
        )}
      </fieldset>
      <fieldset className="grid content-start gap-2">
        <legend className="eyebrow mb-1">{t("backtest")}</legend>
        {numberField("bt-capital", t("capital"), config.settings.initialCapital, (value) => setSettings({ initialCapital: value && value > 0 ? value : 10_000 }))}
        {numberField("bt-size", t("positionSize"), config.settings.positionSizePercent, (value) => setSettings({ positionSizePercent: Math.min(100, Math.max(1, value ?? 100)) }))}
        {numberField("bt-fee", t("fee"), Number((config.settings.feeRate * 100).toFixed(4)), (value) => setSettings({ feeRate: Math.min(5, Math.max(0, value ?? 0.1)) / 100 }))}
        <div className="grid gap-1">
          <label htmlFor="bt-direction" className="eyebrow">
            {t("direction")}
          </label>
          <select id="bt-direction" value={config.settings.direction} onChange={(event) => setSettings({ direction: event.target.value as Direction })} className="h-8 border border-input bg-field px-2 text-sm">
            {(["long", "short", "both"] as const).map((direction) => (
              <option key={direction} value={direction}>
                {t(`directionOptions.${direction}`)}
              </option>
            ))}
          </select>
        </div>
        {numberField("bt-stop", t("stopLoss"), config.settings.stopLossPercent, (value) => setSettings({ stopLossPercent: value && value > 0 ? Math.min(99, value) : null }), true)}
        {numberField("bt-target", t("takeProfit"), config.settings.takeProfitPercent, (value) => setSettings({ takeProfitPercent: value && value > 0 ? Math.min(99, value) : null }), true)}
      </fieldset>
    </div>
  );
}

/** A number input that reports a value once it parses (empty = null for optional fields). */
function NumberField({ id, label, value, optional, onChange }: { id: string; label: string; value: number | null; optional: boolean; onChange: (value: number | null) => void }) {
  const [text, setText] = useState(value === null ? "" : String(value));
  return (
    <Row id={id} label={label}>
      <input
        id={id}
        inputMode="decimal"
        value={text}
        placeholder={optional ? "–" : undefined}
        onChange={(event) => {
          setText(event.target.value);
          const parsed = Number(event.target.value.replace(",", "."));
          if (event.target.value.trim() === "") {
            if (optional) onChange(null);
          } else if (Number.isFinite(parsed)) {
            onChange(parsed);
          }
        }}
        className="h-8 w-28 border border-input bg-field px-2 text-right font-mono text-sm"
      />
    </Row>
  );
}

function Row({ id, label, children }: { id: string; label: string; children: ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-2">
      <label htmlFor={id} className="text-sm text-muted-foreground">
        {label}
      </label>
      {children}
    </div>
  );
}
