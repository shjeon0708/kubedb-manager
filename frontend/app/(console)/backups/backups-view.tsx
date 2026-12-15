"use client";
import { useQuery } from "@tanstack/react-query";
import { Archive, History, RotateCcw, ShieldCheck } from "lucide-react";
import Link from "next/link";
import { EmptyState, PageHeader } from "@/components/page";
import { useNamespace } from "@/components/providers";
import { StatusBadge } from "@/components/status-badge";
import { Card, CardHeader } from "@/components/ui/card";
import { Table, Td, Th, Tr } from "@/components/ui/table";
import { api } from "@/lib/api";
import { timeAgo } from "@/lib/format";

const SCHEDULE_LABEL: Record<string, string> = { hourly: "Hourly", daily: "Daily 03:00", weekly: "Weekly, Sun 03:00" };

export function BackupsView() {
  const { namespace } = useNamespace();
  const { data: dbs = [] } = useQuery({ queryKey: ["databases", namespace], queryFn: () => api.databases(namespace || undefined) });
  const { data: events = [] } = useQuery({ queryKey: ["events", namespace, "backup"], queryFn: () => api.events({ namespace: namespace || undefined, limit: 300 }) });
  const backupEvents = events.filter((e) => e.category === "Backup");
  const protectedCount = dbs.filter((d) => d.backup?.enabled).length;

  return (
    <>
      <PageHeader title="Backup & recovery" description="Backup policies per database. Restores create a new database, never overwrite a running one." />
      <div className="mb-6 grid grid-cols-1 gap-4 md:grid-cols-3">
        <Card className="p-5"><p className="text-sm text-muted">Protected databases</p><p className="mt-2 text-3xl font-semibold tabular-nums">{protectedCount}<span className="text-base text-subtle"> / {dbs.length}</span></p></Card>
        <Card className="p-5"><p className="text-sm text-muted">Backup failures (recent events)</p><p className="mt-2 text-3xl font-semibold tabular-nums">{backupEvents.filter((e) => e.type === "Warning").length}</p></Card>
        <Card className="p-5"><p className="text-sm text-muted">Restore policy</p><p className="mt-2 flex items-center gap-2 text-sm"><ShieldCheck className="size-4 text-st-healthy" />Restore into a new database only</p></Card>
      </div>

      <Card className="mb-6">
        <CardHeader title="Backup policies" />
        <Table>
          <thead><tr><Th>Database</Th><Th>Status</Th><Th>Method</Th><Th>Schedule</Th><Th>Retention</Th></tr></thead>
          <tbody>
            {dbs.map((d) => (
              <Tr key={d.id}>
                <Td><Link href={`/databases/${d.namespace}/${d.name}?tab=backups`} className="font-medium hover:text-brand">{d.name}</Link><span className="ml-2 text-xs text-subtle">{d.namespace}</span></Td>
                <Td>{d.backup?.enabled ? <StatusBadge status="Healthy" size="sm" /> : <span className="text-sm text-st-warning">Not protected</span>}</Td>
                <Td className="text-muted">{d.backup?.enabled ? "Volume snapshot" : "—"}</Td>
                <Td>{d.backup?.enabled ? SCHEDULE_LABEL[d.backup.schedule ?? ""] ?? d.backup.schedule : "—"}</Td>
                <Td>{d.backup?.enabled ? `${d.backup.retentionDays} days` : "—"}</Td>
              </Tr>
            ))}
          </tbody>
        </Table>
      </Card>

      <div className="grid grid-cols-1 gap-6 xl:grid-cols-2">
        <Card>
          <CardHeader title={<span className="flex items-center gap-2"><History className="size-4 text-muted" />Recent backup activity</span>} />
          {backupEvents.length === 0 ? <EmptyState icon={Archive} title="No backup activity in the event window" /> : (
            <ul className="divide-y divide-border">
              {backupEvents.map((e) => (
                <li key={e.id} className="flex items-start justify-between gap-3 px-5 py-3">
                  <div className="min-w-0"><p className="text-sm font-medium">{e.database ?? e.object}</p><p className="truncate text-xs text-muted">{e.message}</p></div>
                  <div className="flex shrink-0 items-center gap-3"><span className="text-xs text-subtle">{timeAgo(e.time)}</span><StatusBadge status={e.severity} size="sm" /></div>
                </li>
              ))}
            </ul>
          )}
        </Card>
        <Card>
          <CardHeader title={<span className="flex items-center gap-2"><RotateCcw className="size-4 text-muted" />Recovery</span>} />
          <EmptyState icon={RotateCcw} title="Restore wizard is coming in milestone 4"
            description="Pick a backup, choose a target namespace and a new name, and KubeDB Manager bootstraps a new CloudNativePG cluster from it. Overwriting an existing database will not be offered." />
        </Card>
      </div>
    </>
  );
}
