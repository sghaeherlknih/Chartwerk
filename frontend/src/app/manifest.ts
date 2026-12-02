/**
 * Web app manifest (/manifest.webmanifest): lets phones and desktop browsers install Chartwerk
 * as an app with its own icon and window. The service worker (/sw.js) only shows push
 * notifications and caches nothing: the app needs live data, so it does not work offline.
 */
import type { MetadataRoute } from "next";
import { ROUTES } from "@/lib/constants";
import de from "../../locales/de.json";
import { BRAND } from "../../brand.config";

export default function manifest(): MetadataRoute.Manifest {
  return {
    id: ROUTES.home,
    name: BRAND.name,
    short_name: BRAND.name,
    description: de.meta.description,
    lang: "de",
    start_url: ROUTES.home,
    scope: "/",
    display: "standalone",
    orientation: "any",
    background_color: BRAND.themeColor,
    theme_color: BRAND.themeColor,
    categories: ["finance"],
    icons: [
      { src: "/icon.svg", sizes: "any", type: "image/svg+xml" },
      { src: "/icon-192.png", sizes: "192x192", type: "image/png" },
      { src: "/icon-512.png", sizes: "512x512", type: "image/png" },
      { src: "/icon-maskable-512.png", sizes: "512x512", type: "image/png", purpose: "maskable" },
    ],
    shortcuts: [
      { name: de.nav.chart, url: ROUTES.home },
      { name: de.nav.screener, url: ROUTES.screener },
    ],
  };
}
