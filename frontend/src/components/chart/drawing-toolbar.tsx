"use client";

/**
 * Vertical tool column on the left of the chart: cursor, one button per tool group, magnet,
 * show/hide, undo/redo and "delete all". A group button shows the group's last used tool; the
 * arrow next to it (or a long press / right click on the button) opens the group's full list.
 * The column scrolls when the chart is short (phones); on touch screens its buttons are larger.
 */
import {
  Activity,
  Anchor,
  ArrowUpRight,
  Brush,
  CalendarRange,
  ChartBarBig,
  ChartLine,
  ChartSpline,
  ChevronRight,
  Circle,
  CircleDot,
  Columns3,
  Crosshair,
  DraftingCompass,
  Eye,
  EyeOff,
  Fan,
  GitFork,
  Grid3x3,
  Highlighter,
  Info,
  LineSquiggle,
  Magnet,
  MessageSquare,
  Minus,
  MousePointer2,
  MoveDiagonal2,
  MoveRight,
  MoveUpRight,
  MoveVertical,
  Percent,
  Proportions,
  Rainbow,
  Redo2,
  Rows3,
  Ruler,
  SeparatorVertical,
  Slash,
  Spline,
  Square,
  Tag,
  Trash2,
  TrendingDown,
  TrendingUp,
  Triangle,
  Type,
  Undo2,
  Waypoints,
  type LucideIcon,
} from "lucide-react";
import { useTranslations } from "next-intl";
import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { TOOL_GROUPS, type DrawingKind } from "@/features/drawings/types";
import { cn } from "@/lib/utils";

export const TOOL_ICONS: Record<DrawingKind, LucideIcon> = {
  trendLine: Slash,
  ray: MoveUpRight,
  extendedLine: MoveDiagonal2,
  infoLine: Info,
  trendAngle: DraftingCompass,
  arrow: ArrowUpRight,
  horizontalLine: Minus,
  horizontalRay: MoveRight,
  verticalLine: SeparatorVertical,
  crossLine: Crosshair,
  parallelChannel: Rows3,
  regressionChannel: ChartLine,
  pitchfork: GitFork,
  fibRetracement: Percent,
  fibExtension: Proportions,
  fibTimeZone: Columns3,
  fibFan: Fan,
  gannFan: Rainbow,
  gannBox: Grid3x3,
  xabcd: Waypoints,
  abcd: Spline,
  headShoulders: ChartSpline,
  elliottImpulse: Activity,
  elliottCorrection: LineSquiggle,
  rectangle: Square,
  ellipse: Circle,
  circle: CircleDot,
  triangle: Triangle,
  brush: Brush,
  highlighter: Highlighter,
  text: Type,
  callout: MessageSquare,
  priceLabel: Tag,
  measure: Ruler,
  priceRange: MoveVertical,
  dateRange: CalendarRange,
  longPosition: TrendingUp,
  shortPosition: TrendingDown,
  anchoredVwap: Anchor,
  volumeProfile: ChartBarBig,
};

/** Press duration (ms) after which a touch on a group button opens its list. */
const LONG_PRESS_MS = 450;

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
    <div role="toolbar" aria-orientation="vertical" aria-label={t("toolbar")} className="flex w-11 shrink-0 flex-col pointer-coarse:w-14 items-center gap-0.5 overflow-y-auto border-r py-1 [scrollbar-width:none]">
      <ToolButton label={t("cursor")} pressed={props.tool === null} onClick={() => props.onToolChange(null)}>
        <MousePointer2 />
      </ToolButton>
      {TOOL_GROUPS.map((group) => (
        <ToolGroup key={group.key} groupKey={group.key} kinds={group.kinds} tool={props.tool} onToolChange={props.onToolChange} />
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

type ToolGroupProps = {
  groupKey: string;
  kinds: readonly DrawingKind[];
  tool: DrawingKind | null;
  onToolChange: (tool: DrawingKind | null) => void;
};

function ToolGroup({ groupKey, kinds, tool, onToolChange }: ToolGroupProps) {
  const t = useTranslations("drawings");
  const groupName = t(`groups.${groupKey}`);
  const active = tool !== null && kinds.includes(tool) ? tool : null;
  const [last, setLast] = useState<DrawingKind>(kinds[0]);
  const [open, setOpen] = useState(false);
  const pressTimer = useRef<number | null>(null);
  const longPressed = useRef(false);

  // Remember the group's tool however it was chosen (menu, button, keyboard).
  if (active !== null && active !== last) {
    setLast(active);
  }
  const current = active ?? last;
  const Icon = TOOL_ICONS[current];

  const cancelPress = () => {
    if (pressTimer.current !== null) {
      window.clearTimeout(pressTimer.current);
      pressTimer.current = null;
    }
  };
  useEffect(() => cancelPress, []);

  return (
    <div role="group" aria-label={groupName} className="flex w-full items-center justify-center border-t pt-0.5">
      <ToolButton
        label={t(`tools.${current}`)}
        pressed={active !== null}
        onClick={() => {
          if (longPressed.current) {
            longPressed.current = false;
            return; // the long press opened the list instead
          }
          onToolChange(active !== null ? null : current);
        }}
        onPointerDown={(event) => {
          longPressed.current = false;
          if (event.pointerType === "mouse") return;
          cancelPress();
          pressTimer.current = window.setTimeout(() => {
            longPressed.current = true;
            setOpen(true);
          }, LONG_PRESS_MS);
        }}
        onPointerUp={cancelPress}
        onPointerLeave={cancelPress}
        onContextMenu={(event) => {
          event.preventDefault();
          setOpen(true);
        }}
      >
        <Icon />
      </ToolButton>
      <DropdownMenu open={open} onOpenChange={setOpen}>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            aria-label={t("moreTools", { group: groupName })}
            title={t("moreTools", { group: groupName })}
            className="grid h-8 w-2.5 shrink-0 place-items-center pointer-coarse:h-10 pointer-coarse:w-3.5 text-muted-foreground transition-colors hover:bg-accent hover:text-foreground data-[state=open]:text-primary [&_svg]:size-2.5"
          >
            <ChevronRight />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent side="right" align="start" className="max-h-[70vh] min-w-52 overflow-y-auto">
          <DropdownMenuLabel>{groupName}</DropdownMenuLabel>
          <DropdownMenuRadioGroup
            value={active ?? ""}
            onValueChange={(value) => {
              setLast(value as DrawingKind);
              onToolChange(value as DrawingKind);
            }}
          >
            {kinds.map((kind) => {
              const KindIcon = TOOL_ICONS[kind];
              return (
                <DropdownMenuRadioItem key={kind} value={kind}>
                  <KindIcon className="size-4 text-muted-foreground" />
                  {t(`tools.${kind}`)}
                </DropdownMenuRadioItem>
              );
            })}
          </DropdownMenuRadioGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}

type ToolButtonProps = {
  label: string;
  pressed?: boolean;
  disabled?: boolean;
  onClick: () => void;
  onPointerDown?: (event: React.PointerEvent<HTMLButtonElement>) => void;
  onPointerUp?: () => void;
  onPointerLeave?: () => void;
  onContextMenu?: (event: React.MouseEvent<HTMLButtonElement>) => void;
  children: ReactNode;
};

function ToolButton({ label, pressed, disabled, onClick, onPointerDown, onPointerUp, onPointerLeave, onContextMenu, children }: ToolButtonProps) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      aria-pressed={pressed}
      disabled={disabled}
      onClick={onClick}
      onPointerDown={onPointerDown}
      onPointerUp={onPointerUp}
      onPointerLeave={onPointerLeave}
      onContextMenu={onContextMenu}
      className={cn(
        "grid size-8 shrink-0 place-items-center pointer-coarse:size-10 text-muted-foreground transition-colors hover:bg-accent hover:text-foreground disabled:opacity-30 [&_svg]:size-4",
        pressed && "bg-accent text-primary",
      )}
    >
      {children}
    </button>
  );
}
