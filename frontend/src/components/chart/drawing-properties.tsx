"use client";

/**
 * Floating bar for the selected drawing: colour, line width and style, text, the levels of a
 * Fibonacci tool, lock, duplicate and delete.
 */
import { BellPlus, Copy, ListOrdered, Lock, Trash2, Type, Unlock } from "lucide-react";
import { useTranslations } from "next-intl";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { hasFibLevels } from "@/features/drawings/fib-levels";
import type { Drawing, LineStyleName } from "@/features/drawings/types";
import { cn } from "@/lib/utils";
import { FibLevelsDialog } from "./fib-levels-dialog";

type DrawingPropertiesProps = {
  drawing: Drawing;
  onChange: (drawing: Drawing) => void;
  onEditText: () => void;
  onDuplicate: () => void;
  onDelete: () => void;
  /** Creates a price alert at this drawing's level (lines and labels that mark one price). */
  onCreateAlert?: () => void;
};

const LINE_STYLES: LineStyleName[] = ["solid", "dashed", "dotted"];

export function DrawingProperties({ drawing, onChange, onEditText, onDuplicate, onDelete, onCreateAlert }: DrawingPropertiesProps) {
  const t = useTranslations("drawings");
  const name = t(`tools.${drawing.kind}`);
  const setStyle = (patch: Partial<Drawing["style"]>) => onChange({ ...drawing, style: { ...drawing.style, ...patch } });
  const [levelsOpen, setLevelsOpen] = useState(false);

  return (
    <div
      role="toolbar"
      aria-label={t("properties", { name })}
      className="absolute bottom-9 left-1/2 z-30 flex max-w-[calc(100%-1rem)] -translate-x-1/2 items-center gap-1 overflow-x-auto border bg-card/95 px-2 py-1 shadow-lg backdrop-blur"
    >
      <span className="hidden px-1 font-mono text-xs text-muted-foreground sm:inline">{name}</span>
      <ColorInput key={drawing.style.color} label={t("color")} value={drawing.style.color} disabled={drawing.locked} onCommit={(color) => setStyle({ color })} />
      <select
        aria-label={t("width")}
        value={drawing.style.width}
        disabled={drawing.locked}
        onChange={(event) => setStyle({ width: Number(event.target.value) })}
        className="h-7 border border-input bg-field px-1 font-mono text-xs"
      >
        {[1, 2, 3, 4].map((width) => (
          <option key={width} value={width}>
            {width} px
          </option>
        ))}
      </select>
      <select
        aria-label={t("lineStyle")}
        value={drawing.style.lineStyle}
        disabled={drawing.locked}
        onChange={(event) => setStyle({ lineStyle: event.target.value as LineStyleName })}
        className="h-7 border border-input bg-field px-1 text-xs"
      >
        {LINE_STYLES.map((style) => (
          <option key={style} value={style}>
            {t(`lineStyles.${style}`)}
          </option>
        ))}
      </select>
      <PropertyButton label={t("editText")} onClick={onEditText} disabled={drawing.locked}>
        <Type />
      </PropertyButton>
      {hasFibLevels(drawing.kind) ? (
        <PropertyButton label={t("levels")} onClick={() => setLevelsOpen(true)} disabled={drawing.locked}>
          <ListOrdered />
        </PropertyButton>
      ) : null}
      <PropertyButton label={drawing.locked ? t("unlock") : t("lock")} pressed={drawing.locked} onClick={() => onChange({ ...drawing, locked: !drawing.locked })}>
        {drawing.locked ? <Lock /> : <Unlock />}
      </PropertyButton>
      {onCreateAlert ? (
        <PropertyButton label={t("createAlert")} onClick={onCreateAlert}>
          <BellPlus />
        </PropertyButton>
      ) : null}
      <PropertyButton label={t("duplicate")} onClick={onDuplicate}>
        <Copy />
      </PropertyButton>
      <PropertyButton label={t("delete")} onClick={onDelete} className="hover:text-destructive">
        <Trash2 />
      </PropertyButton>
      {hasFibLevels(drawing.kind) ? (
        <FibLevelsDialog
          drawing={drawing}
          open={levelsOpen}
          onClose={() => setLevelsOpen(false)}
          onSave={(next) => {
            onChange(next);
            setLevelsOpen(false);
          }}
        />
      ) : null}
    </div>
  );
}

/**
 * Colour picker that reports only the final choice (the native "change" event), not every step
 * while the picker is dragged; each report becomes one undo step and one save.
 */
function ColorInput({ label, value, disabled, onCommit }: { label: string; value: string; disabled: boolean; onCommit: (color: string) => void }) {
  const ref = useRef<HTMLInputElement>(null);
  const commitRef = useRef(onCommit);
  useEffect(() => {
    commitRef.current = onCommit;
  }, [onCommit]);
  useEffect(() => {
    const input = ref.current;
    if (!input) return;
    const handle = () => commitRef.current(input.value);
    input.addEventListener("change", handle);
    return () => input.removeEventListener("change", handle);
  }, []);
  return (
    <input
      ref={ref}
      type="color"
      aria-label={label}
      defaultValue={value}
      disabled={disabled}
      className="h-7 w-9 cursor-pointer border border-input bg-field p-0.5 disabled:cursor-not-allowed"
    />
  );
}

type PropertyButtonProps = { label: string; pressed?: boolean; disabled?: boolean; onClick: () => void; className?: string; children: ReactNode };

function PropertyButton({ label, pressed, disabled, onClick, className, children }: PropertyButtonProps) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      aria-pressed={pressed}
      disabled={disabled}
      onClick={onClick}
      className={cn(
        "grid size-7 place-items-center text-muted-foreground hover:bg-accent hover:text-foreground disabled:opacity-30 [&_svg]:size-4",
        pressed && "text-primary",
        className,
      )}
    >
      {children}
    </button>
  );
}
