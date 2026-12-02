"use client";

/**
 * Active sessions of the account: where it is signed in right now, and ending a session on another
 * device (one at a time, or all others at once).
 */
import { MonitorSmartphone } from "lucide-react";
import { useFormatter, useTranslations } from "next-intl";
import { useState } from "react";
import { FormAlert } from "@/components/form-alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { apiRequest } from "@/lib/api";
import type { AccountSession, AccountSessionList } from "@/lib/api-types";
import { API } from "@/lib/constants";
import { deviceLabel } from "@/lib/device-label";
import { useLoaded } from "./use-loaded";

async function loadSessions(): Promise<AccountSession[]> {
  return (await apiRequest<AccountSessionList>("GET", API.accountSessions)).items;
}

export function SessionSection() {
  const t = useTranslations("security");
  const format = useFormatter();
  const { data: sessions, error, working, reload, run } = useLoaded(loadSessions);
  const [notice, setNotice] = useState<string | null>(null);

  function describe(session: AccountSession): string {
    const label = deviceLabel(session.device);
    return t("sessions.device", {
      browser: t(`devices.browser.${label.browser}`),
      system: t(`devices.system.${label.system}`),
    });
  }

  async function end(session: AccountSession) {
    setNotice(null);
    if (await run(() => apiRequest<void>("DELETE", `${API.accountSessions}/${encodeURIComponent(session.id)}`))) {
      setNotice(t("sessions.ended", { device: describe(session) }));
      reload();
    }
  }

  async function endOthers() {
    setNotice(null);
    let revoked = 0;
    const done = await run(async () => {
      revoked = (await apiRequest<{ revoked: number }>("POST", API.accountRevokeOtherSessions)).revoked;
    });
    if (done) {
      setNotice(t("sessions.endedOthers", { count: revoked }));
      reload();
    }
  }

  const others = sessions?.filter((session) => !session.current).length ?? 0;
  const dateTime = (value: string) => format.dateTime(new Date(value), { dateStyle: "medium", timeStyle: "short" });

  return (
    <section aria-labelledby="security-sessions" className="border bg-card p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="security-sessions" className="flex items-center gap-2 text-base font-semibold">
          <MonitorSmartphone aria-hidden="true" className="size-4" />
          {t("sessions.title")}
        </h2>
        {others > 1 ? (
          <Button type="button" variant="outline" size="sm" onClick={() => void endOthers()} disabled={working}>
            {t("sessions.endOthers")}
          </Button>
        ) : null}
      </div>
      <p className="mt-1 text-sm text-muted-foreground">{t("sessions.intro")}</p>
      <div className="mt-3 grid gap-3">
        <FormAlert message={error} />
        <p role="status" aria-live="polite" className="text-sm text-market-up empty:hidden">
          {notice}
        </p>
        {sessions === null ? (
          error ? null : (
            <p role="status" className="text-sm text-muted-foreground">
              {t("sessions.loading")}
            </p>
          )
        ) : (
          <ul className="divide-y border-y">
            {sessions.map((session) => (
              <li key={session.id} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 py-3">
                <div className="grid min-w-0 gap-1">
                  <span className="font-medium">{describe(session)}</span>
                  <span className="font-mono text-xs text-muted-foreground">
                    {t("sessions.signedInSince", { date: dateTime(session.createdAt) })}
                    {" · "}
                    {t("sessions.lastSeen", { date: dateTime(session.lastSeenAt) })}
                  </span>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  {session.verified ? null : <Badge variant="secondary">{t("sessions.pending")}</Badge>}
                  {session.current ? (
                    <Badge variant="outline" className="font-mono uppercase tracking-widest">
                      {t("sessions.current")}
                    </Badge>
                  ) : (
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => void end(session)}
                      disabled={working}
                      aria-label={t("sessions.endFor", { device: describe(session) })}
                    >
                      {t("sessions.end")}
                    </Button>
                  )}
                </div>
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  );
}
