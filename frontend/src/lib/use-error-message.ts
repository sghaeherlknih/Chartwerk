"use client";

/**
 * Turns errors from the API client into translated texts. Backend codes such as
 * "auth.invalid_credentials" map to the keys under "errors" in the locale files.
 */
import { useTranslations } from "next-intl";
import { useCallback } from "react";
import { ApiError } from "./api";

export function useErrorMessage(): (error: unknown) => string {
  const t = useTranslations("errors");
  return useCallback(
    (error: unknown) => {
      if (error instanceof ApiError && t.has(error.code)) {
        return t(error.code);
      }
      if (!(error instanceof ApiError)) {
        console.error("Unexpected client error", error);
      }
      return t("unexpected");
    },
    [t],
  );
}

/** Returns the translated text for a field issue code, or undefined when there is none. */
export function useFieldErrorMessage(): (code: string | undefined) => string | undefined {
  const t = useTranslations("fieldErrors");
  return useCallback((code: string | undefined) => (code && t.has(code) ? t(code) : undefined), [t]);
}
