"use client";

/**
 * Second sign-in step, shown once the password was accepted: enroll the first passkey, confirm
 * with the enrolled one, or use a recovery code. It only drives the flow; what the account may do
 * is decided and enforced by the backend.
 */
import { ArrowRight, Fingerprint, LogOut } from "lucide-react";
import { useRouter } from "next/navigation";
import { useTranslations } from "next-intl";
import { useState, type FormEvent } from "react";
import { FormAlert } from "@/components/form-alert";
import { FormField } from "@/components/form-field";
import { Button } from "@/components/ui/button";
import { apiRequest, setCsrfToken } from "@/lib/api";
import type { SecondFactor, SessionResponse } from "@/lib/api-types";
import { API, RECOVERY_CODE_INPUT_MAX_LENGTH, ROUTES } from "@/lib/constants";
import { confirmWithPasskey, enrollPasskey, nextRouteFor, redeemRecoveryCode } from "@/lib/passkeys";
import { useErrorMessage } from "@/lib/use-error-message";
import { RecoveryCodes } from "./recovery-codes";

type SecondStepProps = {
  username: string;
  secondFactor: Exclude<SecondFactor, "complete">;
  csrfToken: string;
};

export function SecondStep({ username, secondFactor, csrfToken }: SecondStepProps) {
  const t = useTranslations("secondStep");
  const errorMessage = useErrorMessage();
  const router = useRouter();
  const [working, setWorking] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  const [enteringCode, setEnteringCode] = useState(false);
  const [enrolled, setEnrolled] = useState<{ codes: string[]; session: SessionResponse } | null>(null);

  /** Runs one attempt at a time; a failure shows its translated message. */
  async function attempt(action: () => Promise<void>) {
    if (working) {
      return;
    }
    setMessage(null);
    setWorking(true);
    // The page was rendered on the server: hand the session's token to the API client first.
    setCsrfToken(csrfToken);
    try {
      await action();
    } catch (error) {
      setMessage(errorMessage(error));
      setWorking(false);
    }
  }

  function moveOn(session: SessionResponse) {
    router.replace(nextRouteFor(session));
    router.refresh();
  }

  function enroll() {
    return attempt(async () => {
      const enrollment = await enrollPasskey();
      // The sign-in is complete, but the user sees the codes first.
      setEnrolled({ codes: enrollment.recoveryCodes, session: enrollment.session });
      setWorking(false);
    });
  }

  function confirm() {
    return attempt(async () => moveOn(await confirmWithPasskey()));
  }

  function submitCode(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const code = String(new FormData(event.currentTarget).get("recoveryCode") ?? "");
    return attempt(async () => moveOn(await redeemRecoveryCode(code)));
  }

  async function signOut() {
    setWorking(true);
    setCsrfToken(csrfToken);
    try {
      await apiRequest("POST", API.logout);
    } catch (error) {
      // The unfinished sign-in expires on its own within minutes.
      console.warn("Sign-out request failed", error);
    } finally {
      setCsrfToken(null);
      router.replace(ROUTES.login);
      router.refresh();
    }
  }

  if (enrolled) {
    return <RecoveryCodes codes={enrolled.codes} onContinue={() => moveOn(enrolled.session)} />;
  }

  return (
    <div className="grid gap-6">
      <p className="text-sm text-muted-foreground">{t("signedInAs", { username })}</p>
      <p className="leading-relaxed">{secondFactor === "enroll" ? t("enrollIntro") : t("verifyIntro")}</p>
      <FormAlert message={message} />

      {enteringCode ? (
        <form onSubmit={submitCode} noValidate className="grid gap-4">
          <FormField
            id="recoveryCode"
            label={t("recoveryLabel")}
            hint={t("recoveryHint")}
            autoComplete="one-time-code"
            autoCapitalize="characters"
            spellCheck={false}
            required
            maxLength={RECOVERY_CODE_INPUT_MAX_LENGTH}
            className="font-mono tracking-wide"
          />
          <Button type="submit" disabled={working} aria-busy={working} className="h-11 justify-between">
            <span>{working ? t("working") : t("recoverySubmit")}</span>
            <ArrowRight aria-hidden="true" />
          </Button>
          <Button type="button" variant="outline" onClick={() => setEnteringCode(false)} disabled={working}>
            {t("recoveryBack")}
          </Button>
        </form>
      ) : (
        <div className="grid gap-3">
          <Button
            type="button"
            onClick={() => void (secondFactor === "enroll" ? enroll() : confirm())}
            disabled={working}
            aria-busy={working}
            className="h-11 justify-between"
          >
            <span className="flex items-center gap-2">
              <Fingerprint aria-hidden="true" />
              {working ? t("working") : secondFactor === "enroll" ? t("enrollSubmit") : t("verifySubmit")}
            </span>
            <ArrowRight aria-hidden="true" />
          </Button>
          {secondFactor === "verify" ? (
            <Button type="button" variant="outline" onClick={() => setEnteringCode(true)} disabled={working}>
              {t("useRecoveryCode")}
            </Button>
          ) : null}
        </div>
      )}

      <Button type="button" variant="ghost" onClick={() => void signOut()} disabled={working} className="justify-self-start">
        <LogOut aria-hidden="true" />
        {t("signOut")}
      </Button>
    </div>
  );
}
