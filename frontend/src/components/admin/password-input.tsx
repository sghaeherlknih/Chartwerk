"use client";

/**
 * Start-password input for administrators: visible text, a generator and a copy button, so the
 * password can be passed on to the new user.
 */
import { Check, Copy, RefreshCw } from "lucide-react";
import { useTranslations } from "next-intl";
import { useState } from "react";
import { FormField } from "@/components/form-field";
import { Button } from "@/components/ui/button";
import { PASSWORD_MAX_LENGTH, PASSWORD_MIN_LENGTH } from "@/lib/constants";
import { generatePassword } from "@/lib/password";

type PasswordInputProps = {
  value: string;
  onChange: (value: string) => void;
  error?: string;
};

export function StartPasswordInput({ value, onChange, error }: PasswordInputProps) {
  const t = useTranslations("users");
  const tErrors = useTranslations("fieldErrors");
  const [copied, setCopied] = useState(false);

  async function copy() {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
    } catch (copyError) {
      // Some browsers refuse clipboard access; the password stays visible for manual copying.
      console.warn("Clipboard write refused", copyError);
    }
  }

  return (
    <div className="grid gap-2">
      <FormField
        id="startPassword"
        label={t("fieldPassword")}
        value={value}
        onChange={(event) => {
          setCopied(false);
          onChange(event.target.value);
        }}
        autoComplete="off"
        spellCheck={false}
        className="font-mono"
        minLength={PASSWORD_MIN_LENGTH}
        maxLength={PASSWORD_MAX_LENGTH}
        required
        hint={tErrors("passwordTooShort", { min: PASSWORD_MIN_LENGTH })}
        error={error}
      />
      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            setCopied(false);
            onChange(generatePassword());
          }}
        >
          <RefreshCw aria-hidden="true" />
          {t("generate")}
        </Button>
        <Button type="button" variant="outline" size="sm" disabled={!value} onClick={() => void copy()}>
          {copied ? <Check aria-hidden="true" /> : <Copy aria-hidden="true" />}
          {copied ? t("copied") : t("copy")}
        </Button>
      </div>
    </div>
  );
}
