/**
 * Square brand mark followed by the product name, as shown in every page header.
 */
import { BRAND } from "../../brand.config";

export function BrandMark() {
  return (
    <div className="flex items-center gap-3">
      <span
        aria-hidden="true"
        className="grid size-8 place-items-center border border-primary font-mono text-xs font-semibold text-primary"
      >
        {BRAND.mark}
      </span>
      <span className="text-base font-semibold tracking-tight">{BRAND.name}</span>
    </div>
  );
}
