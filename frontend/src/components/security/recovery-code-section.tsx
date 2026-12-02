"use client";

/**
 * Recovery codes: how many are left, and creating a new set. New codes replace all old ones at
 * once, so the page asks before doing it and then shows the new codes exactly once.
 */
import { LifeBuoy } from "lucide-react";
import { useTranslations } from "next-intl";
import { useState } from "react";
import { RecoveryCodes } from "@/components/auth/recovery-codes";
import { FormAlert } from "@/components/form-alert";
import { Button } from "@/components/ui/button";
import { apiRequest } from "@/lib/api";
import type { RecoveryCodeList, RecoveryCodeStatus } from "@/lib/api-types";
import { API, FEW_RECOVERY_CODES_LEFT } from "@/lib/constants";
import { useLoaded } from "./use-loaded";

async function loadUnused(): Promise<number> {
  return (await apiRequest<RecoveryCodeStatus>("GET", API.accountRecoveryCodes)).unused;
}

export function RecoveryCodeSection() {
  const t = useTranslations("security.recoveryCodes");
  const { data: unused, error, working, reload, run } = useLoaded(loadUnused);
  const [confirming, setConfirming] = useState(false);
  const [newCodes, setNewCodes] = useState<string[] | null>(null);

  async function renew() {
    setConfirming(false);
    await run(async () => {
      setNewCodes((await apiRequest<RecoveryCodeList>("POST", API.accountRecoveryCodes)).recoveryCodes);
    });
  }

  function saved() {
    setNewCodes(null);
    reload();
  }

  return (
    <section aria-labelledby="security-recovery" className="border bg-card p-4">
      <h2 id="security-recovery" className="flex items-center gap-2 text-base font-semibold">
        <LifeBuoy aria-hidden="true" className="size-4" />
        {t("title")}
      </h2>
      <p className="mt-1 text-sm text-muted-foreground">{t("intro")}</p>
      <div className="mt-3 grid gap-3">
        <FormAlert message={error} />
        {newCodes ? (
          <RecoveryCodes codes={newCodes} onContinue={saved} continueLabel={t("done")} />
        ) : (
          <>
            <p role="status" className="text-sm">
              {unused !== null ? t("unused", { count: unused }) : error ? null : t("loading")}
            </p>
            {unused !== null && unused <= FEW_RECOVERY_CODES_LEFT ? (
              <p className="text-sm text-muted-foreground">{t("fewLeft")}</p>
            ) : null}
            {confirming ? (
              <div className="grid gap-3 border-t pt-3">
                <p className="text-sm leading-relaxed">{t("confirmQuestion")}</p>
                <div className="flex flex-wrap gap-2">
                  <Button type="button" onClick={() => void renew()} disabled={working} aria-busy={working}>
                    {t("confirmRenew")}
                  </Button>
                  <Button type="button" variant="outline" onClick={() => setConfirming(false)} disabled={working}>
                    {t("cancel")}
                  </Button>
                </div>
              </div>
            ) : (
              <Button type="button" variant="outline" onClick={() => setConfirming(true)} disabled={working} className="justify-self-start">
                {t("renew")}
              </Button>
            )}
          </>
        )}
      </div>
    </section>
  );
}
