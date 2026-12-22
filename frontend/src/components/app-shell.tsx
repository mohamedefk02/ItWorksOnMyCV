"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import {
  FileText,
  History,
  Layers,
  LayoutDashboard,
  LogOut,
  PlusCircle,
} from "lucide-react";
import { HealthBadge } from "@/components/health-badge";
import { apiFetch, APIError } from "@/lib/api";
import { cn } from "@/lib/utils";

const navItems = [
  { href: "/", label: "Dashboard", icon: LayoutDashboard },
  { href: "/master-cv", label: "Master CV", icon: FileText },
  { href: "/templates", label: "LaTeX Templates", icon: Layers },
  { href: "/applications/new", label: "New Application", icon: PlusCircle },
  { href: "/applications", label: "History", icon: History },
];

export function AppShell({ children }: { children: React.ReactNode }) {
  const pathname = usePathname();
  const router = useRouter();
  const [userEmail, setUserEmail] = useState<string | null>(null);
  const [checked, setChecked] = useState(false);

  const isLogin = pathname === "/login";

  useEffect(() => {
    if (isLogin) {
      setChecked(true);
      return;
    }
    let active = true;
    apiFetch<{ user: { id: string; email: string } }>("/api/v1/auth/me")
      .then((res) => {
        if (!active) return;
        setUserEmail(res.user.email);
        setChecked(true);
      })
      .catch((err) => {
        if (!active) return;
        if (err instanceof APIError && err.status === 401) {
          router.replace("/login");
        } else {
          setChecked(true);
        }
      });
    return () => {
      active = false;
    };
  }, [isLogin, router]);

  async function handleLogout() {
    try {
      await apiFetch("/api/v1/auth/logout", { method: "POST" });
    } finally {
      setUserEmail(null);
      router.push("/login");
    }
  }

  if (isLogin) {
    return <main className="min-h-screen bg-neutral-50">{children}</main>;
  }

  if (!checked) {
    return (
      <div className="flex min-h-screen items-center justify-center text-sm text-muted-foreground">
        Loading workspace…
      </div>
    );
  }

  return (
    <div className="flex min-h-screen">
      <aside className="hidden w-60 shrink-0 border-r border-border bg-neutral-50/70 md:flex md:flex-col">
        <div className="flex h-14 items-center border-b border-border px-5">
          <Link href="/" className="text-sm font-semibold tracking-tight">
            CV Tailor
          </Link>
        </div>
        <nav className="flex-1 space-y-1 p-3">
          {navItems.map((item) => {
            const Icon = item.icon;
            const active =
              item.href === "/"
                ? pathname === "/"
                : item.href === "/applications"
                  ? pathname === "/applications" ||
                    (pathname.startsWith("/applications/") && pathname !== "/applications/new")
                  : pathname.startsWith(item.href);
            return (
              <Link
                key={item.href}
                href={item.href}
                className={cn(
                  "flex items-center gap-2.5 rounded-md px-3 py-2 text-sm transition-colors",
                  active
                    ? "bg-muted font-medium text-foreground"
                    : "text-muted-foreground hover:bg-muted/70 hover:text-foreground"
                )}
              >
                <Icon className="h-4 w-4" />
                {item.label}
              </Link>
            );
          })}
        </nav>
        <div className="space-y-3 border-t border-border p-4">
          <HealthBadge />
          {userEmail && (
            <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
              <span className="truncate">{userEmail}</span>
              <button
                onClick={handleLogout}
                title="Sign out"
                className="rounded p-1 hover:bg-muted hover:text-foreground"
              >
                <LogOut className="h-3.5 w-3.5" />
              </button>
            </div>
          )}
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-14 items-center justify-between border-b border-border px-5 md:hidden">
          <Link href="/" className="text-sm font-semibold">
            CV Tailor
          </Link>
          <div className="flex items-center gap-2">
            <HealthBadge />
            {userEmail && (
              <button onClick={handleLogout} className="rounded p-1 text-muted-foreground">
                <LogOut className="h-4 w-4" />
              </button>
            )}
          </div>
        </header>
        <main className="min-w-0 flex-1 px-6 py-7 lg:px-9">{children}</main>
      </div>
    </div>
  );
}
