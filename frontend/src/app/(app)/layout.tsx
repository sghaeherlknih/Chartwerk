/**
 * Layout of the signed-in app. It renders only for a valid session whose start password has been
 * replaced; everybody else is redirected. (The backend enforces the same rules on every request.)
 */
import { redirect } from "next/navigation";
import type { ReactNode } from "react";
import { AppHeader } from "@/components/app/app-header";
import { SessionProvider } from "@/components/session-provider";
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
      <div className="flex min-h-full flex-col">
        <AppHeader />
        <main className="flex-1 px-[max(1rem,env(safe-area-inset-left))] py-8">
          <div className="mx-auto max-w-7xl">{children}</div>
        </main>
      </div>
    </SessionProvider>
  );
}
