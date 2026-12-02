"use client";

/**
 * Confirmation dialog before an administrator removes every passkey and recovery code of another
 * account, e.g. after a lost phone. The user is signed out and enrolls a new passkey at the next
 * sign-in.
 */
import { useTranslations } from "next-intl";
import { useState } from "react";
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
import { apiRequest } from "@/lib/api";
import type { ManagedUser } from "@/lib/api-types";
import { API } from "@/lib/constants";
import { useErrorMessage } from "@/lib/use-error-message";

type ResetPasskeysDialogProps = {
  user: ManagedUser | null;
  onClose: () => void;
  onReset: (user: ManagedUser) => void;
};

export function ResetPasskeysDialog({ user, onClose, onReset }: ResetPasskeysDialogProps) {
  const t = useTranslations("users");
  const errorMessage = useErrorMessage();
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState<string | null>(null);

  function close() {
    setMessage(null);
    onClose();
  }

  async function confirm() {
    if (!user) {
      return;
    }
    setPending(true);
    setMessage(null);
    try {
      await apiRequest("DELETE", `${API.users}/${encodeURIComponent(user.id)}/passkeys`);
      onReset(user);
      close();
    } catch (error) {
      setMessage(errorMessage(error));
    } finally {
      setPending(false);
    }
  }

  return (
    <Dialog open={user !== null} onOpenChange={(open) => (open ? undefined : close())}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t("resetPasskeysTitle")}</DialogTitle>
          <DialogDescription>{t("resetPasskeysDescription", { username: user?.username ?? "" })}</DialogDescription>
        </DialogHeader>
        <FormAlert message={message} />
        <DialogFooter>
          <Button type="button" variant="outline" onClick={close}>
            {t("cancel")}
          </Button>
          <Button type="button" variant="destructive" disabled={pending} aria-busy={pending} onClick={() => void confirm()}>
            {pending ? t("saving") : t("resetPasskeysSubmit")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
