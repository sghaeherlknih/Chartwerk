/**
 * Next.js configuration.
 *
 * - `output: "standalone"` is required by the container image (deployment.md).
 * - Rewrites proxy `/api/*` and `/auth/*` to the internal Go backend. They are evaluated at build
 *   time, so `API_INTERNAL_URL` must be passed as a build argument (deployment.md).
 * - Security headers apply to every response the frontend serves.
 */
import type { NextConfig } from "next";
import createNextIntlPlugin from "next-intl/plugin";

/** Backend address for `next dev` when no internal URL is configured. */
const LOCAL_BACKEND_URL = "http://localhost:3100";

/** Path prefixes the browser uses for backend calls; everything else is served by Next.js. */
const BACKEND_PATH_PREFIXES = ["/api", "/auth"] as const;

/**
 * Headers sent with every page and asset.
 * - nosniff: stops browsers from treating a response as a different content type.
 * - DENY framing: prevents clickjacking by embedding the app in a foreign page.
 * - same-origin referrer: chart URLs never leak to other sites.
 * - Permissions-Policy: the app needs no camera, microphone, location or payment APIs.
 */
const SECURITY_HEADERS = [
  { key: "X-Content-Type-Options", value: "nosniff" },
  { key: "X-Frame-Options", value: "DENY" },
  { key: "Referrer-Policy", value: "same-origin" },
  { key: "Permissions-Policy", value: "camera=(), microphone=(), geolocation=(), payment=()" },
];

/** Returns the backend base URL without a trailing slash. */
function backendBaseUrl(): string {
  const configured = process.env.API_INTERNAL_URL?.trim();
  const base = configured ? configured : LOCAL_BACKEND_URL;
  return base.replace(/\/+$/, "");
}

const withNextIntl = createNextIntlPlugin("./src/i18n/request.ts");

const nextConfig: NextConfig = {
  output: "standalone",
  poweredByHeader: false,
  async rewrites() {
    const base = backendBaseUrl();
    return BACKEND_PATH_PREFIXES.map((prefix) => ({
      source: `${prefix}/:path*`,
      destination: `${base}${prefix}/:path*`,
    }));
  },
  async headers() {
    return [{ source: "/:path*", headers: SECURITY_HEADERS }];
  },
};

export default withNextIntl(nextConfig);
