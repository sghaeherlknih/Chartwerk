"use client";

/**
 * Shared state handling for the sign-in forms: pending flag, form-level message and per-field
 * issues from the backend.
 */
import { useState } from "react";
import { fieldIssuesOf, type FieldIssues } from "@/lib/api";
import { useErrorMessage } from "@/lib/use-error-message";

type FormSubmitState = {
  pending: boolean;
  message: string | null;
  fields: FieldIssues;
  /** Runs `action`; on failure shows its translated error and field issues. */
  run: (action: () => Promise<void>) => Promise<void>;
  /** Shows client-side field issues without calling the backend. */
  showFieldIssues: (fields: FieldIssues) => void;
};

export function useFormSubmit(): FormSubmitState {
  const errorMessage = useErrorMessage();
  const [pending, setPending] = useState(false);
  const [message, setMessage] = useState<string | null>(null);
  const [fields, setFields] = useState<FieldIssues>({});

  async function run(action: () => Promise<void>): Promise<void> {
    setPending(true);
    setMessage(null);
    setFields({});
    try {
      await action();
    } catch (error) {
      setMessage(errorMessage(error));
      setFields(fieldIssuesOf(error));
      setPending(false);
    }
  }

  function showFieldIssues(issues: FieldIssues): void {
    setMessage(null);
    setFields(issues);
  }

  return { pending, message, fields, run, showFieldIssues };
}
