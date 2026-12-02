"use client";

/**
 * Security page of the signed-in user: passkeys, recovery codes and active sessions.
 */
import { Info } from "lucide-react";
import { useTranslations } from "next-intl";
import { PasskeySection } from "./passkey-section";
import { RecoveryCodeSection } from "./recovery-code-section";
import { SessionSection } from "./session-section";

export function SecuritySettings() {
  const t = useTranslations("security");
  return (
    <div className="mx-auto w-full max-w-3xl px-[max(1rem,env(safe-area-inset-left))] py-6">
      <p className="eyebrow">{t("eyebrow")}</p>
      <h1 className="mt-2 text-3xl font-semibold tracking-tight">{t("title")}</h1>
      <p className="mt-3 max-w-prose text-sm text-muted-foreground">{t("intro")}</p>
      <div className="mt-6 grid gap-6">
        <PasskeySection />
        <RecoveryCodeSection />
        <SessionSection />
        <p className="flex items-start gap-2 text-xs text-muted-foreground">
          <Info aria-hidden="true" className="size-3.5 mt-0.5 shrink-0" />
          {t("addressNote")}
        </p>
      </div>
    </div>
  );
}
