"use client";
import { useQuery } from "@tanstack/react-query";
import { ArrowRight, Boxes, Database, HeartPulse, Plus, Server, TriangleAlert } from "lucide-react";
import Link from "next/link";
import { UsageBar } from "@/components/charts/usage-bar";
import { EmptyState, ErrorState, PageHeader } from "@/components/page";
import { StatusBadge, StatusDot } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import { Card, CardBody, CardHeader } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, Td, Th, Tr } from "@/components/ui/table";
import { api } from "@/lib/api";
import { engineOf } from "@/lib/engines";
import { formatBytes, formatCores, formatNumber, formatSeconds, timeAgo } from "@/lib/format";
import { STATUS, STATUS_ORDER } from "@/lib/status";
import type { Overview } from "@/lib/types";
import { cn } from "@/lib/utils";

export function OverviewView() {
  const { data, error, isLoading } = useQuery({ queryKey: ["overview"], queryFn: api.overview, refetchInterval: 15_000 });

  return (
    <>
      <PageHeader
        title="Overview"
        description="Health of every database managed by KubeDB Manager."
        actions={<Button asChild><Link href="/databases/new"><Plus /> Create database</Link></Button>}
      />
      {error && <ErrorState error={error} className="mb-6" />}
      {isLoading || !data ? <OverviewSkeleton /> : <OverviewBody data={data} />}
    </>
  );
}

function StatCard({ label, value, sub, icon: Icon, tone }: { label: string; value: number | string; sub?: React.ReactNode; icon: typeof Server; tone?: string }) {
  return (
    <Card className="p-5">
      <div className="flex items-center justify-between">
        <p className="text-sm text-muted">{label}</p>
        <Icon className={cn("size-4 text-subtle", tone)} aria-hidden />
      </div>
      <p className="mt-3 text-3xl font-semibold tabular-nums tracking-tight">{value}</p>
      {sub && <p className="mt-1 text-xs text-muted">{sub}</p>}
    </Card>
  );
}

function OverviewBody({ data }: { data: Overview }) {
  const { counts } = data;
  return (
    <div className="space-y-6">
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard label="Kubernetes clusters" value={counts.clusters} icon={Server}
          sub={data.cluster ? <span className="inline-flex items-center gap-1.5"><StatusDot status={data.cluster.status} />{data.cluster.kubernetesVersion} · {data.cluster.readyNodes}/{data.cluster.nodeCount} nodes ready</span> : "Not connected"} />
        <StatCard label="Databases" value={counts.databases} icon={Database} sub={`${counts.instances} instances`} />
        <StatCard label="Healthy" value={counts.healthy} icon={HeartPulse} tone="text-st-healthy"
          sub={counts.databases ? `${Math.round((counts.healthy / counts.databases) * 100)}% of databases` : "—"} />
        <StatCard label="Needs attention" value={counts.attention} icon={TriangleAlert} tone={counts.attention ? "text-st-warning" : undefined}
          sub={<StatusDistribution byStatus={data.byStatus} total={counts.databases} />} />
      </div>

      {data.needsAttention.length > 0 && (
        <Card>
          <CardHeader title="Needs attention" description="Databases that are not fully healthy, with the most likely cause." />
          <ul className="divide-y divide-border">
            {data.needsAttention.map(({ database: d, diagnosis: dg }) => (
              <li key={d.id}>
                <Link href={`/databases/${d.namespace}/${d.name}`} className="group flex flex-col gap-3 px-5 py-4 hover:bg-surface-2/50 md:flex-row md:items-start">
                  <div className="w-56 shrink-0">
                    <div className="flex items-center gap-2">
                      <span className="font-medium">{d.name}</span>
                      <StatusBadge status={d.status} size="sm" />
                    </div>
                    <p className="mt-1 text-xs text-muted">Namespace {d.namespace} · {engineOf(d).label} {d.version} · {d.readyInstances}/{d.instances} ready</p>
                  </div>
                  <div className="min-w-0 flex-1">
                    <p className="text-sm font-medium">{dg.title}</p>
                    {dg.detail && <p className="mt-0.5 text-sm text-muted">{dg.detail}</p>}
                    {dg.action && <p className="mt-1.5 text-sm"><span className="text-subtle">Check: </span>{dg.action}</p>}
                  </div>
                  <ArrowRight className="hidden size-4 shrink-0 self-center text-subtle group-hover:text-fg md:block" />
                </Link>
              </li>
            ))}
          </ul>
        </Card>
      )}

      <Card>
        <CardHeader title="Resource usage" description="Current usage against each database's total limits (all instances)." />
        {data.usage.length === 0 ? (
          <EmptyState icon={Boxes} title={data.monitoring === "disabled" ? "Monitoring is not configured" : "No usage data yet"}
            description={data.monitoring === "disabled" ? "Set KDM_PROMETHEUS_URL to a Prometheus that scrapes the databases to see CPU, memory, connections and replication lag here." : undefined} />
        ) : (
          <Table>
            <thead>
              <tr><Th>Database</Th><Th>CPU</Th><Th>Memory</Th><Th>Storage</Th><Th className="text-right">Connections</Th><Th className="text-right">Replication lag</Th></tr>
            </thead>
            <tbody>
              {data.usage.map((u) => {
                const [ns, name] = u.id.split("/");
                const lag = u.metrics.replicationLag;
                return (
                  <Tr key={u.id} className="hover:bg-surface-2/40">
                    <Td>
                      <Link href={`/databases/${ns}/${name}`} className="flex items-center gap-2 font-medium hover:text-brand">
                        <StatusDot status={u.status} />{name}<span className="text-xs font-normal text-subtle">{ns}</span>
                      </Link>
                    </Td>
                    <Td><UsageBar used={u.metrics.cpu} limit={u.limits.cpu ?? 0} label="CPU" /><p className="mt-0.5 text-[11px] text-subtle">{formatCores(u.metrics.cpu)} / {formatCores(u.limits.cpu)}</p></Td>
                    <Td><UsageBar used={u.metrics.memory} limit={u.limits.memory ?? 0} label="Memory" /><p className="mt-0.5 text-[11px] text-subtle">{formatBytes(u.metrics.memory)} / {formatBytes(u.limits.memory)}</p></Td>
                    <Td><UsageBar used={u.metrics.storage} limit={u.limits.storage ?? 0} label="Storage" /><p className="mt-0.5 text-[11px] text-subtle">{formatBytes(u.metrics.storage)} / {formatBytes(u.limits.storage)}</p></Td>
                    <Td className="text-right tabular-nums">{formatNumber(u.metrics.connections)}</Td>
                    <Td className={cn("text-right tabular-nums", lag >= 10 ? "text-st-degraded" : lag >= 3 ? "text-st-warning" : "")}>
                      {lag >= 3 && <TriangleAlert className="mr-1 inline size-3.5" aria-label="High lag" />}
                      {formatSeconds(lag)}
                    </Td>
                  </Tr>
                );
              })}
            </tbody>
          </Table>
        )}
      </Card>

      <div className="grid grid-cols-1 gap-6 xl:grid-cols-2">
        <Card>
          <CardHeader title="Recently created" action={<Link href="/databases" className="text-xs text-muted hover:text-fg">View all</Link>} />
          {data.recentDatabases.length === 0 ? (
            <EmptyState icon={Database} title="No databases yet" action={<Button asChild size="sm"><Link href="/databases/new">Create database</Link></Button>} />
          ) : (
            <ul className="divide-y divide-border">
              {data.recentDatabases.map((d) => (
                <li key={d.id}>
                  <Link href={`/databases/${d.namespace}/${d.name}`} className="flex items-center justify-between gap-3 px-5 py-3 hover:bg-surface-2/50">
                    <div className="min-w-0">
                      <p className="truncate text-sm font-medium">{d.name}</p>
                      <p className="text-xs text-muted">{d.namespace} · {engineOf(d).label} {d.version} · {d.instances} {d.instances === 1 ? "instance" : "instances"}</p>
                    </div>
                    <div className="flex shrink-0 items-center gap-3">
                      <span className="text-xs text-subtle">{timeAgo(d.createdAt)}</span>
                      <StatusBadge status={d.status} size="sm" />
                    </div>
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </Card>
        <Card>
          <CardHeader title="Recent warnings" action={<Link href="/events" className="text-xs text-muted hover:text-fg">All events</Link>} />
          {data.recentEvents.length === 0 ? (
            <EmptyState icon={HeartPulse} title="No warnings" description="Nothing has gone wrong recently." />
          ) : (
            <ul className="divide-y divide-border">
              {data.recentEvents.map((e) => (
                <li key={e.id} className="flex gap-3 px-5 py-3">
                  <span className="mt-1.5"><StatusDot status={e.severity} /></span>
                  <div className="min-w-0 flex-1">
                    <p className="text-sm"><span className="font-medium">{e.reason}</span><span className="text-muted"> · {e.database ?? e.object}</span></p>
                    <p className="truncate text-xs text-muted">{e.message}</p>
                  </div>
                  <span className="shrink-0 text-xs text-subtle">{timeAgo(e.time)}</span>
                </li>
              ))}
            </ul>
          )}
        </Card>
      </div>
    </div>
  );
}

function StatusDistribution({ byStatus, total }: { byStatus: Overview["byStatus"]; total: number }) {
  if (!total) return <>—</>;
  return (
    <span className="mt-1 block">
      <span className="flex h-1.5 gap-0.5 overflow-hidden rounded-full" aria-hidden>
        {STATUS_ORDER.slice().reverse().map((s) => byStatus[s] ? <span key={s} className={STATUS[s].dot} style={{ flex: byStatus[s] }} /> : null)}
      </span>
      <span className="mt-1.5 flex flex-wrap gap-x-3 gap-y-0.5">
        {STATUS_ORDER.filter((s) => byStatus[s]).map((s) => (
          <span key={s} className="inline-flex items-center gap-1"><span className={cn("size-1.5 rounded-full", STATUS[s].dot)} />{byStatus[s]} {s}</span>
        ))}
      </span>
    </span>
  );
}

function OverviewSkeleton() {
  return (
    <div className="space-y-6">
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
        {[0, 1, 2, 3].map((i) => <Skeleton key={i} className="h-32" />)}
      </div>
      <Skeleton className="h-64" />
      <Card><CardBody><Skeleton className="h-40" /></CardBody></Card>
    </div>
  );
}
