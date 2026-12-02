"use client";

/**
 * Error screen for pages that failed to render: the backend did not answer or the page itself failed.
 * It shows no technical details; those are in the server log under the request ID.
 */
import { useTranslations } from "next-intl";
import { useEffect } from "react";
import { BrandMark } from "@/components/brand-mark";
import { Button } from "@/components/ui/button";

export default function ErrorPage({ error, reset }: { error: Error & { digest?: string }; reset: () => void }) {
  const t = useTranslations("errors");
  useEffect(() => {
    console.error("Page failed to render", { digest: error.digest });
  }, [error]);
  return (
    <div className="dot-grid flex min-h-full flex-col">
      <header className="px-[max(1rem,env(safe-area-inset-left))] py-6">
        <BrandMark />
      </header>
      <main className="flex flex-1 items-center justify-center px-4 pb-16">
        <section aria-labelledby="error-title" className="corner-brackets w-full max-w-md border bg-card p-8 sm:p-10">
          <h1 id="error-title" className="text-2xl font-semibold tracking-tight">
            {t("pageTitle")}
          </h1>
          <p className="mt-4 leading-relaxed text-muted-foreground">{t("pageBody")}</p>
          <Button className="mt-8" onClick={reset}>
            {t("pageRetry")}
          </Button>
        </section>
      </main>
    </div>
  );
}
