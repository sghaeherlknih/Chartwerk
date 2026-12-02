"use client";

/**
 * Notifications page: switch push on or off for this browser, choose what it receives, send a
 * test message and manage the user's other devices.
 */
import { BellRing, Info, Send, Smartphone, Trash2 } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { useState } from "react";
import { FormAlert } from "@/components/form-alert";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import type { PushDevice } from "@/features/push/device";
import { usePush, type DeviceChange, type PushController } from "@/features/push/use-push";
import { useErrorMessage } from "@/lib/use-error-message";

export function PushSettings() {
  const t = useTranslations("push");
  const errorMessage = useErrorMessage();
  const push = usePush();
  const [testResult, setTestResult] = useState<string | null>(null);

  const thisDevice = push.server?.subscriptions.find((device) => device.id === push.currentId) ?? null;
  const others = push.server?.subscriptions.filter((device) => device.id !== push.currentId) ?? [];

  async function sendTest(id?: string) {
    setTestResult(null);
    const summary = await push.test(id);
    if (summary) {
      const parts = [t("testResult", { delivered: summary.delivered })];
      if (summary.failed > 0) {
        parts.push(t("testFailed", { failed: summary.failed }));
      }
      if (summary.removed > 0) {
        parts.push(t("testRemoved", { removed: summary.removed }));
      }
      setTestResult(parts.join(" "));
    }
  }

  return (
    <div className="mx-auto w-full max-w-3xl px-[max(1rem,env(safe-area-inset-left))] py-6">
      <p className="eyebrow">{t("eyebrow")}</p>
      <h1 className="mt-2 text-3xl font-semibold tracking-tight">{t("title")}</h1>
      <p className="mt-3 max-w-prose text-sm text-muted-foreground">{t("intro")}</p>

      {push.loading ? (
        <p className="mt-6 text-sm text-muted-foreground" role="status">
          {t("loading")}
        </p>
      ) : (
        <div className="mt-6 grid gap-6">
          <FormAlert message={push.error && !push.subscribeFailed ? errorMessage(push.error) : null} />
          {push.server && !push.server.enabled ? (
            <Notice>{t("serverOff")}</Notice>
          ) : (
            <section aria-labelledby="push-this-device" className="border bg-card p-4">
              <h2 id="push-this-device" className="flex items-center gap-2 text-base font-semibold">
                <Smartphone aria-hidden="true" className="size-4" />
                {t("thisDevice")}
              </h2>
              <ThisDevice push={push} device={thisDevice} onTest={() => void sendTest(thisDevice?.id)} />
              {testResult ? (
                <p className="mt-3 text-sm" role="status">
                  {testResult}
                </p>
              ) : null}
            </section>
          )}

          {push.server?.enabled ? (
            <section aria-labelledby="push-other-devices" className="border bg-card p-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h2 id="push-other-devices" className="text-base font-semibold">
                  {t("otherDevices")}
                </h2>
                {push.server.subscriptions.length > 1 ? (
                  <Button variant="outline" size="sm" disabled={push.busy} onClick={() => void sendTest()}>
                    <Send aria-hidden="true" />
                    {t("testAll")}
                  </Button>
                ) : null}
              </div>
              {others.length === 0 ? (
                <p className="mt-3 text-sm text-muted-foreground">{t("noOtherDevices")}</p>
              ) : (
                <ul className="mt-3 divide-y">
                  {others.map((device) => (
                    <DeviceRow key={device.id} device={device} busy={push.busy} onChange={(change) => void push.update(device.id, change)} onRemove={() => void push.remove(device.id)} />
                  ))}
                </ul>
              )}
            </section>
          ) : null}

          <p className="flex items-start gap-2 text-xs text-muted-foreground">
            <Info aria-hidden="true" className="mt-0.5 size-3.5 shrink-0" />
            {t("privacy")}
          </p>
        </div>
      )}
    </div>
  );
}

function ThisDevice({ push, device, onTest }: { push: PushController; device: PushDevice | null; onTest: () => void }) {
  const t = useTranslations("push");
  if (push.support === "insecure") {
    return <Notice>{t("insecure")}</Notice>;
  }
  if (push.support === "ios-install") {
    return <Notice>{t("iosInstall")}</Notice>;
  }
  if (push.support === "unsupported") {
    return <Notice>{t("unsupported")}</Notice>;
  }
  if (push.permission === "denied") {
    return <Notice>{t("denied")}</Notice>;
  }
  if (!device) {
    return (
      <div className="mt-3 grid gap-3">
        <p className="text-sm text-muted-foreground">{t("inactive")}</p>
        <div>
          <Button disabled={push.busy} onClick={() => void push.enable()}>
            <BellRing aria-hidden="true" />
            {t("enable")}
          </Button>
        </div>
        {push.subscribeFailed ? <FormAlert message={t("subscribeFailed")} /> : null}
      </div>
    );
  }
  return (
    <div className="mt-3 grid gap-3">
      <p className="text-sm">
        {t("active")} <span className="text-muted-foreground">({device.label})</span>
      </p>
      <Topics device={device} busy={push.busy} onChange={(change) => void push.update(device.id, change)} />
      <div className="flex flex-wrap gap-2">
        <Button variant="outline" disabled={push.busy} onClick={onTest}>
          <Send aria-hidden="true" />
          {t("test")}
        </Button>
        <Button variant="ghost" disabled={push.busy} onClick={() => void push.disable()}>
          {t("disable")}
        </Button>
      </div>
    </div>
  );
}

function Topics({ device, busy, onChange }: { device: PushDevice; busy: boolean; onChange: (change: DeviceChange) => void }) {
  const t = useTranslations("push");
  return (
    <fieldset className="grid gap-2 text-sm">
      <legend className="sr-only">{device.label}</legend>
      <label className="flex items-center gap-2">
        <input type="checkbox" checked={device.alerts} disabled={busy} onChange={(event) => onChange({ alerts: event.target.checked })} className="accent-primary" />
        {t("topicAlerts")}
      </label>
      <label className="flex items-center gap-2">
        <input type="checkbox" checked={device.orders} disabled={busy} onChange={(event) => onChange({ orders: event.target.checked })} className="accent-primary" />
        {t("topicOrders")}
      </label>
    </fieldset>
  );
}

function DeviceRow({ device, busy, onChange, onRemove }: { device: PushDevice; busy: boolean; onChange: (change: DeviceChange) => void; onRemove: () => void }) {
  const t = useTranslations("push");
  const locale = useLocale();
  const delivered = device.lastSuccessAt
    ? t("lastSuccess", { time: new Intl.DateTimeFormat(locale, { dateStyle: "short", timeStyle: "short" }).format(new Date(device.lastSuccessAt)) })
    : t("neverDelivered");
  return (
    <li className="grid gap-2 py-3 sm:grid-cols-[1fr_auto] sm:items-start">
      <div className="grid gap-2">
        <div>
          <p className="text-sm font-medium">{device.label}</p>
          <p className="text-xs text-muted-foreground">
            {t(`services.${device.service}`)} · {delivered}
          </p>
        </div>
        <Topics device={device} busy={busy} onChange={onChange} />
      </div>
      <Button variant="ghost" size="sm" disabled={busy} onClick={onRemove} aria-label={t("remove", { label: device.label })} className="justify-self-start">
        <Trash2 aria-hidden="true" />
      </Button>
    </li>
  );
}

function Notice({ children }: { children: string }) {
  return (
    <Alert role="status" className="mt-3">
      <Info aria-hidden="true" />
      <AlertDescription>{children}</AlertDescription>
    </Alert>
  );
}
