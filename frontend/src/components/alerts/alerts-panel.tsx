"use client";

/**
 * Side panel with the user's alerts (pause, resume, edit, delete), the log of fired alerts and
 * the notification settings. On phones it covers the chart.
 */
import { BellRing, Pause, Pencil, Play, Plus, Trash2, X } from "lucide-react";
import Link from "next/link";
import { useLocale, useTranslations } from "next-intl";
import { useEffect, useState, type ReactNode } from "react";
import { Button } from "@/components/ui/button";
import { useAlerts } from "@/features/alerts/alerts-provider";
import { formatAlertTime } from "@/features/alerts/format";
import type { Alert, AlertEvent } from "@/features/alerts/types";
import { useAlertText } from "@/features/alerts/use-alert-text";
import { ROUTES } from "@/lib/constants";
import { cn } from "@/lib/utils";

type Tab = "alerts" | "log";

type AlertsPanelProps = {
  onClose: () => void;
  onCreate: () => void;
  onEdit: (alert: Alert) => void;
};

export function AlertsPanel({ onClose, onCreate, onEdit }: AlertsPanelProps) {
  const t = useTranslations("alerts");
  const api = useAlerts();
  const [tab, setTab] = useState<Tab>("alerts");
  const { markSeen, unseen } = api;

  // Looking at the log marks its entries as seen.
  useEffect(() => {
    if (tab === "log" && unseen > 0) {
      markSeen();
    }
  }, [tab, unseen, markSeen]);

  return (
    <aside aria-label={t("panel")} className="absolute inset-0 z-40 flex flex-col bg-background md:relative md:inset-auto md:w-80 md:shrink-0 md:border-l">
      <div className="flex items-center gap-2 border-b px-3 py-2">
        <h2 className="eyebrow flex-1">{t("panel")}</h2>
        <Button size="sm" variant="ghost" onClick={onCreate}>
          <Plus aria-hidden="true" className="size-4" />
          {t("new")}
        </Button>
        <button type="button" onClick={onClose} aria-label={t("closePanel")} className="text-muted-foreground hover:text-foreground">
          <X aria-hidden="true" className="size-4" />
        </button>
      </div>
      <div role="tablist" aria-label={t("panel")} className="flex border-b text-sm">
        <TabButton selected={tab === "alerts"} onClick={() => setTab("alerts")}>
          {t("tabAlerts", { count: api.alerts.length })}
        </TabButton>
        <TabButton selected={tab === "log"} onClick={() => setTab("log")}>
          {t("tabLog")}
          {unseen > 0 ? <span className="ml-1.5 bg-primary px-1.5 font-mono text-xs text-primary-foreground">{unseen}</span> : null}
        </TabButton>
      </div>
      <div role="tabpanel" className="min-h-0 flex-1 overflow-y-auto">
        {tab === "alerts" ? <AlertList onEdit={onEdit} onCreate={onCreate} /> : <EventLog />}
      </div>
      <Settings />
    </aside>
  );
}

function TabButton({ selected, onClick, children }: { selected: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      role="tab"
      aria-selected={selected}
      onClick={onClick}
      className={cn("flex flex-1 items-center justify-center px-3 py-2 text-muted-foreground", selected && "border-b-2 border-primary text-foreground")}
    >
      {children}
    </button>
  );
}

function AlertList({ onEdit, onCreate }: { onEdit: (alert: Alert) => void; onCreate: () => void }) {
  const t = useTranslations("alerts");
  const text = useAlertText();
  const { alerts, update, remove, loaded } = useAlerts();
  const [failed, setFailed] = useState<string | null>(null);

  const run = (action: Promise<unknown>) =>
    action.then(
      () => setFailed(null),
      (error: unknown) => {
        console.warn("Alert change failed", error);
        setFailed(t("changeFailed"));
      },
    );

  if (loaded && alerts.length === 0) {
    return (
      <div className="grid justify-items-start gap-3 p-4 text-sm text-muted-foreground">
        <p>{t("empty")}</p>
        <Button size="sm" variant="outline" onClick={onCreate}>
          {t("new")}
        </Button>
      </div>
    );
  }
  return (
    <>
      {failed ? (
        <p role="alert" className="border-b border-destructive/40 px-3 py-2 text-xs text-destructive">
          {failed}
        </p>
      ) : null}
      <ul aria-label={t("listLabel")} className="divide-y">
        {alerts.map((alert) => {
          const description = text.title(alert.symbol, alert.metric, alert.condition, alert.price);
          const metric = text.metricName(alert.metric);
          return (
            <li key={alert.id} className={cn("grid gap-1 px-3 py-2 text-sm", alert.status !== "active" && "text-muted-foreground")}>
              <div className="flex items-center gap-2">
                <span className="min-w-0 flex-1 truncate">
                  <span className="font-mono font-semibold text-foreground">{alert.symbol}</span> {metric ? `${metric} ` : ""}
                  {t(`conditions.${alert.condition}`)} <span className="font-mono">{text.level(alert.metric, alert.price)}</span>
                </span>
                <StatusBadge status={alert.status} />
              </div>
              <div className="flex items-center gap-2 text-xs text-muted-foreground">
                <span className="flex-1 truncate">
                  {t(`frequencies.${alert.frequency}`)}
                  {alert.message ? ` · ${alert.message}` : ""}
                </span>
                {alert.status === "active" ? (
                  <IconButton label={t("pause", { alert: description })} onClick={() => run(update(alert.id, { active: false }))}>
                    <Pause />
                  </IconButton>
                ) : (
                  <IconButton label={t("resume", { alert: description })} onClick={() => run(update(alert.id, { active: true }))}>
                    <Play />
                  </IconButton>
                )}
                <IconButton label={t("edit", { alert: description })} onClick={() => onEdit(alert)}>
                  <Pencil />
                </IconButton>
                <IconButton label={t("delete", { alert: description })} onClick={() => run(remove(alert.id))}>
                  <Trash2 />
                </IconButton>
              </div>
            </li>
          );
        })}
      </ul>
    </>
  );
}

const STATUS_STYLE: Record<Alert["status"], string> = {
  active: "border-market-up/60 text-market-up",
  paused: "border-border text-muted-foreground",
  triggered: "border-primary/60 text-primary",
};

function StatusBadge({ status }: { status: Alert["status"] }) {
  const t = useTranslations("alerts");
  return <span className={cn("border px-1.5 font-mono text-[0.625rem] tracking-wider uppercase", STATUS_STYLE[status])}>{t(`statuses.${status}`)}</span>;
}

function EventLog() {
  const t = useTranslations("alerts");
  const locale = useLocale();
  const { events, clearEvents } = useAlerts();
  if (events.length === 0) {
    return <p className="p-4 text-sm text-muted-foreground">{t("logEmpty")}</p>;
  }
  return (
    <div className="grid">
      <ul aria-label={t("tabLog")} className="divide-y">
        {events.map((event) => (
          <EventItem key={event.id} event={event} locale={locale} />
        ))}
      </ul>
      <Button size="sm" variant="ghost" className="m-2 justify-self-end" onClick={() => void clearEvents().catch((error: unknown) => console.warn("Alert log could not be cleared", error))}>
        <Trash2 aria-hidden="true" className="size-4" />
        {t("clearLog")}
      </Button>
    </div>
  );
}

function EventItem({ event, locale }: { event: AlertEvent; locale: string }) {
  const t = useTranslations("alerts");
  const text = useAlertText();
  const metric = text.metricName(event.metric);
  return (
    <li className="grid gap-0.5 px-3 py-2 text-sm">
      <span className="flex items-center gap-2">
        {!event.seen ? <span aria-label={t("unseen")} className="size-1.5 shrink-0 bg-primary" /> : null}
        <span className="font-mono font-semibold">{event.symbol}</span>
        <span className="truncate">
          {metric ? `${metric} ` : ""}
          {t(`conditions.${event.condition}`)} <span className="font-mono">{text.level(event.metric, event.level)}</span>
        </span>
      </span>
      <span className="font-mono text-xs text-muted-foreground">
        {formatAlertTime(event.triggeredAt, locale)} · {text.value(event.metric, event.price)}
      </span>
      {event.message ? <span className="text-xs break-words">{event.message}</span> : null}
    </li>
  );
}

function Settings() {
  const t = useTranslations("alerts");
  const { settings, permission, setSound, setDesktop } = useAlerts();
  return (
    <div className="grid gap-2 border-t px-3 py-3 text-sm">
      <label className="flex items-center gap-2">
        <input type="checkbox" checked={settings.sound} onChange={(event) => setSound(event.target.checked)} className="accent-primary" />
        {t("sound")}
      </label>
      <label className={cn("flex items-center gap-2", permission === "unsupported" && "opacity-50")}>
        <input
          type="checkbox"
          checked={settings.desktop}
          disabled={permission === "unsupported" || permission === "denied"}
          onChange={(event) => void setDesktop(event.target.checked)}
          className="accent-primary"
        />
        {t("desktop")}
      </label>
      {permission === "denied" ? <p className="text-xs text-muted-foreground">{t("desktopDenied")}</p> : null}
      <p className="text-xs text-muted-foreground">{t("backgroundHint")}</p>
      <Link href={ROUTES.notifications} className="flex items-center gap-1.5 text-xs font-medium text-primary underline-offset-4 hover:underline">
        <BellRing aria-hidden="true" className="size-3.5" />
        {t("pushLink")}
      </Link>
    </div>
  );
}

function IconButton({ label, onClick, children }: { label: string; onClick: () => void; children: ReactNode }) {
  return (
    <button type="button" aria-label={label} title={label} onClick={onClick} className="grid size-7 place-items-center text-muted-foreground pointer-coarse:size-11 hover:bg-accent hover:text-foreground [&_svg]:size-3.5">
      {children}
    </button>
  );
}
