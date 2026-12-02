"use client";

/**
 * Shows one-time recovery codes right after they were created. They exist in readable form only
 * here and only now: the backend keeps hashes. The user therefore confirms having saved them
 * before moving on.
 */
import { ArrowRight, Copy } from "lucide-react";
import { useTranslations } from "next-intl";
import { useId, useState } from "react";
import { Button } from "@/components/ui/button";

type RecoveryCodesProps = {
  codes: string[];
  /** Called once the user confirmed having saved the codes. */
  onContinue: () => void;
  continueLabel?: string;
};

export function RecoveryCodes({ codes, onContinue, continueLabel }: RecoveryCodesProps) {
  const t = useTranslations("recoveryCodes");
  const [saved, setSaved] = useState(false);
  const [copyState, setCopyState] = useState<"idle" | "copied" | "failed">("idle");
  const confirmId = useId();

  async function copyCodes() {
    try {
      await navigator.clipboard.writeText(codes.join("\n"));
      setCopyState("copied");
    } catch {
      // Clipboard access can be denied; the codes stay visible to copy by hand.
      setCopyState("failed");
    }
  }

  return (
    <div className="grid gap-5">
      <h2 className="text-lg font-semibold">{t("title")}</h2>
      <p className="text-sm leading-relaxed text-muted-foreground">{t("explanation")}</p>

      <ol aria-label={t("listLabel")} className="grid grid-cols-1 gap-x-6 gap-y-2 border bg-background p-4 sm:grid-cols-2">
        {codes.map((code) => (
          <li key={code} className="font-mono text-sm tracking-wide tabular-nums">
            {code}
          </li>
        ))}
      </ol>

      <div className="flex flex-wrap items-center gap-3">
        <Button type="button" variant="outline" onClick={() => void copyCodes()}>
          <Copy aria-hidden="true" />
          {t("copy")}
        </Button>
        <p role="status" className="text-sm text-muted-foreground">
          {copyState === "copied" ? t("copied") : null}
          {copyState === "failed" ? t("copyFailed") : null}
        </p>
      </div>

      <div className="flex items-start gap-3 border-t pt-5">
        <input
          id={confirmId}
          type="checkbox"
          checked={saved}
          onChange={(event) => setSaved(event.target.checked)}
          className="mt-0.5 size-5 shrink-0 accent-primary"
        />
        <label htmlFor={confirmId} className="text-sm leading-relaxed">
          {t("confirm")}
        </label>
      </div>

      <Button type="button" onClick={onContinue} disabled={!saved} className="h-11 justify-between">
        <span>{continueLabel ?? t("continue")}</span>
        <ArrowRight aria-hidden="true" />
      </Button>
    </div>
  );
}
