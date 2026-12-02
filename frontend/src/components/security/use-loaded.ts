"use client";

/**
 * Loads one piece of the security page and runs changes against it: the loaded data, one
 * translated error message, a reload and a busy flag shared by the section's buttons.
 */
import { useCallback, useEffect, useState } from "react";
import { useErrorMessage } from "@/lib/use-error-message";

export type Loaded<T> = {
  data: T | null;
  error: string | null;
  working: boolean;
  reload: () => void;
  /** Runs `action`; returns false and shows its error when it fails. */
  run: (action: () => Promise<void>) => Promise<boolean>;
};

/** `load` must be stable (a module-level function), or the data reloads on every render. */
export function useLoaded<T>(load: () => Promise<T>): Loaded<T> {
  const errorMessage = useErrorMessage();
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [working, setWorking] = useState(false);
  const [reloadCount, setReloadCount] = useState(0);

  useEffect(() => {
    let cancelled = false;
    load().then(
      (result) => {
        if (!cancelled) {
          setData(result);
        }
      },
      (loadError: unknown) => {
        if (!cancelled) {
          setError(errorMessage(loadError));
        }
      },
    );
    return () => {
      cancelled = true;
    };
  }, [load, reloadCount, errorMessage]);

  const reload = useCallback(() => setReloadCount((count) => count + 1), []);

  const run = useCallback(
    async (action: () => Promise<void>) => {
      setWorking(true);
      setError(null);
      try {
        await action();
        return true;
      } catch (actionError) {
        setError(errorMessage(actionError));
        return false;
      } finally {
        setWorking(false);
      }
    },
    [errorMessage],
  );

  return { data, error, working, reload, run };
}
