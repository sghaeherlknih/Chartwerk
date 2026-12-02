"use client";

/**
 * One-time setup form that creates the first administrator, who then enrolls a passkey.
 */
import { useRouter } from "next/navigation";
import { useTranslations } from "next-intl";
import type { FormEvent } from "react";
import { FormAlert } from "@/components/form-alert";
import { FormField } from "@/components/form-field";
import { SubmitButton } from "@/components/submit-button";
import { apiRequest, setCsrfToken } from "@/lib/api";
import type { SessionResponse } from "@/lib/api-types";
import { API, PASSWORD_MAX_LENGTH, PASSWORD_MIN_LENGTH, USERNAME_MAX_LENGTH } from "@/lib/constants";
import { nextRouteFor } from "@/lib/passkeys";
import { useFieldErrorMessage } from "@/lib/use-error-message";
import { useFormSubmit } from "./use-form-submit";

export function SetupForm() {
  const t = useTranslations("setup");
  const fieldError = useFieldErrorMessage();
  const router = useRouter();
  const form = useFormSubmit();

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const password = String(data.get("password") ?? "");
    if (password !== String(data.get("passwordConfirm") ?? "")) {
      form.showFieldIssues({ passwordConfirm: "mismatch" });
      return;
    }
    await form.run(async () => {
      const session = await apiRequest<SessionResponse>("POST", API.setup, {
        code: String(data.get("code") ?? ""),
        username: String(data.get("username") ?? ""),
        password,
      });
      setCsrfToken(session.csrfToken);
      router.replace(nextRouteFor(session));
      router.refresh();
    });
  }

  return (
    <form onSubmit={onSubmit} noValidate className="grid gap-6">
      <p className="leading-relaxed text-muted-foreground">{t("intro")}</p>
      <FormAlert message={form.message} />
      <FormField
        id="code"
        label={t("code")}
        hint={t("codeHint")}
        type="password"
        autoComplete="off"
        required
        error={fieldError(form.fields.code)}
      />
      <FormField
        id="username"
        label={t("username")}
        hint={t("usernameHint")}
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
        hint={t("passwordHint", { min: PASSWORD_MIN_LENGTH })}
        type="password"
        autoComplete="new-password"
        required
        minLength={PASSWORD_MIN_LENGTH}
        maxLength={PASSWORD_MAX_LENGTH}
        error={fieldError(form.fields.password)}
      />
      <FormField
        id="passwordConfirm"
        label={t("passwordConfirm")}
        type="password"
        autoComplete="new-password"
        required
        error={fieldError(form.fields.passwordConfirm)}
      />
      <SubmitButton label={t("submit")} pendingLabel={t("submitting")} pending={form.pending} />
    </form>
  );
}
