"use client";

/**
 * Everything the chart screen needs for drawing: the stored drawings of the symbol plus the
 * screen state around them (active tool, magnet, hidden, selection, text being edited) and the
 * actions of the toolbar, the properties bar and the keyboard.
 */
import { useCallback, useState } from "react";
import { moveDrawing } from "./model";
import { TEXT_KINDS, type Drawing, type DrawingKind } from "./types";
import { useDrawings, type DrawingsApi } from "./use-drawings";

/** A duplicate appears this many bars to the right of the original. */
const DUPLICATE_OFFSET_BARS = 5;

export type DrawingSession = DrawingsApi & {
  tool: DrawingKind | null;
  magnet: boolean;
  hidden: boolean;
  selectedId: string | null;
  selected: Drawing | null;
  /** The drawing whose text is being entered or edited; not yet stored for a new text drawing. */
  textDraft: Drawing | null;
  setTool: (tool: DrawingKind | null) => void;
  setMagnet: (magnet: boolean) => void;
  setHidden: (hidden: boolean) => void;
  select: (id: string | null) => void;
  /** A drawing was completed on the chart. */
  create: (drawing: Drawing) => void;
  editText: (drawing: Drawing) => void;
  saveText: (text: string) => void;
  closeText: () => void;
  duplicate: (drawing: Drawing) => void;
  deleteSelected: () => void;
  /** Escape: stop drawing and clear the selection. */
  dismiss: () => void;
};

export function useDrawingSession(symbol: string, barSeconds: number): DrawingSession {
  const store = useDrawings(symbol);
  const { drawings, save, remove } = store;
  const [tool, setTool] = useState<DrawingKind | null>(null);
  const [magnet, setMagnet] = useState(false);
  const [hidden, setHidden] = useState(false);
  const [selection, setSelection] = useState<{ symbol: string; id: string } | null>(null);
  const [textDraft, setTextDraft] = useState<Drawing | null>(null);

  // The selection belongs to one symbol and disappears with its drawing (delete, undo).
  const selected = selection?.symbol === symbol ? (drawings.find((d) => d.id === selection.id) ?? null) : null;
  const selectedId = selected?.id ?? null;

  const select = useCallback((id: string | null) => setSelection(id ? { symbol, id } : null), [symbol]);

  /** Picking a tool shows hidden drawings again, so the new one is not drawn blind. */
  const chooseTool = useCallback((next: DrawingKind | null) => {
    setTool(next);
    if (next) setHidden(false);
  }, []);

  const create = useCallback(
    (drawing: Drawing) => {
      setTool(null);
      if (TEXT_KINDS.includes(drawing.kind)) {
        // A text note or callout is only stored once it has a text.
        setTextDraft(drawing);
        return;
      }
      save(drawing);
      select(drawing.id);
    },
    [save, select],
  );

  const saveText = useCallback(
    (text: string) => {
      const draft = textDraft;
      setTextDraft(null);
      if (!draft) return;
      const stored = drawings.some((d) => d.id === draft.id);
      if (TEXT_KINDS.includes(draft.kind) && text === "") {
        if (stored) remove(draft.id);
        return;
      }
      save({ ...draft, text });
      select(draft.id);
    },
    [drawings, remove, save, select, textDraft],
  );

  const duplicate = useCallback(
    (drawing: Drawing) => {
      const copy = { ...moveDrawing(drawing, DUPLICATE_OFFSET_BARS * barSeconds, 0), id: crypto.randomUUID(), locked: false };
      save(copy);
      select(copy.id);
    },
    [barSeconds, save, select],
  );

  const deleteSelected = useCallback(() => {
    if (selectedId) {
      remove(selectedId);
      setSelection(null);
    }
  }, [remove, selectedId]);

  const dismiss = useCallback(() => {
    setTool(null);
    setSelection(null);
  }, []);

  return {
    ...store,
    tool,
    magnet,
    hidden,
    selectedId,
    selected,
    textDraft,
    setTool: chooseTool,
    setMagnet,
    setHidden,
    select,
    create,
    editText: setTextDraft,
    saveText,
    closeText: () => setTextDraft(null),
    duplicate,
    deleteSelected,
    dismiss,
  };
}
