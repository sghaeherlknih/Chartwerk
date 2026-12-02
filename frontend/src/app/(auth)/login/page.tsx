/**
 * Sign-in page. Signed-in visitors go straight on; before the first account exists, visitors are
 * sent to the setup page.
 */
import { redirect } from "next/navigation";
import { getTranslations } from "next-intl/server";
import { AuthCard } from "@/components/auth/auth-card";
import { LoginForm } from "@/components/auth/login-form";
import { getSession, getSetupStatus } from "@/lib/api.server";
import { ROUTES } from "@/lib/constants";
import { nextRouteFor } from "@/lib/passkeys";

export default async function LoginPage() {
  const session = await getSession();
  if (session) {
    redirect(nextRouteFor(session));
  }
  const setup = await getSetupStatus();
  if (setup.setupRequired) {
    redirect(ROUTES.setup);
  }
  const t = await getTranslations("login");
  return (
    <AuthCard eyebrow={t("eyebrow")} title={t("title")} note={t("note")}>
      <LoginForm />
    </AuthCard>
  );
}
