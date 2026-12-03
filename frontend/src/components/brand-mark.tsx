/**
 * Square brand mark followed by the product name, as shown in every page header. Compact, the
 * name is shown from tablet width only (phones keep it for screen readers).
 */
import { cn } from "@/lib/utils";
import { BRAND } from "../../brand.config";

export function BrandMark({ compact = false }: { compact?: boolean }) {
  return (
    <div className="flex items-center gap-3">
      <span
        aria-hidden="true"
        className="grid size-8 place-items-center border border-primary font-mono text-xs font-semibold text-primary"
      >
        {BRAND.mark}
      </span>
      <span className={cn("text-base font-semibold tracking-tight", compact && "sr-only sm:not-sr-only")}>{BRAND.name}</span>
    </div>
  );
}
