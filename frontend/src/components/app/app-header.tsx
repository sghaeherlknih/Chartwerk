"use client";

/**
 * Top bar of the signed-in app: brand, main navigation and the account menu (notifications,
 * security, password, sign-out).
 */
import { Bell, ChevronDown, KeyRound, LogOut, ShieldCheck } from "lucide-react";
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
    <header className="z-20 shrink-0 border-b bg-background px-[max(1rem,env(safe-area-inset-left))]">
      <div className="mx-auto flex h-16 max-w-7xl items-center gap-4 sm:gap-8">
        <Link href={ROUTES.home} className="shrink-0">
          <BrandMark />
        </Link>
        <nav aria-label={t("main")} className="flex flex-1 items-center gap-1">
          {links.map((link) => {
            const active = pathname === link.href;
            return (
              <Link
                key={link.href}
                href={link.href}
                aria-current={active ? "page" : undefined}
                className={cn(
                  "border-b-2 px-3 py-2 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground",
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
            <Button variant="ghost" className="gap-2 px-2" aria-label={t("accountMenu", { username: user.username })}>
              <span className="hidden font-mono text-sm sm:inline">{user.username}</span>
              <Badge variant="outline" className="font-mono text-[0.625rem] uppercase tracking-widest">
                {user.role === ROLE_ADMIN ? t("roleAdmin") : t("roleUser")}
              </Badge>
              <ChevronDown aria-hidden="true" className="size-4 text-muted-foreground" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-56">
            <DropdownMenuLabel className="font-mono text-xs text-muted-foreground">{user.username}</DropdownMenuLabel>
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
