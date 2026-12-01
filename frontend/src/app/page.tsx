/**
 * Start page. Until sign-in and the chart workspace exist, it confirms that the frontend runs.
 */
import { useTranslations } from "next-intl";
import { BrandMark } from "@/components/brand-mark";

export default function HomePage() {
  const t = useTranslations("home");
  return (
    <div className="dot-grid flex min-h-full flex-col">
      <header className="px-[max(1.5rem,env(safe-area-inset-left))] py-6">
        <BrandMark />
      </header>
      <main className="flex flex-1 items-center justify-center px-6 pb-16">
        <section aria-labelledby="home-title" className="corner-brackets w-full max-w-md border bg-card p-10">
          <p className="eyebrow">{t("eyebrow")}</p>
          <h1 id="home-title" className="mt-3 text-3xl font-semibold tracking-tight text-balance">
            {t("title")}
          </h1>
          <p className="mt-4 leading-relaxed text-muted-foreground">{t("body")}</p>
          <dl className="mt-8 flex items-center justify-between border-t pt-6">
            <dt className="eyebrow">{t("statusLabel")}</dt>
            <dd className="flex items-center gap-2 font-mono text-sm">
              <span aria-hidden="true" className="size-2 bg-market-up" />
              {t("statusValue")}
            </dd>
          </dl>
        </section>
      </main>
    </div>
  );
}
