"use client";

/**
 * Passkeys of the account: see them, add one for another device, rename or remove one. The last
 * passkey cannot be removed; the backend enforces that, the page just does not offer it.
 */
import { KeyRound, Pencil, Plus, Trash2 } from "lucide-react";
import { useFormatter, useTranslations } from "next-intl";
import { useState, type FormEvent } from "react";
import { FormAlert } from "@/components/form-alert";
import { FormField } from "@/components/form-field";
import { Button } from "@/components/ui/button";
import { apiRequest } from "@/lib/api";
import type { Passkey, PasskeyList } from "@/lib/api-types";
import { API, PASSKEY_NAME_MAX_LENGTH } from "@/lib/constants";
import { addPasskey } from "@/lib/passkeys";
import { useLoaded } from "./use-loaded";

async function loadPasskeys(): Promise<Passkey[]> {
  return (await apiRequest<PasskeyList>("GET", API.accountPasskeys)).items;
}

function passkeyPath(id: string): string {
  return `${API.accountPasskeys}/${encodeURIComponent(id)}`;
}

export function PasskeySection() {
  const t = useTranslations("security.passkeys");
  const format = useFormatter();
  const { data: passkeys, error, working, reload, run } = useLoaded(loadPasskeys);
  const [notice, setNotice] = useState<string | null>(null);
  const [renaming, setRenaming] = useState<string | null>(null);
  const [removing, setRemoving] = useState<string | null>(null);

  async function add(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    const name = String(new FormData(form).get("passkeyName") ?? "").trim();
    setNotice(null);
    const added = await run(async () => {
      await addPasskey(name);
    });
    if (added) {
      form.reset();
      setNotice(t("added"));
      reload();
    }
  }

  async function rename(event: FormEvent<HTMLFormElement>, passkey: Passkey) {
    event.preventDefault();
    const name = String(new FormData(event.currentTarget).get("renamePasskey") ?? "").trim();
    setNotice(null);
    const renamed = await run(async () => {
      await apiRequest<Passkey>("PATCH", passkeyPath(passkey.id), { name });
    });
    if (renamed) {
      setRenaming(null);
      setNotice(t("renamed"));
      reload();
    }
  }

  async function remove(passkey: Passkey) {
    setRemoving(null);
    setNotice(null);
    if (await run(() => apiRequest<void>("DELETE", passkeyPath(passkey.id)))) {
      setNotice(t("removed", { name: passkey.name || t("unnamed") }));
      reload();
    }
  }

  const onlyOne = passkeys !== null && passkeys.length <= 1;

  return (
    <section aria-labelledby="security-passkeys" className="border bg-card p-4">
      <h2 id="security-passkeys" className="flex items-center gap-2 text-base font-semibold">
        <KeyRound aria-hidden="true" className="size-4" />
        {t("title")}
      </h2>
      <p className="mt-1 text-sm text-muted-foreground">{t("intro")}</p>
      <div className="mt-3 grid gap-3">
        <FormAlert message={error} />
        <p role="status" aria-live="polite" className="text-sm text-market-up empty:hidden">
          {notice}
        </p>
        {passkeys === null ? (
          error ? null : (
            <p role="status" className="text-sm text-muted-foreground">
              {t("loading")}
            </p>
          )
        ) : (
          <ul className="divide-y border-y">
            {passkeys.map((passkey) => (
              <li key={passkey.id} className="grid gap-3 py-3">
                {renaming === passkey.id ? (
                  <form onSubmit={(event) => void rename(event, passkey)} noValidate className="grid gap-3">
                    <FormField
                      id="renamePasskey"
                      label={t("renameLabel")}
                      defaultValue={passkey.name}
                      autoComplete="off"
                      maxLength={PASSKEY_NAME_MAX_LENGTH}
                      autoFocus
                    />
                    <div className="flex flex-wrap gap-2">
                      <Button type="submit" size="sm" disabled={working} aria-busy={working}>
                        {t("save")}
                      </Button>
                      <Button type="button" size="sm" variant="outline" onClick={() => setRenaming(null)} disabled={working}>
                        {t("cancel")}
                      </Button>
                    </div>
                  </form>
                ) : (
                  <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
                    <div className="grid min-w-0 gap-1">
                      <span className="font-medium break-words">{passkey.name || t("unnamed")}</span>
                      <span className="font-mono text-xs text-muted-foreground">
                        {t("created", { date: format.dateTime(new Date(passkey.createdAt), { dateStyle: "medium" }) })}
                        {" · "}
                        {passkey.lastUsedAt
                          ? t("lastUsed", {
                              date: format.dateTime(new Date(passkey.lastUsedAt), { dateStyle: "medium", timeStyle: "short" }),
                            })
                          : t("neverUsed")}
                      </span>
                    </div>
                    <div className="flex flex-wrap gap-2">
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        onClick={() => setRenaming(passkey.id)}
                        disabled={working}
                        aria-label={t("renameFor", { name: passkey.name || t("unnamed") })}
                      >
                        <Pencil aria-hidden="true" />
                        {t("rename")}
                      </Button>
                      {onlyOne ? null : removing === passkey.id ? (
                        <>
                          <Button type="button" size="sm" variant="destructive" onClick={() => void remove(passkey)} disabled={working}>
                            {t("confirmRemove")}
                          </Button>
                          <Button type="button" size="sm" variant="outline" onClick={() => setRemoving(null)} disabled={working}>
                            {t("cancel")}
                          </Button>
                        </>
                      ) : (
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          onClick={() => setRemoving(passkey.id)}
                          disabled={working}
                          aria-label={t("removeFor", { name: passkey.name || t("unnamed") })}
                        >
                          <Trash2 aria-hidden="true" />
                          {t("remove")}
                        </Button>
                      )}
                    </div>
                  </div>
                )}
              </li>
            ))}
          </ul>
        )}
        {onlyOne ? <p className="text-xs text-muted-foreground">{t("onlyOne")}</p> : null}

        <form onSubmit={(event) => void add(event)} noValidate className="grid gap-3 pt-2">
          <FormField
            id="passkeyName"
            label={t("nameLabel")}
            hint={t("nameHint")}
            autoComplete="off"
            maxLength={PASSKEY_NAME_MAX_LENGTH}
          />
          <Button type="submit" disabled={working} aria-busy={working} className="justify-self-start">
            <Plus aria-hidden="true" />
            {t("add")}
          </Button>
        </form>
      </div>
    </section>
  );
}
