"use client";

/**
 * Vertical tool column on the left of the chart: cursor, drawing tools by group, magnet,
 * show/hide, undo/redo and "delete all". It scrolls when the chart is short (phones).
 */
import {
  ArrowUpRight,
  Brush,
  Circle,
  Eye,
  EyeOff,
  GitFork,
  Magnet,
  Minus,
  MousePointer2,
  MoveDiagonal2,
  MoveRight,
  MoveUpRight,
  Percent,
  Redo2,
  Rows3,
  Ruler,
  SeparatorVertical,
  Slash,
  Square,
  Trash2,
  TrendingDown,
  TrendingUp,
  Type,
  Undo2,
  type LucideIcon,
} from "lucide-react";
import { useTranslations } from "next-intl";
import type { ReactNode } from "react";
import { TOOL_GROUPS, type DrawingKind } from "@/features/drawings/types";
import { cn } from "@/lib/utils";

export const TOOL_ICONS: Record<DrawingKind, LucideIcon> = {
  trendLine: Slash,
  ray: MoveUpRight,
  extendedLine: MoveDiagonal2,
  arrow: ArrowUpRight,
  horizontalLine: Minus,
  horizontalRay: MoveRight,
  verticalLine: SeparatorVertical,
  parallelChannel: Rows3,
  pitchfork: GitFork,
  fibRetracement: Percent,
  rectangle: Square,
  ellipse: Circle,
  brush: Brush,
  text: Type,
  measure: Ruler,
  longPosition: TrendingUp,
  shortPosition: TrendingDown,
};

type DrawingToolbarProps = {
  tool: DrawingKind | null;
  magnet: boolean;
  hidden: boolean;
  canUndo: boolean;
  canRedo: boolean;
  hasDrawings: boolean;
  onToolChange: (tool: DrawingKind | null) => void;
  onMagnetChange: (magnet: boolean) => void;
  onHiddenChange: (hidden: boolean) => void;
  onUndo: () => void;
  onRedo: () => void;
  onClearAll: () => void;
};

export function DrawingToolbar(props: DrawingToolbarProps) {
  const t = useTranslations("drawings");
  return (
    <div role="toolbar" aria-orientation="vertical" aria-label={t("toolbar")} className="flex w-10 shrink-0 flex-col items-center gap-0.5 overflow-y-auto border-r py-1 [scrollbar-width:none]">
      <ToolButton label={t("cursor")} pressed={props.tool === null} onClick={() => props.onToolChange(null)}>
        <MousePointer2 />
      </ToolButton>
      {TOOL_GROUPS.map((group) => (
        <div key={group.key} role="group" aria-label={t(`groups.${group.key}`)} className="flex flex-col items-center gap-0.5 border-t pt-0.5">
          {group.kinds.map((kind) => {
            const Icon = TOOL_ICONS[kind];
            return (
              <ToolButton key={kind} label={t(`tools.${kind}`)} pressed={props.tool === kind} onClick={() => props.onToolChange(props.tool === kind ? null : kind)}>
                <Icon />
              </ToolButton>
            );
          })}
        </div>
      ))}
      <div className="flex flex-col items-center gap-0.5 border-t pt-0.5">
        <ToolButton label={t("magnet")} pressed={props.magnet} onClick={() => props.onMagnetChange(!props.magnet)}>
          <Magnet />
        </ToolButton>
        <ToolButton label={props.hidden ? t("showAll") : t("hideAll")} pressed={props.hidden} onClick={() => props.onHiddenChange(!props.hidden)}>
          {props.hidden ? <EyeOff /> : <Eye />}
        </ToolButton>
        <ToolButton label={t("undo")} disabled={!props.canUndo} onClick={props.onUndo}>
          <Undo2 />
        </ToolButton>
        <ToolButton label={t("redo")} disabled={!props.canRedo} onClick={props.onRedo}>
          <Redo2 />
        </ToolButton>
        <ToolButton label={t("clearAll")} disabled={!props.hasDrawings} onClick={props.onClearAll}>
          <Trash2 />
        </ToolButton>
      </div>
    </div>
  );
}

type ToolButtonProps = { label: string; pressed?: boolean; disabled?: boolean; onClick: () => void; children: ReactNode };

function ToolButton({ label, pressed, disabled, onClick, children }: ToolButtonProps) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      aria-pressed={pressed}
      disabled={disabled}
      onClick={onClick}
      className={cn(
        "grid size-8 shrink-0 place-items-center text-muted-foreground transition-colors hover:bg-accent hover:text-foreground disabled:opacity-30 [&_svg]:size-4",
        pressed && "bg-accent text-primary",
      )}
    >
      {children}
    </button>
  );
}
