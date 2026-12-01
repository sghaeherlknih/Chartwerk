"use client";

/**
 * Dialog in which an administrator creates an account with a start password.
 */
import { useTranslations } from "next-intl";
import { useState, type FormEvent } from "react";
import { FormAlert } from "@/components/form-alert";
import { FormField } from "@/components/form-field";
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
import type { ManagedUser, Role } from "@/lib/api-types";
import { API, ROLE_ADMIN, ROLE_USER, USERNAME_MAX_LENGTH } from "@/lib/constants";
import { generatePassword } from "@/lib/password";
import { useErrorMessage, useFieldErrorMessage } from "@/lib/use-error-message";
import { StartPasswordInput } from "./password-input";

type CreateUserDialogProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onCreated: (user: ManagedUser) => void;
};

export function CreateUserDialog({ open, onOpenChange, onCreated }: CreateUserDialogProps) {
  const t = useTranslations("users");
  const tNav = useTranslations("nav");
  const errorMessage = useErrorMessage();
  const fieldError = useFieldErrorMessage();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState(() => generatePassword());
  const [role, setRole] = useState<Role>(ROLE_USER);
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  const [fields, setFields] = useState<FieldIssues>({});

  function reset() {
    setUsername("");
    setPassword(generatePassword());
    setRole(ROLE_USER);
    setMessage(null);
    setFields({});
  }

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setPending(true);
    setMessage(null);
    setFields({});
    try {
      const user = await apiRequest<ManagedUser>("POST", API.users, { username, password, role });
      onCreated(user);
      reset();
      onOpenChange(false);
    } catch (error) {
      setMessage(errorMessage(error));
      setFields(fieldIssuesOf(error));
    } finally {
      setPending(false);
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          reset();
        }
        onOpenChange(next);
      }}
    >
      <DialogContent className="sm:max-w-md">
        <form onSubmit={onSubmit} noValidate className="grid gap-6">
          <DialogHeader>
            <DialogTitle>{t("createTitle")}</DialogTitle>
            <DialogDescription>{t("createDescription")}</DialogDescription>
          </DialogHeader>
          <FormAlert message={message} />
          <FormField
            id="newUsername"
            label={t("fieldUsername")}
            value={username}
            onChange={(event) => setUsername(event.target.value)}
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            maxLength={USERNAME_MAX_LENGTH}
            required
            error={fieldError(fields.username)}
          />
          <StartPasswordInput value={password} onChange={setPassword} error={fieldError(fields.password)} />
          <div className="grid gap-2">
            <label htmlFor="newRole" className="eyebrow">
              {t("fieldRole")}
            </label>
            <select
              id="newRole"
              value={role}
              onChange={(event) => setRole(event.target.value as Role)}
              className="h-12 border border-input bg-field px-4 text-base focus-visible:outline-2 focus-visible:outline-ring"
            >
              <option value={ROLE_USER}>{tNav("roleUser")}</option>
              <option value={ROLE_ADMIN}>{tNav("roleAdmin")}</option>
            </select>
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t("cancel")}
            </Button>
            <Button type="submit" disabled={pending} aria-busy={pending}>
              {pending ? t("saving") : t("createSubmit")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
