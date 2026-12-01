"use client";

/**
 * Dialog in which an administrator sets a new start password for another account.
 */
import { useTranslations } from "next-intl";
import { useState, type FormEvent } from "react";
import { FormAlert } from "@/components/form-alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { apiRequest, fieldIssuesOf, type FieldIssues } from "@/lib/api";
import type { ManagedUser } from "@/lib/api-types";
import { API } from "@/lib/constants";
import { generatePassword } from "@/lib/password";
import { useErrorMessage, useFieldErrorMessage } from "@/lib/use-error-message";
import { StartPasswordInput } from "./password-input";

type ResetPasswordDialogProps = {
  user: ManagedUser | null;
  onClose: () => void;
  onReset: (user: ManagedUser) => void;
};

export function ResetPasswordDialog({ user, onClose, onReset }: ResetPasswordDialogProps) {
  const t = useTranslations("users");
  const errorMessage = useErrorMessage();
  const fieldError = useFieldErrorMessage();
  const [password, setPassword] = useState(() => generatePassword());
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  const [fields, setFields] = useState<FieldIssues>({});

  function close() {
    setPassword(generatePassword());
    setMessage(null);
    setFields({});
    onClose();
  }

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!user) {
      return;
    }
    setPending(true);
    setMessage(null);
    setFields({});
    try {
      await apiRequest("POST", `${API.users}/${encodeURIComponent(user.id)}/password`, { password });
      onReset(user);
      close();
    } catch (error) {
      setMessage(errorMessage(error));
      setFields(fieldIssuesOf(error));
    } finally {
      setPending(false);
    }
  }

  return (
    <Dialog open={user !== null} onOpenChange={(open) => (open ? undefined : close())}>
      <DialogContent className="sm:max-w-md">
        <form onSubmit={onSubmit} noValidate className="grid gap-6">
          <DialogHeader>
            <DialogTitle>{t("resetTitle")}</DialogTitle>
            <DialogDescription>{t("resetDescription", { username: user?.username ?? "" })}</DialogDescription>
          </DialogHeader>
          <FormAlert message={message} />
          <StartPasswordInput value={password} onChange={setPassword} error={fieldError(fields.password)} />
          <DialogFooter>
            <Button type="button" variant="outline" onClick={close}>
              {t("cancel")}
            </Button>
            <Button type="submit" disabled={pending} aria-busy={pending}>
              {pending ? t("saving") : t("resetSubmit")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
