/**
 * Password change page. New accounts land here, after the passkey step, until they replace their
 * start password.
 */
import Link from "next/link";
import { redirect } from "next/navigation";
import { getTranslations } from "next-intl/server";
import { AuthCard } from "@/components/auth/auth-card";
import { PasswordForm } from "@/components/auth/password-form";
import { getSession } from "@/lib/api.server";
import { ROUTES } from "@/lib/constants";

export default async function PasswordPage() {
  const session = await getSession();
  if (!session) {
    redirect(ROUTES.login);
  }
  if (session.secondFactor !== "complete") {
    redirect(ROUTES.passkey);
  }
  const t = await getTranslations("password");
  const forced = session.user.mustChangePassword;
  return (
    <AuthCard eyebrow={t("eyebrow")} title={t("title")} note={t("note")}>
      <div className="grid gap-6">
        {forced ? (
          <p role="status" className="border border-primary/40 bg-primary/5 p-4 leading-relaxed">
            {t("forcedNotice")}
          </p>
        ) : (
          <Link href={ROUTES.home} className="font-mono text-sm text-muted-foreground underline-offset-4 hover:underline">
            ← {t("back")}
          </Link>
        )}
        <PasswordForm csrfToken={session.csrfToken} />
      </div>
    </AuthCard>
  );
}
