"use client";

/**
 * Keeps the chart settings in step across devices: on start the settings saved on the server
 * replace the local ones (the last saved state wins); later changes are saved back shortly after
 * they happen. Without saved settings the local ones are uploaded, so the first device seeds them.
 */
import { useEffect } from "react";
import { apiRequest } from "@/lib/api";
import { currentPreferences, replacePreferences, subscribePreferences } from "./preferences";

const SETTINGS_PATH = "/api/v1/settings/chart";
/** Changes within this time are saved together. */
export const SYNC_DELAY_MS = 1500;

export function PreferencesSync() {
  useEffect(() => {
    let cancelled = false;
    let ready = false;
    let saved = "";
    let timer: ReturnType<typeof setTimeout> | undefined;

    const save = () => {
      const raw = JSON.stringify(currentPreferences());
      if (raw === saved) return;
      saved = raw;
      apiRequest("PUT", SETTINGS_PATH, { data: JSON.parse(raw) as unknown }).catch((error: unknown) => {
        saved = "";
        console.warn("Chart settings could not be saved on the server", error);
      });
    };

    apiRequest<{ data: unknown }>("GET", SETTINGS_PATH).then(
      ({ data }) => {
        if (cancelled) return;
        if (data && typeof data === "object") {
          replacePreferences(data);
          saved = JSON.stringify(currentPreferences());
        } else {
          save();
        }
        ready = true;
      },
      // Without the server state nothing is uploaded, so defaults never overwrite saved settings.
      (error: unknown) => console.warn("Chart settings could not be loaded from the server", error),
    );

    const unsubscribe = subscribePreferences(() => {
      if (!ready) return;
      clearTimeout(timer);
      timer = setTimeout(save, SYNC_DELAY_MS);
    });
    return () => {
      cancelled = true;
      unsubscribe();
      clearTimeout(timer);
    };
  }, []);
  return null;
}
