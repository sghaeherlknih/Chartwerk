/**
 * The service worker script (/sw.js?locale=de). It shows push notifications in the user's
 * language; the texts are embedded here so the worker needs no further requests.
 *
 * It is reachable without a session (the proxy skips it): browsers re-fetch the script for
 * updates on their own, and it contains nothing but public UI texts.
 */
import { serviceWorkerSource } from "@/features/push/service-worker";
import { workerMessages } from "@/features/push/worker-messages";
import { DEFAULT_LOCALE, isSupportedLocale } from "@/i18n/locale";
import { loadMessages } from "@/i18n/messages";

export async function GET(request: Request): Promise<Response> {
  const requested = new URL(request.url).searchParams.get("locale");
  const locale = isSupportedLocale(requested) ? requested : DEFAULT_LOCALE;
  const source = serviceWorkerSource(workerMessages(await loadMessages(locale)), locale);
  return new Response(source, {
    headers: {
      "Content-Type": "text/javascript; charset=utf-8",
      // Browsers check for a new worker on every visit; never serve a stale one.
      "Cache-Control": "no-cache",
    },
  });
}
