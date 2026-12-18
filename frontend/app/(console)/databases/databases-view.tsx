"use client";
import { useQuery } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, Database, Plus, Search } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useMemo, useState } from "react";
import { EmptyState, ErrorState, PageHeader } from "@/components/page";
import { useNamespace } from "@/components/providers";
import { StatusBadge } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input, Select } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, Td, Th, Tr } from "@/components/ui/table";
import { api } from "@/lib/api";
import { engineOf } from "@/lib/engines";
import { parseQuantity, timeAgo } from "@/lib/format";
import { STATUS_ORDER } from "@/lib/status";
import type { Database as DB, Status } from "@/lib/types";

type SortKey = "name" | "version" | "instances" | "status" | "storage" | "createdAt";

const sorters: Record<SortKey, (a: DB, b: DB) => number> = {
  name: (a, b) => a.name.localeCompare(b.name),
  version: (a, b) => a.engine.localeCompare(b.engine) || parseFloat(a.version) - parseFloat(b.version),
  instances: (a, b) => a.instances - b.instances,
  status: (a, b) => STATUS_ORDER.indexOf(a.status) - STATUS_ORDER.indexOf(b.status),
  storage: (a, b) => parseQuantity(a.storage.size) - parseQuantity(b.storage.size),
  createdAt: (a, b) => a.createdAt.localeCompare(b.createdAt),
};

export function DatabasesView() {
  const router = useRouter();
  const { namespace } = useNamespace();
  const { data, error, isLoading } = useQuery({
    queryKey: ["databases", namespace],
    queryFn: () => api.databases(namespace || undefined),
    refetchInterval: 10_000,
  });
  const [query, setQuery] = useState("");
  const [statusFilter, setStatusFilter] = useState<Status | "">("");
  const [sort, setSort] = useState<{ key: SortKey; dir: 1 | -1 }>({ key: "name", dir: 1 });

  const rows = useMemo(() => {
    const q = query.trim().toLowerCase();
    return (data ?? [])
      .filter((d) => !statusFilter || d.status === statusFilter)
      .filter((d) => !q || d.name.includes(q) || d.namespace.includes(q))
      .sort((a, b) => sorters[sort.key](a, b) * sort.dir);
  }, [data, query, statusFilter, sort]);

  const header = (key: SortKey, label: string, className?: string) => (
    <Th className={className} aria-sort={sort.key === key ? (sort.dir === 1 ? "ascending" : "descending") : "none"}>
      <button type="button" className="inline-flex items-center gap-1 uppercase hover:text-fg"
        onClick={() => setSort((s) => ({ key, dir: s.key === key ? ((-s.dir) as 1 | -1) : 1 }))}>
        {label}
        {sort.key === key && (sort.dir === 1 ? <ArrowUp className="size-3" /> : <ArrowDown className="size-3" />)}
      </button>
    </Th>
  );

  return (
    <>
      <PageHeader
        title="Databases"
        description={namespace ? `Databases in namespace ${namespace}.` : "Databases in all managed namespaces."}
        actions={<Button asChild><Link href="/databases/new"><Plus /> Create database</Link></Button>}
      />
      {error && <ErrorState error={error} className="mb-4" />}
      <Card>
        <div className="flex flex-wrap items-center gap-3 border-b border-border p-3">
          <div className="relative min-w-56 flex-1 sm:max-w-xs">
            <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-subtle" aria-hidden />
            <Input placeholder="Search by name or namespace" value={query} onChange={(e) => setQuery(e.target.value)} className="pl-9" aria-label="Search databases" />
          </div>
          <Select value={statusFilter} onChange={(e) => setStatusFilter(e.target.value as Status | "")} className="w-40" aria-label="Filter by status">
            <option value="">All statuses</option>
            {STATUS_ORDER.map((s) => <option key={s} value={s}>{s}</option>)}
          </Select>
          <span className="ml-auto text-xs text-muted">{rows.length} of {data?.length ?? 0}</span>
        </div>

        {isLoading ? (
          <div className="space-y-2 p-4">{[0, 1, 2, 3].map((i) => <Skeleton key={i} className="h-10" />)}</div>
        ) : rows.length === 0 ? (
          data?.length ? (
            <EmptyState icon={Search} title="No databases match these filters" />
          ) : (
            <EmptyState icon={Database} title="No databases yet"
              description="Create a PostgreSQL or MySQL database. KubeDB Manager writes one Kubernetes resource and the operator does the rest."
              action={<Button asChild><Link href="/databases/new"><Plus /> Create database</Link></Button>} />
          )
        ) : (
          <Table>
            <thead>
              <tr>
                {header("name", "Name")}
                <Th>Namespace</Th>
                {header("version", "Version")}
                {header("instances", "Instances")}
                {header("status", "Status")}
                {header("storage", "Storage")}
                <Th>Primary</Th>
                {header("createdAt", "Created")}
              </tr>
            </thead>
            <tbody>
              {rows.map((d) => (
                <Tr key={d.id} className="cursor-pointer hover:bg-surface-2/50" onClick={() => router.push(`/databases/${d.namespace}/${d.name}`)}>
                  <Td>
                    <Link href={`/databases/${d.namespace}/${d.name}`} className="font-medium hover:text-brand" onClick={(e) => e.stopPropagation()}>{d.name}</Link>
                    {!d.managed && <span className="ml-2 rounded border border-border px-1.5 py-0.5 text-[10px] text-muted" title="Not created by KubeDB Manager; read-only">external</span>}
                  </Td>
                  <Td className="text-muted">{d.namespace}</Td>
                  <Td><span className="rounded bg-surface-2 px-1.5 py-0.5 font-mono text-xs">{engineOf(d).short} {d.version}</span></Td>
                  <Td className="tabular-nums">{d.readyInstances}/{d.instances}</Td>
                  <Td><StatusBadge status={d.status} size="sm" /></Td>
                  <Td className="tabular-nums">{d.storage.size}<span className="text-xs text-subtle"> × {d.instances}</span></Td>
                  <Td className="font-mono text-xs text-muted">{d.currentPrimary ?? "—"}</Td>
                  <Td className="text-muted">{timeAgo(d.createdAt)}</Td>
                </Tr>
              ))}
            </tbody>
          </Table>
        )}
      </Card>
    </>
  );
}
