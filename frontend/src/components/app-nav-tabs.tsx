"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { cn } from "@/lib/utils";

export function ApplicationTabs({ appId }: { appId: string }) {
  const pathname = usePathname();
  const base = `/applications/${appId}`;
  const tabs = [
    { href: base, label: "Overview" },
    { href: `${base}/research`, label: "Research" },
    { href: `${base}/analysis`, label: "Job Analysis" },
    { href: `${base}/matching`, label: "Matching" },
    { href: `${base}/editor`, label: "Tailor & Preview" },
    { href: `${base}/exports`, label: "Exports" },
  ];

  return (
    <div className="flex flex-wrap gap-1 border-b border-border pb-2">
      {tabs.map((tab) => {
        const active = pathname === tab.href;
        return (
          <Link
            key={tab.href}
            href={tab.href}
            className={cn(
              "rounded-md px-3 py-1.5 text-sm transition-colors",
              active
                ? "bg-primary text-primary-foreground font-medium"
                : "text-muted-foreground hover:bg-muted hover:text-foreground"
            )}
          >
            {tab.label}
          </Link>
        );
      })}
    </div>
  );
}
