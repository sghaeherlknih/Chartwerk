"use client";

/**
 * Password change form for the signed-in user. The backend rotates the session on success.
 */
import { useRouter } from "next/navigation";
import { useTranslations } from "next-intl";
import type { FormEvent } from "react";
import { FormAlert } from "@/components/form-alert";
import { FormField } from "@/components/form-field";
import { SubmitButton } from "@/components/submit-button";
import { apiRequest, setCsrfToken } from "@/lib/api";
import type { SessionResponse } from "@/lib/api-types";
import { API, PASSWORD_MAX_LENGTH, PASSWORD_MIN_LENGTH, ROUTES } from "@/lib/constants";
import { useFieldErrorMessage } from "@/lib/use-error-message";
import { useFormSubmit } from "./use-form-submit";

export function PasswordForm({ csrfToken }: { csrfToken: string }) {
  const t = useTranslations("password");
  const fieldError = useFieldErrorMessage();
  const router = useRouter();
  const form = useFormSubmit();

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const newPassword = String(data.get("newPassword") ?? "");
    if (newPassword !== String(data.get("confirmPassword") ?? "")) {
      form.showFieldIssues({ confirmPassword: "mismatch" });
      return;
    }
    await form.run(async () => {
      setCsrfToken(csrfToken);
      const session = await apiRequest<SessionResponse>("POST", API.password, {
        currentPassword: String(data.get("currentPassword") ?? ""),
        newPassword,
      });
      setCsrfToken(session.csrfToken);
      router.replace(ROUTES.home);
      router.refresh();
    });
  }

  return (
    <form onSubmit={onSubmit} noValidate className="grid gap-6">
      <FormAlert message={form.message} />
      <FormField
        id="currentPassword"
        label={t("current")}
        type="password"
        autoComplete="current-password"
        required
        error={fieldError(form.fields.currentPassword)}
      />
      <FormField
        id="newPassword"
        label={t("new")}
        hint={t("newHint", { min: PASSWORD_MIN_LENGTH })}
        type="password"
        autoComplete="new-password"
        required
        minLength={PASSWORD_MIN_LENGTH}
        maxLength={PASSWORD_MAX_LENGTH}
        error={fieldError(form.fields.newPassword)}
      />
      <FormField
        id="confirmPassword"
        label={t("confirm")}
        type="password"
        autoComplete="new-password"
        required
        error={fieldError(form.fields.confirmPassword)}
      />
      <SubmitButton label={t("submit")} pendingLabel={t("submitting")} pending={form.pending} />
    </form>
  );
}
