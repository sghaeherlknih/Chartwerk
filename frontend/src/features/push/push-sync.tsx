"use client";

/**
 * Keeps this browser's push setup current while the app is open (see syncThisDevice). Renders
 * nothing and does nothing on devices without push.
 */
import { useLocale } from "next-intl";
import { useEffect } from "react";
import { useSessionUser } from "@/components/session-provider";
import { syncThisDevice } from "./device";

export function PushSync() {
  const locale = useLocale();
  const user = useSessionUser();

  useEffect(() => {
    syncThisDevice(user.id, locale).catch((error: unknown) => {
      console.warn("Push setup could not be refreshed", error);
    });
  }, [user.id, locale]);

  return null;
}
