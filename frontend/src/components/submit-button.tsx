/**
 * Full-width primary action of a form: label on the left, arrow on the right, as in the sign-in
 * design. Shows a pending label and blocks repeated submits while a request runs.
 */
import { ArrowRight } from "lucide-react";
import { Button } from "@/components/ui/button";

type SubmitButtonProps = {
  label: string;
  pendingLabel: string;
  pending: boolean;
};

export function SubmitButton({ label, pendingLabel, pending }: SubmitButtonProps) {
  return (
    <Button
      type="submit"
      disabled={pending}
      aria-busy={pending}
      className="h-14 w-full justify-between px-5 text-base font-semibold"
    >
      <span>{pending ? pendingLabel : label}</span>
      <ArrowRight aria-hidden="true" className="size-5" />
    </Button>
  );
}
