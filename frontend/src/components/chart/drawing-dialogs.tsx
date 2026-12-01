"use client";

/**
 * Dialogs of the drawing tools: editing a drawing's text and confirming "delete all".
 */
import { useTranslations } from "next-intl";
import { useState, type FormEvent } from "react";
import { FormField } from "@/components/form-field";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { MAX_TEXT_LENGTH, type Drawing } from "@/features/drawings/types";

export function DrawingTextDialog({ drawing, onClose, onSave }: { drawing: Drawing | null; onClose: () => void; onSave: (text: string) => void }) {
  return (
    <Dialog open={drawing !== null} onOpenChange={(open) => (open ? undefined : onClose())}>
      <DialogContent className="sm:max-w-md">{drawing ? <TextForm key={drawing.id} initial={drawing.text} onClose={onClose} onSave={onSave} /> : null}</DialogContent>
    </Dialog>
  );
}

function TextForm({ initial, onClose, onSave }: { initial: string; onClose: () => void; onSave: (text: string) => void }) {
  const t = useTranslations("drawings");
  const [text, setText] = useState(initial);
  function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    onSave(text.trim().slice(0, MAX_TEXT_LENGTH));
  }
  return (
    <form onSubmit={onSubmit} className="grid gap-5">
      <DialogHeader>
        <DialogTitle>{t("textTitle")}</DialogTitle>
        <DialogDescription>{t("textDescription", { max: MAX_TEXT_LENGTH })}</DialogDescription>
      </DialogHeader>
      <FormField id="drawingText" label={t("textLabel")} value={text} maxLength={MAX_TEXT_LENGTH} autoFocus onChange={(event) => setText(event.target.value)} />
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t("cancel")}
        </Button>
        <Button type="submit">{t("save")}</Button>
      </DialogFooter>
    </form>
  );
}

export function ClearDrawingsDialog({ open, symbol, count, onClose, onConfirm }: { open: boolean; symbol: string; count: number; onClose: () => void; onConfirm: () => void }) {
  const t = useTranslations("drawings");
  return (
    <Dialog open={open} onOpenChange={(next) => (next ? undefined : onClose())}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t("clearTitle")}</DialogTitle>
          <DialogDescription>{t("clearDescription", { count, symbol })}</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t("cancel")}
          </Button>
          <Button type="button" variant="destructive" onClick={onConfirm}>
            {t("clearConfirm")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
