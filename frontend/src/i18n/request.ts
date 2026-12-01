/**
 * next-intl request configuration: decides the locale and messages for every server render.
 */
import { cookies, headers } from "next/headers";
import { getRequestConfig } from "next-intl/server";
import { LOCALE_COOKIE, resolveLocale } from "./locale";
import { loadMessages } from "./messages";

export default getRequestConfig(async () => {
  const cookieStore = await cookies();
  const headerStore = await headers();
  const locale = resolveLocale(cookieStore.get(LOCALE_COOKIE)?.value, headerStore.get("accept-language"));
  // Dates are shown in the server's time zone (TZ environment variable of the container).
  const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  return { locale, timeZone, messages: await loadMessages(locale) };
});
