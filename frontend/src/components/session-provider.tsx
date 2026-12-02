"use client";

/**
 * Makes the signed-in user available to client components and hands the session's CSRF token to
 * the API client, so state-changing requests carry it.
 */
import { createContext, useContext, useEffect, type ReactNode } from "react";
import { setCsrfToken } from "@/lib/api";
import type { SessionResponse, SessionUser } from "@/lib/api-types";

const SessionContext = createContext<SessionUser | null>(null);

export function SessionProvider({ session, children }: { session: SessionResponse; children: ReactNode }) {
  useEffect(() => {
    setCsrfToken(session.csrfToken);
  }, [session.csrfToken]);
  return <SessionContext.Provider value={session.user}>{children}</SessionContext.Provider>;
}

/** Returns the signed-in user, or null outside SessionProvider (e.g. in isolated tests). */
export function useOptionalSessionUser(): SessionUser | null {
  return useContext(SessionContext);
}

/** Returns the signed-in user. Must be used below SessionProvider. */
export function useSessionUser(): SessionUser {
  const user = useContext(SessionContext);
  if (!user) {
    throw new Error("useSessionUser must be used inside SessionProvider");
  }
  return user;
}
