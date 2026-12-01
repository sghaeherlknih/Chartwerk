"use client";

/**
 * The signed-in user's ChartScripts (/api/v1/scripts) for the whole app: the editor changes
 * them, chart panes show the ones applied to them, and the strategy tester trades their signals.
 */
import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { apiRequest } from "@/lib/api";

export type Script = { id: string; name: string; source: string; updatedAt: string };

export const MAX_SCRIPT_NAME = 60;
const PATH = "/api/v1/scripts";

export type ScriptsApi = {
  scripts: Script[];
  loaded: boolean;
  create: (name: string, source: string) => Promise<Script>;
  update: (id: string, name: string, source: string) => Promise<Script>;
  remove: (id: string) => Promise<void>;
};

const ScriptsContext = createContext<ScriptsApi | null>(null);

export function useScripts(): ScriptsApi {
  const api = useContext(ScriptsContext);
  if (!api) {
    throw new Error("useScripts must be used inside ScriptsProvider");
  }
  return api;
}

/** Like useScripts, but null where no provider is mounted. */
export function useOptionalScripts(): ScriptsApi | null {
  return useContext(ScriptsContext);
}

export function ScriptsProvider({ children }: { children: ReactNode }) {
  const [scripts, setScripts] = useState<Script[]>([]);
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    let cancelled = false;
    apiRequest<{ items: Script[] }>("GET", PATH).then(
      (response) => {
        if (cancelled) return;
        setScripts(response.items);
        setLoaded(true);
      },
      (error: unknown) => {
        console.warn("Scripts could not be loaded", error);
        if (!cancelled) setLoaded(true);
      },
    );
    return () => {
      cancelled = true;
    };
  }, []);

  const create = useCallback(async (name: string, source: string) => {
    const script = await apiRequest<Script>("POST", PATH, { name, source });
    setScripts((current) => [...current, script]);
    return script;
  }, []);

  const update = useCallback(async (id: string, name: string, source: string) => {
    const script = await apiRequest<Script>("PUT", `${PATH}/${encodeURIComponent(id)}`, { name, source });
    setScripts((current) => current.map((entry) => (entry.id === id ? script : entry)));
    return script;
  }, []);

  const remove = useCallback(async (id: string) => {
    await apiRequest("DELETE", `${PATH}/${encodeURIComponent(id)}`);
    setScripts((current) => current.filter((entry) => entry.id !== id));
  }, []);

  const api = useMemo<ScriptsApi>(() => ({ scripts, loaded, create, update, remove }), [scripts, loaded, create, update, remove]);
  return <ScriptsContext.Provider value={api}>{children}</ScriptsContext.Provider>;
}
