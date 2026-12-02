import { describe, expect, it, vi } from "vitest";
import { combineUndo, nextUndoSeq, type UndoSource } from "@/features/chart/undo";

function source(seqs: Partial<Pick<UndoSource, "undoSeq" | "redoSeq" | "freshSeq">>): UndoSource {
  return { undoSeq: 0, redoSeq: 0, freshSeq: 0, undo: vi.fn(), redo: vi.fn(), ...seqs };
}

describe("combineUndo", () => {
  it("undoes the newest change of any source", () => {
    const drawings = source({ undoSeq: 3, freshSeq: 3 });
    const indicators = source({ undoSeq: 5, freshSeq: 5 });

    const undo = combineUndo([drawings, indicators]);
    undo.undo();

    expect(undo.canUndo).toBe(true);
    expect(indicators.undo).toHaveBeenCalledTimes(1);
    expect(drawings.undo).not.toHaveBeenCalled();
  });

  it("redoes the change undone last", () => {
    const drawings = source({ redoSeq: 7, freshSeq: 3 });
    const indicators = source({ redoSeq: 6, freshSeq: 5 });

    const undo = combineUndo([drawings, indicators]);
    undo.redo();

    expect(undo.canRedo).toBe(true);
    expect(drawings.redo).toHaveBeenCalledTimes(1);
    expect(indicators.redo).not.toHaveBeenCalled();
  });

  it("forgets changes undone before a newer change of another source", () => {
    // An indicator was undone (6), then a drawing was added (8).
    const drawings = source({ undoSeq: 8, freshSeq: 8 });
    const indicators = source({ redoSeq: 6, freshSeq: 5 });

    const undo = combineUndo([drawings, indicators]);
    undo.redo();

    expect(undo.canRedo).toBe(false);
    expect(indicators.redo).not.toHaveBeenCalled();
  });

  it("offers nothing without changes", () => {
    const undo = combineUndo([source({}), source({})]);

    expect(undo.canUndo).toBe(false);
    expect(undo.canRedo).toBe(false);
    expect(() => {
      undo.undo();
      undo.redo();
    }).not.toThrow();
  });

  it("counts upwards", () => {
    const first = nextUndoSeq();
    expect(nextUndoSeq()).toBe(first + 1);
  });
});
