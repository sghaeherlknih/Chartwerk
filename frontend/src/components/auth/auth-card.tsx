/**
 * The bracketed card that holds every sign-in related form.
 */
import { KeyRound } from "lucide-react";
import type { ReactNode } from "react";

type AuthCardProps = {
  eyebrow: string;
  title: string;
  note?: string;
  children: ReactNode;
};

export function AuthCard({ eyebrow, title, note, children }: AuthCardProps) {
  return (
    <section aria-labelledby="auth-title" className="corner-brackets border bg-card px-6 py-8 sm:px-10 sm:py-10">
      <p className="eyebrow">{eyebrow}</p>
      <h1 id="auth-title" className="mt-3 text-3xl font-semibold tracking-tight text-balance sm:text-4xl">
        {title}
      </h1>
      <div className="mt-8">{children}</div>
      {note ? (
        <footer className="mt-8 flex flex-col gap-3 border-t pt-6">
          <KeyRound aria-hidden="true" className="size-4 text-muted-foreground" />
          <p className="font-mono text-xs leading-relaxed text-muted-foreground">{note}</p>
        </footer>
      ) : null}
    </section>
  );
}
