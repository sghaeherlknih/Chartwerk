/**
 * Second sign-in step. The password alone opens only this page: here the user enrolls the first
 * passkey or confirms the sign-in with one (or a recovery code). Complete sessions go straight on.
 */
import { redirect } from "next/navigation";
import { getTranslations } from "next-intl/server";
import { AuthCard } from "@/components/auth/auth-card";
import { SecondStep } from "@/components/auth/second-step";
import { getSession } from "@/lib/api.server";
import { ROUTES } from "@/lib/constants";
import { nextRouteFor } from "@/lib/passkeys";

export default async function PasskeyPage() {
  const session = await getSession();
  if (!session) {
    redirect(ROUTES.login);
  }
  if (session.secondFactor === "complete") {
    redirect(nextRouteFor(session));
  }
  const t = await getTranslations("secondStep");
  const enroll = session.secondFactor === "enroll";
  return (
    <AuthCard eyebrow={t("eyebrow")} title={enroll ? t("enrollTitle") : t("verifyTitle")} note={t("note")}>
      <SecondStep username={session.user.username} secondFactor={session.secondFactor} csrfToken={session.csrfToken} />
    </AuthCard>
  );
}
