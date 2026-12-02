/**
 * Runs before every page request: adds the Content Security Policy with a fresh nonce and sends
 * visitors without a session cookie to the sign-in page.
 *
 * The cookie check is only a fast redirect for the UI. Whether a session is valid is decided by
 * the backend, which authenticates every API request itself (security.md).
 */
import { NextResponse, type NextRequest } from "next/server";
import { ROUTES, SESSION_COOKIE_NAME } from "@/lib/constants";
import { buildContentSecurityPolicy, createNonce } from "@/lib/csp";

const PUBLIC_PAGES: readonly string[] = [ROUTES.login, ROUTES.setup];
const CSP_HEADER = "Content-Security-Policy";
const NONCE_HEADER = "x-nonce";

export function proxy(request: NextRequest): NextResponse {
  const { pathname } = request.nextUrl;
  if (!PUBLIC_PAGES.includes(pathname) && !request.cookies.has(SESSION_COOKIE_NAME)) {
    return NextResponse.redirect(new URL(ROUTES.login, request.url));
  }

  const nonce = createNonce();
  const policy = buildContentSecurityPolicy(nonce, process.env.NODE_ENV === "development");
  const requestHeaders = new Headers(request.headers);
  requestHeaders.set(NONCE_HEADER, nonce);
  requestHeaders.set(CSP_HEADER, policy);

  const response = NextResponse.next({ request: { headers: requestHeaders } });
  response.headers.set(CSP_HEADER, policy);
  return response;
}

export const config = {
  matcher: [
    {
      // Pages only: backend calls, static assets, the health probe, the app manifest with its
      // icons and the service worker skip the proxy. Browsers fetch these without cookies or on
      // their own schedule, so they must not be redirected to the sign-in page.
      source:
        "/((?!api/|auth/|_next/static|_next/image|healthz|favicon.ico|icon.svg|icon-192.png|icon-512.png|icon-maskable-512.png|apple-touch-icon.png|manifest.webmanifest|sw.js).*)",
      missing: [
        { type: "header", key: "next-router-prefetch" },
        { type: "header", key: "purpose", value: "prefetch" },
      ],
    },
  ],
};
