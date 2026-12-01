/**
 * One-time setup page. It exists only while no account exists; afterwards it sends visitors to
 * the sign-in page.
 */
import { redirect } from "next/navigation";
import { getTranslations } from "next-intl/server";
import { AuthCard } from "@/components/auth/auth-card";
import { SetupForm } from "@/components/auth/setup-form";
import { getSetupStatus } from "@/lib/api.server";
import { ROUTES } from "@/lib/constants";

export default async function SetupPage() {
  const setup = await getSetupStatus();
  if (!setup.setupRequired) {
    redirect(ROUTES.login);
  }
  const t = await getTranslations("setup");
  return (
    <AuthCard eyebrow={t("eyebrow")} title={t("title")} note={t("note")}>
      {setup.setupEnabled ? (
        <SetupForm />
      ) : (
        <div role="status" className="grid gap-3 border border-primary/40 bg-primary/5 p-5">
          <p className="font-semibold">{t("disabledTitle")}</p>
          <p className="leading-relaxed text-muted-foreground">{t("disabledBody")}</p>
        </div>
      )}
    </AuthCard>
  );
}
