"use client";

/**
 * ChartScript editor below the chart: pick or create a script, edit name and source with a live
 * check (errors with line and column), save, delete, show it on this chart, or trade its signals
 * in the strategy tester. A short reference lists the language.
 */
import { BookOpen, Plus, X } from "lucide-react";
import { useTranslations } from "next-intl";
import { useMemo, useState, type KeyboardEvent } from "react";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { compileScript } from "@/features/script/interpreter";
import { MAX_SOURCE_LENGTH, ScriptError } from "@/features/script/language";
import { MAX_SCRIPT_NAME, useScripts, type Script } from "@/features/script/scripts-provider";
import { useErrorMessage } from "@/lib/use-error-message";
import { cn } from "@/lib/utils";

export const SCRIPT_TEMPLATE = `// Eigener Indikator: zwei gleitende Durchschnitte
fast = ema(close, 9)
slow = ema(close, 21)
plot(fast, "Schnell", "#f9ad2b")
plot(slow, "Langsam", "#38bdf8")

// Signale für den Strategietester
buy(crossover(fast, slow))
sell(crossunder(fast, slow))
`;

type ScriptPanelProps = {
  /** Ids of the scripts shown on this chart. */
  applied: string[];
  /** Script to open first. */
  initialId: string | null;
  onToggleApplied: (id: string) => void;
  onTest: (id: string) => void;
  onClose: () => void;
};

/** A check of the source: its first error, or what it produces. */
export function checkScript(source: string): { error: ScriptError | null; plots: number; signals: boolean } {
  try {
    const program = compileScript(source);
    const outputs = program.statements.flatMap((statement) => (statement.kind === "expression" && statement.value.kind === "call" ? [statement.value.name] : []));
    return { error: null, plots: outputs.filter((name) => name === "plot").length, signals: outputs.some((name) => ["buy", "sell", "short", "cover"].includes(name)) };
  } catch (error) {
    if (error instanceof ScriptError) return { error, plots: 0, signals: false };
    throw error;
  }
}

export function ScriptPanel({ applied, initialId, onToggleApplied, onTest, onClose }: ScriptPanelProps) {
  const t = useTranslations("script");
  const errorMessage = useErrorMessage();
  const api = useScripts();
  const [selectedId, setSelectedId] = useState<string | null>(initialId ?? api.scripts[0]?.id ?? null);
  const selected = api.scripts.find((script) => script.id === selectedId) ?? null;
  const [draft, setDraft] = useState<{ id: string | null; name: string; source: string }>(() =>
    selected ? { id: selected.id, name: selected.name, source: selected.source } : { id: null, name: t("newName"), source: SCRIPT_TEMPLATE },
  );
  const [saveError, setSaveError] = useState<unknown>(null);
  const [saving, setSaving] = useState(false);
  const [touched, setTouched] = useState(false);
  const [seenLoaded, setSeenLoaded] = useState(api.loaded);
  // The scripts may arrive after the panel opened: show the requested (or first) script then,
  // unless the user already started editing.
  if (api.loaded !== seenLoaded) {
    setSeenLoaded(api.loaded);
    const target = api.scripts.find((script) => script.id === initialId) ?? api.scripts[0];
    if (!touched && draft.id === null && target) {
      setSelectedId(target.id);
      setDraft({ id: target.id, name: target.name, source: target.source });
    }
  }
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [showHelp, setShowHelp] = useState(false);
  const check = useMemo(() => checkScript(draft.source), [draft.source]);
  const dirty = draft.id === null || selected?.name !== draft.name || selected?.source !== draft.source;
  const formatError = (error: ScriptError) => t("errorAt", { line: error.line, column: error.column, message: t(`errors.${error.code}`, error.detail) });

  const open = (script: Script | null) => {
    setSelectedId(script?.id ?? null);
    setDraft(script ? { id: script.id, name: script.name, source: script.source } : { id: null, name: t("newName"), source: SCRIPT_TEMPLATE });
    setSaveError(null);
  };

  async function save() {
    setSaving(true);
    setSaveError(null);
    try {
      const saved = draft.id ? await api.update(draft.id, draft.name.trim(), draft.source) : await api.create(draft.name.trim(), draft.source);
      setSelectedId(saved.id);
      setDraft({ id: saved.id, name: saved.name, source: saved.source });
    } catch (error) {
      setSaveError(error);
    } finally {
      setSaving(false);
    }
  }

  // Tab inserts two spaces instead of leaving the editor.
  function onKeyDown(event: KeyboardEvent<HTMLTextAreaElement>) {
    if (event.key !== "Tab" || event.shiftKey) return;
    event.preventDefault();
    const target = event.currentTarget;
    const { selectionStart, selectionEnd, value } = target;
    const next = `${value.slice(0, selectionStart)}  ${value.slice(selectionEnd)}`;
    setDraft((current) => ({ ...current, source: next }));
    requestAnimationFrame(() => target.setSelectionRange(selectionStart + 2, selectionStart + 2));
  }

  const lines = draft.source.split("\n").length;
  const isApplied = draft.id !== null && applied.includes(draft.id);

  return (
    <section aria-label={t("panel")} className="flex h-[55vh] shrink-0 flex-col border-t bg-card md:h-80">
      <div className="flex items-center gap-2 border-b px-2 py-1">
        <h2 className="eyebrow shrink-0 px-1">{t("panel")}</h2>
        <select
          aria-label={t("choose")}
          value={draft.id ?? ""}
          onChange={(event) => open(api.scripts.find((script) => script.id === event.target.value) ?? null)}
          className="h-8 min-w-0 max-w-48 border border-input bg-field px-2 text-sm"
        >
          {draft.id === null ? <option value="">{t("unsaved")}</option> : null}
          {api.scripts.map((script) => (
            <option key={script.id} value={script.id}>
              {script.name}
            </option>
          ))}
        </select>
        <Button size="sm" variant="ghost" onClick={() => open(null)}>
          <Plus aria-hidden="true" className="size-4" />
          {t("new")}
        </Button>
        <button type="button" onClick={() => setShowHelp((value) => !value)} aria-pressed={showHelp} aria-label={t("help")} title={t("help")} className={cn("ml-auto text-muted-foreground hover:text-foreground", showHelp && "text-primary")}>
          <BookOpen aria-hidden="true" className="size-4" />
        </button>
        <button type="button" onClick={onClose} aria-label={t("close")} className="text-muted-foreground hover:text-foreground">
          <X aria-hidden="true" className="size-4" />
        </button>
      </div>
      <div className="flex min-h-0 flex-1">
        <div className="flex min-h-0 min-w-0 flex-1 flex-col gap-2 p-2">
          <div className="flex items-center gap-2">
            <label htmlFor="scriptName" className="eyebrow shrink-0">
              {t("name")}
            </label>
            <input
              id="scriptName"
              value={draft.name}
              maxLength={MAX_SCRIPT_NAME}
              onChange={(event) => {
                setTouched(true);
                setDraft((current) => ({ ...current, name: event.target.value }));
              }}
              className="h-8 min-w-0 flex-1 border border-input bg-field px-2 text-sm"
            />
          </div>
          <div className="flex min-h-0 flex-1 border border-input bg-field font-mono text-sm">
            <div aria-hidden="true" className="select-none overflow-hidden border-r px-2 py-2 text-right text-muted-foreground/60">
              {Array.from({ length: lines }, (_, i) => (
                <div key={i} className={cn("leading-5", check.error?.line === i + 1 && "text-destructive")}>
                  {i + 1}
                </div>
              ))}
            </div>
            <textarea
              aria-label={t("source")}
              value={draft.source}
              maxLength={MAX_SOURCE_LENGTH}
              spellCheck={false}
              autoCapitalize="off"
              autoComplete="off"
              onChange={(event) => {
                setTouched(true);
                setDraft((current) => ({ ...current, source: event.target.value }));
              }}
              onKeyDown={onKeyDown}
              className="min-h-0 flex-1 resize-none bg-transparent px-2 py-2 leading-5 outline-none"
            />
          </div>
          <p role="status" className={cn("text-xs", check.error ? "text-destructive" : "text-muted-foreground")}>
            {check.error ? formatError(check.error) : t("ok", { plots: check.plots, signals: check.signals ? "yes" : "no" })}
          </p>
          {saveError ? (
            <p role="alert" className="text-xs text-destructive">
              {errorMessage(saveError)}
            </p>
          ) : null}
          <div className="flex flex-wrap gap-2">
            <Button size="sm" onClick={save} disabled={saving || !dirty || draft.name.trim() === ""}>
              {t("save")}
            </Button>
            <Button size="sm" variant="outline" disabled={draft.id === null || dirty || check.error !== null} onClick={() => draft.id && onToggleApplied(draft.id)}>
              {isApplied ? t("removeFromChart") : t("applyToChart")}
            </Button>
            <Button size="sm" variant="outline" disabled={draft.id === null || dirty || !check.signals || check.error !== null} onClick={() => draft.id && onTest(draft.id)}>
              {t("test")}
            </Button>
            {draft.id ? (
              <Button size="sm" variant="ghost" className="ml-auto text-destructive" onClick={() => setConfirmDelete(true)}>
                {t("delete")}
              </Button>
            ) : null}
          </div>
          {(draft.id === null || dirty) && check.error === null ? <p className="text-xs text-muted-foreground">{t("saveFirst")}</p> : null}
        </div>
        {showHelp ? <Reference /> : null}
      </div>
      <Dialog open={confirmDelete} onOpenChange={setConfirmDelete}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle>{t("deleteTitle")}</DialogTitle>
            <DialogDescription>{t("deleteDescription", { name: draft.name })}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setConfirmDelete(false)}>
              {t("cancel")}
            </Button>
            <Button
              variant="destructive"
              onClick={() => {
                const id = draft.id;
                setConfirmDelete(false);
                if (!id) return;
                if (applied.includes(id)) onToggleApplied(id);
                api.remove(id).then(
                  () => open(api.scripts.find((script) => script.id !== id) ?? null),
                  (error: unknown) => setSaveError(error),
                );
              }}
            >
              {t("deleteConfirm")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  );
}

function Reference() {
  const t = useTranslations("script");
  return (
    <aside aria-label={t("help")} className="hidden w-72 shrink-0 overflow-y-auto border-l p-3 text-xs md:block">
      <h3 className="eyebrow mb-2">{t("reference.title")}</h3>
      <dl className="grid gap-2">
        {(["series", "operators", "history", "averages", "oscillators", "crosses", "math", "outputs", "signals"] as const).map((key) => (
          <div key={key}>
            <dt className="font-medium">{t(`reference.${key}.title`)}</dt>
            <dd className="font-mono text-muted-foreground">{t(`reference.${key}.text`)}</dd>
          </div>
        ))}
      </dl>
    </aside>
  );
}
