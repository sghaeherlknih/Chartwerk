/**
 * Split layout of the sign-in pages: the instrument dial and product statement on the left
 * (large screens only), the form card on the right.
 */
import { getTranslations } from "next-intl/server";
import type { ReactNode } from "react";
import { AuthShowcase } from "@/components/auth/auth-showcase";
import { BrandMark } from "@/components/brand-mark";

export default async function AuthLayout({ children }: Readonly<{ children: ReactNode }>) {
  const t = await getTranslations("showcase");
  const features = [t("featureLive"), t("featureTools"), t("featureOwn")];
  return (
    <div className="grid min-h-full lg:grid-cols-[1.2fr_1fr]">
      <aside className="dot-grid relative hidden flex-col justify-between gap-12 border-r p-12 lg:flex">
        <BrandMark />
        <div className="flex justify-center">
          <AuthShowcase />
        </div>
        <div>
          <p className="flex items-center gap-4 text-5xl font-semibold tracking-tight text-balance">
            {t("headline")}
            <span aria-hidden="true" className="inline-block h-10 w-4 bg-primary" />
          </p>
          <ol className="mt-8 grid gap-3">
            {features.map((feature, index) => (
              <li key={feature} className="flex items-baseline gap-5 text-lg text-muted-foreground">
                <span className="font-mono text-xs tabular-nums">{String(index + 1).padStart(2, "0")}</span>
                <span className="text-foreground/85">{feature}</span>
              </li>
            ))}
          </ol>
        </div>
      </aside>
      <div className="flex flex-col">
        <header className="px-[max(1rem,env(safe-area-inset-left))] py-6 lg:hidden">
          <BrandMark />
        </header>
        <main className="flex flex-1 items-center justify-center px-[max(1rem,env(safe-area-inset-left))] py-10">
          <div className="w-full max-w-md">{children}</div>
        </main>
      </div>
    </div>
  );
}
