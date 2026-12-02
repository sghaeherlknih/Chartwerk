/**
 * Layout of the signed-in app. It renders only for a valid session that passed the passkey step
 * and whose start password has been replaced; everybody else is redirected. (The backend enforces
 * the same rules on every request.)
 *
 * The app fills the viewport: the header stays on top and each page decides how to use the space
 * below (the chart fills it, other pages scroll inside it).
 */
import { redirect } from "next/navigation";
import { getTranslations } from "next-intl/server";
import type { ReactNode } from "react";
import { AlertToasts } from "@/components/alerts/alert-toasts";
import { PaperToasts } from "@/components/paper/paper-toasts";
import { AppHeader } from "@/components/app/app-header";
import { SessionProvider } from "@/components/session-provider";
import { AlertsProvider } from "@/features/alerts/alerts-provider";
import { PreferencesSync } from "@/features/chart/preferences-sync";
import { PaperProvider } from "@/features/paper/paper-provider";
import { PushSync } from "@/features/push/push-sync";
import { ScriptsProvider } from "@/features/script/scripts-provider";
import { getSession } from "@/lib/api.server";
import { ROUTES } from "@/lib/constants";
import { nextRouteFor } from "@/lib/passkeys";

export default async function AppLayout({ children }: Readonly<{ children: ReactNode }>) {
  const session = await getSession();
  if (!session) {
    redirect(ROUTES.login);
  }
  if (session.secondFactor !== "complete" || session.user.mustChangePassword) {
    redirect(nextRouteFor(session));
  }
  const t = await getTranslations("nav");
  return (
    <SessionProvider session={session}>
      <AlertsProvider>
        <PaperProvider>
          <ScriptsProvider>
            <div className="flex h-full flex-col">
              {/* Keyboard users jump past the header straight to the page. */}
              <a
                href="#main"
                className="sr-only focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:z-50 focus:bg-primary focus:px-3 focus:py-2 focus:text-sm focus:font-medium focus:text-primary-foreground"
              >
                {t("skipToContent")}
              </a>
              <AppHeader />
              <main id="main" tabIndex={-1} className="flex min-h-0 flex-1 flex-col overflow-y-auto outline-none">
                {children}
              </main>
            </div>
          </ScriptsProvider>
          <AlertToasts />
          <PaperToasts />
          <PreferencesSync />
          <PushSync />
        </PaperProvider>
      </AlertsProvider>
    </SessionProvider>
  );
}
