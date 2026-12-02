/**
 * One undo order per chart pane. Drawings and indicators keep their own undo lists, and every entry
 * carries a number from one clock, so Ctrl+Z undoes the newest change of either kind and Ctrl+Y
 * redoes the change undone last. A new change makes the changes undone before it unreachable, as in
 * any editor.
 */

let clock = 0;

/** The next number of the shared undo clock (it only grows). */
export function nextUndoSeq(): number {
  clock += 1;
  return clock;
}

/** What one kind of change (drawings, indicators) offers to the shared undo. */
export type UndoSource = {
  /** Clock number of the newest change that can be undone; 0 when there is none. */
  undoSeq: number;
  /** Clock number of the moment the newest redoable change was undone; 0 when there is none. */
  redoSeq: number;
  /** Clock number of the newest new change (not an undo or redo); 0 when there is none. */
  freshSeq: number;
  undo: () => void;
  redo: () => void;
};

export type CombinedUndo = {
  canUndo: boolean;
  canRedo: boolean;
  undo: () => void;
  redo: () => void;
};

/** Undo and redo across sources, each acting on the source whose entry is the newest. */
export function combineUndo(sources: readonly UndoSource[]): CombinedUndo {
  const fresh = Math.max(0, ...sources.map((source) => source.freshSeq));
  let undoSource: UndoSource | undefined;
  let redoSource: UndoSource | undefined;
  for (const source of sources) {
    if (source.undoSeq > (undoSource?.undoSeq ?? 0)) {
      undoSource = source;
    }
    // A change undone before the newest new change can no longer be redone.
    if (source.redoSeq > Math.max(fresh, redoSource?.redoSeq ?? 0)) {
      redoSource = source;
    }
  }
  return {
    canUndo: undoSource !== undefined,
    canRedo: redoSource !== undefined,
    undo: () => undoSource?.undo(),
    redo: () => redoSource?.redo(),
  };
}
