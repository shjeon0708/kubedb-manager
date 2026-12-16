"use client";
import * as DropdownMenu from "@radix-ui/react-dropdown-menu";
import * as DialogPrimitive from "@radix-ui/react-dialog";
import { useQuery } from "@tanstack/react-query";
import { Bell, ChevronDown, LogOut, Menu, Moon, Server, Sun, User } from "lucide-react";
import Link from "next/link";
import { useTheme } from "next-themes";
import { useState, useSyncExternalStore } from "react";
import { Logo } from "@/components/logo";
import { useNamespace } from "@/components/providers";
import { StatusDot } from "@/components/status-badge";
import { Select } from "@/components/ui/input";
import { api } from "@/lib/api";
import { timeAgo } from "@/lib/format";
import { SidebarNav } from "./sidebar";

export function Topbar() {
  const { namespace, setNamespace, namespaces } = useNamespace();
  const { data: clusters } = useQuery({ queryKey: ["clusters"], queryFn: api.clusters, refetchInterval: 30_000 });
  const { data: info } = useQuery({ queryKey: ["system-info"], queryFn: api.systemInfo, staleTime: Infinity });
  const cluster = clusters?.[0];

  return (
    <header className="sticky top-0 z-20 flex h-14 items-center gap-3 border-b border-border bg-bg/85 px-4 backdrop-blur lg:px-6">
      <MobileNav />

      <div className="flex min-w-0 flex-1 items-center gap-2">
        <div className="hidden h-8 items-center gap-2 rounded-md border border-border bg-surface px-2.5 text-sm sm:flex" title="Kubernetes cluster">
          <Server className="size-3.5 text-muted" aria-hidden />
          {cluster && <StatusDot status={cluster.status} />}
          <span className="max-w-32 truncate">{cluster?.name ?? "…"}</span>
          <span className="hidden text-xs text-subtle sm:inline">{cluster?.kubernetesVersion}</span>
        </div>
        <label className="sr-only" htmlFor="ns-select">Namespace</label>
        <Select id="ns-select" value={namespace} onChange={(e) => setNamespace(e.target.value)} className="h-8 w-full min-w-0 max-w-44 text-sm">
          <option value="">All namespaces</option>
          {namespaces.map((ns) => <option key={ns} value={ns}>{ns}</option>)}
        </Select>
        {info?.demo && (
          <span className="hidden rounded-full border border-st-progressing/40 bg-st-progressing/10 px-2 py-0.5 text-[11px] font-medium text-st-progressing md:inline">
            DEMO
          </span>
        )}
      </div>

      <div className="ml-auto flex shrink-0 items-center gap-1">
        <Notifications />
        <ThemeToggle />
        <UserMenu />
      </div>
    </header>
  );
}

function MobileNav() {
  const [open, setOpen] = useState(false);
  return (
    <DialogPrimitive.Root open={open} onOpenChange={setOpen}>
      <DialogPrimitive.Trigger className="rounded-md p-1.5 text-muted hover:bg-surface-2 lg:hidden" aria-label="Open menu">
        <Menu className="size-5" />
      </DialogPrimitive.Trigger>
      <DialogPrimitive.Portal>
        <DialogPrimitive.Overlay className="fixed inset-0 z-40 bg-black/50 lg:hidden" />
        <DialogPrimitive.Content className="fixed inset-y-0 left-0 z-50 flex w-64 flex-col border-r border-border bg-surface lg:hidden">
          <DialogPrimitive.Title className="flex h-14 items-center gap-2.5 border-b border-border px-5 font-semibold">
            <Logo /> KubeDB Manager
          </DialogPrimitive.Title>
          <SidebarNav onNavigate={() => setOpen(false)} />
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </DialogPrimitive.Root>
  );
}

const noopSubscribe = () => () => {};

function ThemeToggle() {
  const { resolvedTheme, setTheme } = useTheme();
  // The theme is only known in the browser; render a placeholder on the server to avoid a hydration mismatch.
  const mounted = useSyncExternalStore(noopSubscribe, () => true, () => false);
  if (!mounted) return <span className="size-8" aria-hidden />;
  const dark = resolvedTheme !== "light";
  return (
    <button
      type="button"
      onClick={() => setTheme(dark ? "light" : "dark")}
      className="rounded-md p-2 text-muted hover:bg-surface-2 hover:text-fg"
      aria-label={dark ? "Switch to light theme" : "Switch to dark theme"}
    >
      {dark ? <Sun className="size-4" /> : <Moon className="size-4" />}
    </button>
  );
}

const menuItem = "flex cursor-pointer items-center gap-2 rounded px-2 py-1.5 text-sm outline-none data-[highlighted]:bg-surface-2";
const menuContent = "z-50 min-w-56 rounded-lg border border-border bg-surface p-1 shadow-xl";

function Notifications() {
  const { data: events = [] } = useQuery({
    queryKey: ["events", "warnings-menu"],
    queryFn: () => api.events({ type: "Warning", limit: 6 }),
    refetchInterval: 30_000,
  });
  const { data: alerts } = useQuery({ queryKey: ["alerts"], queryFn: api.alerts, refetchInterval: 30_000 });
  const firing = alerts?.active.filter((a) => a.state === "firing") ?? [];
  const count = firing.length + events.length;
  return (
    <DropdownMenu.Root>
      <DropdownMenu.Trigger className="relative rounded-md p-2 text-muted hover:bg-surface-2 hover:text-fg" aria-label={`Notifications (${count})`}>
        <Bell className="size-4" />
        {count > 0 && <span className="absolute right-1.5 top-1.5 size-1.5 rounded-full bg-st-failed" />}
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content align="end" sideOffset={6} className={`${menuContent} w-80`}>
          {firing.length > 0 && (
            <>
              <p className="px-2 py-1.5 text-xs font-medium text-muted">Active alerts</p>
              {firing.slice(0, 5).map((a) => (
                <DropdownMenu.Item key={a.ruleId + a.database} asChild className={`${menuItem} items-start`}>
                  <Link href="/alerts">
                    <span className="mt-1.5"><StatusDot status={a.severity === "critical" ? "Failed" : a.severity === "warning" ? "Warning" : "Progressing"} /></span>
                    <span className="min-w-0">
                      <span className="block truncate font-medium">{a.name} · {a.database}</span>
                      <span className="block truncate text-xs text-muted">{a.summary}</span>
                    </span>
                  </Link>
                </DropdownMenu.Item>
              ))}
              <DropdownMenu.Separator className="my-1 h-px bg-border" />
            </>
          )}
          <p className="px-2 py-1.5 text-xs font-medium text-muted">Recent warnings</p>
          {events.length === 0 && <p className="px-2 py-3 text-sm text-muted">No warnings. All quiet.</p>}
          {events.map((e) => (
            <DropdownMenu.Item key={e.id} asChild className={`${menuItem} items-start`}>
              <Link href={e.database ? `/databases/${e.namespace}/${e.database}?tab=events` : "/events"}>
                <span className="mt-1.5"><StatusDot status={e.severity} /></span>
                <span className="min-w-0">
                  <span className="block truncate font-medium">{e.reason} · {e.database ?? e.object}</span>
                  <span className="block truncate text-xs text-muted">{e.message}</span>
                  <span className="text-[11px] text-subtle">{timeAgo(e.time)}</span>
                </span>
              </Link>
            </DropdownMenu.Item>
          ))}
          <DropdownMenu.Separator className="my-1 h-px bg-border" />
          <DropdownMenu.Item asChild className={menuItem}>
            <Link href="/events">View all events</Link>
          </DropdownMenu.Item>
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  );
}

function UserMenu() {
  const { data: me } = useQuery({ queryKey: ["me"], queryFn: api.me, staleTime: Infinity });
  return (
    <DropdownMenu.Root>
      <DropdownMenu.Trigger className="ml-1 flex items-center gap-2 rounded-md py-1 pl-1 pr-2 hover:bg-surface-2" aria-label="Account">
        <span className="flex size-7 items-center justify-center rounded-full bg-brand/15 text-xs font-semibold uppercase text-brand">
          {me?.name?.[0] ?? <User className="size-3.5" />}
        </span>
        <span className="hidden text-sm sm:inline">{me?.name}</span>
        <ChevronDown className="size-3.5 text-muted" />
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content align="end" sideOffset={6} className={menuContent}>
          <div className="px-2 py-1.5">
            <p className="text-sm font-medium">{me?.name}</p>
            <p className="text-xs text-muted">Role: {me?.role}</p>
          </div>
          <DropdownMenu.Separator className="my-1 h-px bg-border" />
          <DropdownMenu.Item asChild className={menuItem}><Link href="/settings">Settings</Link></DropdownMenu.Item>
          <DropdownMenu.Item
            className={`${menuItem} text-st-failed`}
            onSelect={async () => {
              await api.logout().catch(() => {});
              // Full reload so no cached data from the session survives sign-out.
              // eslint-disable-next-line @next/next/no-location-assign-relative-destination
              window.location.href = "/login";
            }}
          >
            <LogOut className="size-4" /> Sign out
          </DropdownMenu.Item>
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  );
}
