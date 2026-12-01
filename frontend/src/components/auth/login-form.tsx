"use client";

/**
 * Sign-in form. On success the session cookie is set by the backend; the page then moves on to
 * the workspace, or to the password page when the start password must be replaced.
 */
import { useRouter } from "next/navigation";
import { useTranslations } from "next-intl";
import type { FormEvent } from "react";
import { FormAlert } from "@/components/form-alert";
import { FormField } from "@/components/form-field";
import { SubmitButton } from "@/components/submit-button";
import { apiRequest, setCsrfToken } from "@/lib/api";
import type { SessionResponse } from "@/lib/api-types";
import { API, ROUTES, USERNAME_MAX_LENGTH } from "@/lib/constants";
import { useFieldErrorMessage } from "@/lib/use-error-message";
import { useFormSubmit } from "./use-form-submit";

export function LoginForm() {
  const t = useTranslations("login");
  const fieldError = useFieldErrorMessage();
  const router = useRouter();
  const form = useFormSubmit();

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    await form.run(async () => {
      const session = await apiRequest<SessionResponse>("POST", API.login, {
        username: String(data.get("username") ?? ""),
        password: String(data.get("password") ?? ""),
      });
      setCsrfToken(session.csrfToken);
      router.replace(session.user.mustChangePassword ? ROUTES.password : ROUTES.home);
      router.refresh();
    });
  }

  return (
    <form onSubmit={onSubmit} noValidate className="grid gap-6">
      <FormAlert message={form.message} />
      <FormField
        id="username"
        label={t("username")}
        autoComplete="username"
        autoCapitalize="none"
        spellCheck={false}
        required
        maxLength={USERNAME_MAX_LENGTH}
        error={fieldError(form.fields.username)}
      />
      <FormField
        id="password"
        label={t("password")}
        type="password"
        autoComplete="current-password"
        required
        error={fieldError(form.fields.password)}
      />
      <SubmitButton label={t("submit")} pendingLabel={t("submitting")} pending={form.pending} />
    </form>
  );
}
