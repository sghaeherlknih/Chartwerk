/**
 * Workspace start page. Until the live chart arrives, it confirms the sign-in.
 */
import { getTranslations } from "next-intl/server";
import { getSession } from "@/lib/api.server";

export default async function WorkspacePage() {
  const session = await getSession();
  const t = await getTranslations("workspace");
  return (
    <section aria-labelledby="workspace-title" className="corner-brackets max-w-xl border bg-card p-8 sm:p-10">
      <p className="eyebrow">{t("eyebrow")}</p>
      <h1 id="workspace-title" className="mt-3 text-3xl font-semibold tracking-tight text-balance">
        {t("title", { username: session?.user.username ?? "" })}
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
  );
}
