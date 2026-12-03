"use client";

/**
 * Top bar of the signed-in app: brand, main navigation and the account menu (notifications,
 * security, password, sign-out). On phones it is lower and shows the brand mark and an account
 * icon only, so the links fit the narrowest screens.
 */
import { Bell, ChevronDown, KeyRound, LogOut, ShieldCheck, UserRound } from "lucide-react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useTranslations } from "next-intl";
import { useState } from "react";
import { BrandMark } from "@/components/brand-mark";
import { useSessionUser } from "@/components/session-provider";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { releaseThisDevice } from "@/features/push/device";
import { apiRequest, setCsrfToken } from "@/lib/api";
import { API, ROLE_ADMIN, ROUTES } from "@/lib/constants";
import { cn } from "@/lib/utils";

export function AppHeader() {
  const t = useTranslations("nav");
  const user = useSessionUser();
  const pathname = usePathname();
  const router = useRouter();
  const [signingOut, setSigningOut] = useState(false);

  const links: { href: string; label: string }[] = [
    { href: ROUTES.home, label: t("chart") },
    { href: ROUTES.screener, label: t("screener") },
  ];
  if (user.role === ROLE_ADMIN) {
    links.push({ href: ROUTES.adminUsers, label: t("users") });
  }

  async function signOut() {
    setSigningOut(true);
    // Push for this browser ends with the session, so the next user gets nothing of this one's.
    await releaseThisDevice();
    try {
      await apiRequest("POST", API.logout);
    } catch (error) {
      // The local session is dropped either way; the server-side session expires on its own.
      console.warn("Sign-out request failed", error);
    } finally {
      setCsrfToken(null);
      router.replace(ROUTES.login);
      router.refresh();
    }
  }

  return (
    <header className="z-20 shrink-0 border-b bg-background px-3 sm:px-4">
      <div className="mx-auto flex h-12 max-w-7xl items-center gap-3 sm:h-16 sm:gap-8 short:h-12">
        <Link href={ROUTES.home} className="shrink-0">
          <BrandMark compact />
        </Link>
        <nav aria-label={t("main")} className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto [scrollbar-width:none]">
          {links.map((link) => {
            const active = pathname === link.href;
            return (
              <Link
                key={link.href}
                href={link.href}
                aria-current={active ? "page" : undefined}
                className={cn(
                  "shrink-0 border-b-2 px-2 py-3 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground sm:px-3 sm:py-2",
                  active ? "border-primary text-foreground" : "border-transparent",
                )}
              >
                {link.label}
              </Link>
            );
          })}
        </nav>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" className="h-11 gap-1.5 px-2 sm:h-9 sm:gap-2" aria-label={t("accountMenu", { username: user.username })}>
              <UserRound aria-hidden="true" className="size-5 sm:hidden" />
              <span className="hidden font-mono text-sm sm:inline">{user.username}</span>
              <Badge variant="outline" className="hidden font-mono text-[0.625rem] uppercase tracking-widest sm:inline-flex">
                {user.role === ROLE_ADMIN ? t("roleAdmin") : t("roleUser")}
              </Badge>
              <ChevronDown aria-hidden="true" className="size-4 text-muted-foreground" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-56">
            <DropdownMenuLabel className="font-mono text-xs text-muted-foreground">
              {user.username}
              <span className="sm:hidden"> · {user.role === ROLE_ADMIN ? t("roleAdmin") : t("roleUser")}</span>
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
            <DropdownMenuItem asChild>
              <Link href={ROUTES.notifications}>
                <Bell aria-hidden="true" />
                {t("notifications")}
              </Link>
            </DropdownMenuItem>
            <DropdownMenuItem asChild>
              <Link href={ROUTES.security}>
                <ShieldCheck aria-hidden="true" />
                {t("security")}
              </Link>
            </DropdownMenuItem>
            <DropdownMenuItem asChild>
              <Link href={ROUTES.password}>
                <KeyRound aria-hidden="true" />
                {t("changePassword")}
              </Link>
            </DropdownMenuItem>
            <DropdownMenuItem disabled={signingOut} onSelect={() => void signOut()}>
              <LogOut aria-hidden="true" />
              {t("logout")}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </header>
  );
}
