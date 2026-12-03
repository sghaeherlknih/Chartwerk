"use client";

/**
 * User management for administrators: paginated account list with role, status, passkeys and last
 * sign-in, plus create, promote/demote, disable/enable, password reset, passkey reset and delete.
 */
import { MoreHorizontal, Plus } from "lucide-react";
import { useFormatter, useTranslations } from "next-intl";
import { useEffect, useState } from "react";
import { FormAlert } from "@/components/form-alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Table, TableBody, TableCaption, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { apiRequest } from "@/lib/api";
import type { ManagedUser, UserPage } from "@/lib/api-types";
import { API, ROLE_ADMIN, ROLE_USER, USERS_PAGE_SIZE } from "@/lib/constants";
import { useErrorMessage } from "@/lib/use-error-message";
import { CreateUserDialog } from "./create-user-dialog";
import { DeleteUserDialog } from "./delete-user-dialog";
import { ResetPasskeysDialog } from "./reset-passkeys-dialog";
import { ResetPasswordDialog } from "./reset-password-dialog";

type UserPatch = { role?: ManagedUser["role"]; disabled?: boolean };

export function UserManagement({ currentUserId }: { currentUserId: string }) {
  const t = useTranslations("users");
  const errorMessage = useErrorMessage();
  const [offset, setOffset] = useState(0);
  const [page, setPage] = useState<UserPage | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [resetting, setResetting] = useState<ManagedUser | null>(null);
  const [resettingPasskeys, setResettingPasskeys] = useState<ManagedUser | null>(null);
  const [deleting, setDeleting] = useState<ManagedUser | null>(null);

  // Incremented to reload the current page after a change.
  const [reloadCount, setReloadCount] = useState(0);

  useEffect(() => {
    let cancelled = false;
    apiRequest<UserPage>("GET", `${API.users}?limit=${USERS_PAGE_SIZE}&offset=${offset}`).then(
      (result) => {
        if (!cancelled) {
          setPage(result);
          setLoadError(null);
        }
      },
      (error: unknown) => {
        if (!cancelled) {
          setLoadError(errorMessage(error));
        }
      },
    );
    return () => {
      cancelled = true;
    };
  }, [offset, reloadCount, errorMessage]);

  function reload() {
    setReloadCount((count) => count + 1);
  }

  function announce(text: string) {
    setActionError(null);
    setNotice(text);
    reload();
  }

  async function update(user: ManagedUser, patch: UserPatch) {
    setNotice(null);
    setActionError(null);
    try {
      await apiRequest<ManagedUser>("PATCH", `${API.users}/${encodeURIComponent(user.id)}`, patch);
      announce(t("updated", { username: user.username }));
    } catch (error) {
      setActionError(errorMessage(error));
    }
  }

  return (
    <div className="grid gap-8">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div className="max-w-2xl">
          <p className="eyebrow">{t("eyebrow")}</p>
          <h1 className="mt-2 text-3xl font-semibold tracking-tight">{t("title")}</h1>
          <p className="mt-3 leading-relaxed text-muted-foreground">{t("intro")}</p>
        </div>
        <Button onClick={() => setCreating(true)} className="h-11 px-5">
          <Plus aria-hidden="true" />
          {t("create")}
        </Button>
      </div>

      <p role="status" aria-live="polite" className="min-h-6 font-mono text-sm text-market-up">
        {notice}
      </p>
      <FormAlert message={actionError} />

      {loadError ? (
        <div className="grid justify-items-start gap-4">
          <FormAlert message={`${t("loadFailed")} ${loadError}`} />
          <Button variant="outline" onClick={reload}>
            {t("retry")}
          </Button>
        </div>
      ) : (
        <UserTable
          page={page}
          currentUserId={currentUserId}
          onUpdate={(user, patch) => void update(user, patch)}
          onReset={setResetting}
          onResetPasskeys={setResettingPasskeys}
          onDelete={setDeleting}
        />
      )}

      {page && page.total > page.limit ? (
        <Pagination page={page} onChange={(nextOffset) => setOffset(nextOffset)} />
      ) : null}

      <CreateUserDialog
        open={creating}
        onOpenChange={setCreating}
        onCreated={(user) => announce(t("created", { username: user.username }))}
      />
      <ResetPasswordDialog
        user={resetting}
        onClose={() => setResetting(null)}
        onReset={(user) => announce(t("passwordReset", { username: user.username }))}
      />
      <ResetPasskeysDialog
        user={resettingPasskeys}
        onClose={() => setResettingPasskeys(null)}
        onReset={(user) => announce(t("passkeysReset", { username: user.username }))}
      />
      <DeleteUserDialog
        user={deleting}
        onClose={() => setDeleting(null)}
        onDeleted={(user) => announce(t("deleted", { username: user.username }))}
      />
    </div>
  );
}

type UserTableProps = {
  page: UserPage | null;
  currentUserId: string;
  onUpdate: (user: ManagedUser, patch: UserPatch) => void;
  onReset: (user: ManagedUser) => void;
  onResetPasskeys: (user: ManagedUser) => void;
  onDelete: (user: ManagedUser) => void;
};

function UserTable({ page, currentUserId, onUpdate, onReset, onResetPasskeys, onDelete }: UserTableProps) {
  const t = useTranslations("users");
  const tNav = useTranslations("nav");
  const format = useFormatter();

  if (!page) {
    return <p className="font-mono text-sm text-muted-foreground">{t("loading")}</p>;
  }
  return (
    <div className="relative overflow-x-auto border bg-card">
      <Table>
        <TableCaption className="sr-only">{t("tableCaption")}</TableCaption>
        <TableHeader>
          <TableRow>
            <TableHead className="eyebrow">{t("columnUsername")}</TableHead>
            <TableHead className="eyebrow">{t("columnRole")}</TableHead>
            <TableHead className="eyebrow">{t("columnStatus")}</TableHead>
            <TableHead className="eyebrow">{t("columnLastLogin")}</TableHead>
            <TableHead className="eyebrow text-right">{t("columnActions")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {page.items.map((user) => {
            const isSelf = user.id === currentUserId;
            return (
              <TableRow key={user.id}>
                <TableCell className="font-mono">{user.username}</TableCell>
                <TableCell>{user.role === ROLE_ADMIN ? tNav("roleAdmin") : tNav("roleUser")}</TableCell>
                <TableCell>
                  <div className="flex flex-wrap gap-2">
                    <Badge variant={user.disabled ? "destructive" : "outline"}>
                      {user.disabled ? t("statusDisabled") : t("statusActive")}
                    </Badge>
                    {user.mustChangePassword ? <Badge variant="secondary">{t("statusMustChange")}</Badge> : null}
                    {user.passkeys > 0 ? (
                      <Badge variant="outline">{t("passkeyCount", { count: user.passkeys })}</Badge>
                    ) : (
                      <Badge variant="secondary">{t("statusNoPasskey")}</Badge>
                    )}
                  </div>
                </TableCell>
                <TableCell className="font-mono text-sm text-muted-foreground tabular-nums">
                  {user.lastLoginAt
                    ? format.dateTime(new Date(user.lastLoginAt), { dateStyle: "medium", timeStyle: "short" })
                    : t("never")}
                </TableCell>
                <TableCell className="text-right">
                  {isSelf ? (
                    <Badge variant="outline" className="font-mono uppercase tracking-widest">
                      {t("you")}
                    </Badge>
                  ) : (
                    <UserActions
                      user={user}
                      onUpdate={onUpdate}
                      onReset={onReset}
                      onResetPasskeys={onResetPasskeys}
                      onDelete={onDelete}
                    />
                  )}
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </div>
  );
}

type UserActionsProps = Omit<UserTableProps, "page" | "currentUserId"> & { user: ManagedUser };

function UserActions({ user, onUpdate, onReset, onResetPasskeys, onDelete }: UserActionsProps) {
  const t = useTranslations("users");
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" aria-label={t("actionsFor", { username: user.username })}>
          <MoreHorizontal aria-hidden="true" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={() => onUpdate(user, { role: user.role === ROLE_ADMIN ? ROLE_USER : ROLE_ADMIN })}>
          {user.role === ROLE_ADMIN ? t("makeUser") : t("makeAdmin")}
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => onUpdate(user, { disabled: !user.disabled })}>
          {user.disabled ? t("enable") : t("disable")}
        </DropdownMenuItem>
        <DropdownMenuItem onSelect={() => onReset(user)}>{t("resetPassword")}</DropdownMenuItem>
        <DropdownMenuItem disabled={user.passkeys === 0} onSelect={() => onResetPasskeys(user)}>
          {t("resetPasskeys")}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem variant="destructive" onSelect={() => onDelete(user)}>
          {t("delete")}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function Pagination({ page, onChange }: { page: UserPage; onChange: (offset: number) => void }) {
  const t = useTranslations("users");
  const from = page.offset + 1;
  const to = Math.min(page.offset + page.items.length, page.total);
  return (
    <nav className="flex items-center justify-between gap-4">
      <p className="font-mono text-sm text-muted-foreground tabular-nums">{t("range", { from, to, total: page.total })}</p>
      <div className="flex gap-2">
        <Button variant="outline" disabled={page.offset === 0} onClick={() => onChange(Math.max(0, page.offset - page.limit))}>
          {t("previous")}
        </Button>
        <Button variant="outline" disabled={to >= page.total} onClick={() => onChange(page.offset + page.limit)}>
          {t("next")}
        </Button>
      </div>
    </nav>
  );
}
