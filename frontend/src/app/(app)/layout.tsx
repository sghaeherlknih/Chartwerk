/**
 * Layout of the signed-in app. It renders only for a valid session whose start password has been
 * replaced; everybody else is redirected. (The backend enforces the same rules on every request.)
 *
 * The app fills the viewport: the header stays on top and each page decides how to use the space
 * below (the chart fills it, other pages scroll inside it).
 */
import { redirect } from "next/navigation";
import type { ReactNode } from "react";
import { AlertToasts } from "@/components/alerts/alert-toasts";
import { PaperToasts } from "@/components/paper/paper-toasts";
import { AppHeader } from "@/components/app/app-header";
import { SessionProvider } from "@/components/session-provider";
import { AlertsProvider } from "@/features/alerts/alerts-provider";
import { PreferencesSync } from "@/features/chart/preferences-sync";
import { PaperProvider } from "@/features/paper/paper-provider";
import { ScriptsProvider } from "@/features/script/scripts-provider";
import { getSession } from "@/lib/api.server";
import { ROUTES } from "@/lib/constants";

export default async function AppLayout({ children }: Readonly<{ children: ReactNode }>) {
  const session = await getSession();
  if (!session) {
    redirect(ROUTES.login);
  }
  if (session.user.mustChangePassword) {
    redirect(ROUTES.password);
  }
  return (
    <SessionProvider session={session}>
      <AlertsProvider>
        <PaperProvider>
          <ScriptsProvider>
            <div className="flex h-full flex-col">
              <AppHeader />
              <main className="flex min-h-0 flex-1 flex-col overflow-y-auto">{children}</main>
            </div>
          </ScriptsProvider>
          <AlertToasts />
          <PaperToasts />
          <PreferencesSync />
        </PaperProvider>
      </AlertsProvider>
    </SessionProvider>
  );
}
