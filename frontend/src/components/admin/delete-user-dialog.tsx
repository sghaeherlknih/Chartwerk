"use client";

/**
 * Confirmation dialog before an account is deleted permanently.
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

type DeleteUserDialogProps = {
  user: ManagedUser | null;
  onClose: () => void;
  onDeleted: (user: ManagedUser) => void;
};

export function DeleteUserDialog({ user, onClose, onDeleted }: DeleteUserDialogProps) {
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
      await apiRequest("DELETE", `${API.users}/${encodeURIComponent(user.id)}`);
      onDeleted(user);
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
          <DialogTitle>{t("deleteTitle")}</DialogTitle>
          <DialogDescription>{t("deleteDescription", { username: user?.username ?? "" })}</DialogDescription>
        </DialogHeader>
        <FormAlert message={message} />
        <DialogFooter>
          <Button type="button" variant="outline" onClick={close}>
            {t("cancel")}
          </Button>
          <Button type="button" variant="destructive" disabled={pending} aria-busy={pending} onClick={() => void confirm()}>
            {pending ? t("saving") : t("deleteSubmit")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
