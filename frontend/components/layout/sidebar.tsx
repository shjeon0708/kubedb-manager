"use client";
import {
  Activity, Archive, Bell, BellRing, Database, LayoutDashboard, Server, Settings, type LucideIcon,
} from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { Logo } from "@/components/logo";
import { cn } from "@/lib/utils";

const NAV: { section: string; items: { href: string; label: string; icon: LucideIcon }[] }[] = [
  {
    section: "Workspace",
    items: [
      { href: "/overview", label: "Overview", icon: LayoutDashboard },
      { href: "/clusters", label: "Clusters", icon: Server },
      { href: "/databases", label: "Databases", icon: Database },
      { href: "/backups", label: "Backups", icon: Archive },
    ],
  },
  {
    section: "Operations",
    items: [
      { href: "/monitoring", label: "Monitoring", icon: Activity },
      { href: "/alerts", label: "Alerts", icon: BellRing },
      { href: "/events", label: "Events", icon: Bell },
    ],
  },
  { section: "System", items: [{ href: "/settings", label: "Settings", icon: Settings }] },
];

export function SidebarNav({ onNavigate }: { onNavigate?: () => void }) {
  const pathname = usePathname();
  return (
    <nav className="flex-1 space-y-6 overflow-y-auto px-3 py-4" aria-label="Main">
      {NAV.map((group) => (
        <div key={group.section}>
          <p className="px-2.5 pb-1.5 text-[11px] font-medium uppercase tracking-wider text-subtle">{group.section}</p>
          <ul className="space-y-0.5">
            {group.items.map(({ href, label, icon: Icon }) => {
              const active = pathname === href || pathname.startsWith(href + "/");
              return (
                <li key={href}>
                  <Link
                    href={href}
                    onClick={onNavigate}
                    aria-current={active ? "page" : undefined}
                    className={cn(
                      "flex h-8 items-center gap-2.5 rounded-md px-2.5 text-sm transition-colors",
                      active ? "bg-surface-2 font-medium text-fg" : "text-muted hover:bg-surface-2/60 hover:text-fg",
                    )}
                  >
                    <Icon className={cn("size-4", active && "text-brand")} aria-hidden />
                    {label}
                  </Link>
                </li>
              );
            })}
          </ul>
        </div>
      ))}
    </nav>
  );
}

export function Sidebar() {
  return (
    <aside className="fixed inset-y-0 left-0 z-30 hidden w-60 flex-col border-r border-border bg-surface lg:flex">
      <Link href="/overview" className="flex h-14 items-center gap-2.5 border-b border-border px-5">
        <Logo />
        <span className="font-semibold tracking-tight">KubeDB Manager</span>
      </Link>
      <SidebarNav />
      <div className="border-t border-border px-5 py-3 text-xs text-subtle">PostgreSQL · CloudNativePG</div>
    </aside>
  );
}
