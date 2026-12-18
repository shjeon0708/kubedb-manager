"use client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  Activity, Archive, Bell, Cpu, Database as DbIcon, FileCode2, HardDrive, LayoutGrid, Lightbulb, Lock, Server, Settings2, Trash2,
} from "lucide-react";
import { useRouter } from "next/navigation";
import { useState, useSyncExternalStore } from "react";
import { toast } from "sonner";
import { CodeBlock, CopyValue } from "@/components/copy";
import { EditDialog } from "@/components/database/edit-dialog";
import { EventsList } from "@/components/database/events-list";
import { MetricsGrid } from "@/components/database/metrics-grid";
import { EmptyState, ErrorState, KeyValue, PageHeader } from "@/components/page";
import { StatusBadge } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import { Card, CardBody, CardHeader } from "@/components/ui/card";
import { Dialog, DialogContent, DialogTrigger } from "@/components/ui/dialog";
import { Field, Input, Select } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, Td, Th, Tr } from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { api } from "@/lib/api";
import { engineOf } from "@/lib/engines";
import { formatDateTime, timeAgo } from "@/lib/format";
import { RANGES } from "@/lib/metrics";
import { STATUS } from "@/lib/status";
import type { DatabaseDetail } from "@/lib/types";
import { cn } from "@/lib/utils";

const noopSubscribe = () => () => {};

const TABS = ["overview", "instances", "metrics", "configuration", "backups", "events", "yaml"] as const;
type Tab = (typeof TABS)[number];

export function DatabaseDetailView({ namespace, name }: { namespace: string; name: string }) {
  const { data: db, error, isLoading } = useQuery({
    queryKey: ["database", namespace, name],
    queryFn: () => api.database(namespace, name),
    refetchInterval: (q) => (q.state.data?.status === "Progressing" ? 3_000 : 10_000),
  });
  // Deep links such as ?tab=events (from notifications) pick the initial tab.
  const urlTab = useSyncExternalStore(noopSubscribe, () => new URLSearchParams(window.location.search).get("tab"), () => null);
  const [chosen, setTab] = useState<Tab | null>(null);
  const tab: Tab = chosen ?? (TABS.includes(urlTab as Tab) ? (urlTab as Tab) : "overview");
  const changeTab = (t: string) => {
    setTab(t as Tab);
    const url = new URL(window.location.href);
    url.searchParams.set("tab", t);
    window.history.replaceState(null, "", url);
  };

  const crumbs = [{ label: "Databases", href: "/databases" }, { label: namespace }, { label: name }];
  if (error) return <><PageHeader title={name} breadcrumbs={crumbs} /><ErrorState error={error} /></>;
  if (isLoading || !db) return <><PageHeader title={name} breadcrumbs={crumbs} /><Skeleton className="h-40" /></>;

  return (
    <>
      <PageHeader
        breadcrumbs={crumbs}
        title={<span className="flex flex-wrap items-center gap-3">{db.name}<StatusBadge status={db.status} /></span>}
        description={
          <span className="flex flex-wrap gap-x-4 gap-y-1">
            <span>{engineOf(db).label} {db.version}</span>
            <span>Namespace {db.namespace}</span>
            <span>{db.readyInstances}/{db.instances} instances ready</span>
            <span title={formatDateTime(db.createdAt)}>Created {timeAgo(db.createdAt)}</span>
          </span>
        }
        actions={db.managed ? <div className="flex gap-2"><EditDialog db={db} /><DeleteDialog db={db} /></div> : <span className="flex items-center gap-1.5 text-xs text-muted"><Lock className="size-3.5" /> Created outside KubeDB Manager · read-only</span>}
      />

      <Tabs value={tab} onValueChange={changeTab}>
        <TabsList>
          <TabsTrigger value="overview"><LayoutGrid /> Overview</TabsTrigger>
          <TabsTrigger value="instances"><Server /> Instances</TabsTrigger>
          <TabsTrigger value="metrics"><Activity /> Metrics</TabsTrigger>
          <TabsTrigger value="configuration"><Settings2 /> Configuration</TabsTrigger>
          <TabsTrigger value="backups"><Archive /> Backups</TabsTrigger>
          <TabsTrigger value="events"><Bell /> Events</TabsTrigger>
          <TabsTrigger value="yaml"><FileCode2 /> YAML</TabsTrigger>
        </TabsList>
        <TabsContent value="overview"><OverviewTab db={db} /></TabsContent>
        <TabsContent value="instances"><InstancesTab db={db} /></TabsContent>
        <TabsContent value="metrics"><MetricsTab db={db} /></TabsContent>
        <TabsContent value="configuration"><ConfigurationTab db={db} /></TabsContent>
        <TabsContent value="backups"><BackupsTab db={db} /></TabsContent>
        <TabsContent value="events"><EventsTab db={db} /></TabsContent>
        <TabsContent value="yaml"><YamlTab db={db} /></TabsContent>
      </Tabs>
    </>
  );
}

function OverviewTab({ db }: { db: DatabaseDetail }) {
  const primary = db.instanceList.find((i) => i.role === "primary");
  return (
    <div className="space-y-6">
      {db.diagnoses.length > 0 && (
        <Card>
          <CardHeader title={<span className="flex items-center gap-2"><Lightbulb className="size-4 text-st-warning" /> Diagnosis</span>}
            description="What KubeDB Manager found and what to check." />
          <ul className="divide-y divide-border">
            {db.diagnoses.map((d) => {
              const s = STATUS[d.severity];
              return (
                <li key={d.code + d.title} className="flex gap-3 px-5 py-4">
                  <s.icon className={cn("mt-0.5 size-4 shrink-0", s.text)} aria-label={s.label} />
                  <div>
                    <p className="text-sm font-medium">{d.title}</p>
                    <p className="mt-0.5 text-sm text-muted">{d.detail}</p>
                    <p className="mt-1.5 text-sm"><span className="text-subtle">Check: </span>{d.action}</p>
                  </div>
                </li>
              );
            })}
          </ul>
        </Card>
      )}

      <div className="grid grid-cols-1 gap-6 xl:grid-cols-3">
        <Card className="xl:col-span-2">
          <CardHeader title="Summary" />
          <CardBody>
            <KeyValue items={[
              { label: "Status", value: <StatusBadge status={db.status} size="sm" /> },
              { label: "Operator phase", value: db.phase || "Waiting for operator" },
              { label: "Current primary", value: db.currentPrimary ? <span className="font-mono text-[13px]">{db.currentPrimary}</span> : "—" },
              { label: "Engine", value: `${engineOf(db).label} ${db.version}` },
              { label: "Instances", value: `${db.readyInstances} of ${db.instances} ready` },
              { label: "Primary node", value: primary?.node ?? "—" },
              { label: "CPU per instance", value: `${db.resources.cpuRequest} request / ${db.resources.cpuLimit} limit` },
              { label: "Memory per instance", value: `${db.resources.memoryRequest} request / ${db.resources.memoryLimit} limit` },
              { label: "Storage per instance", value: `${db.storage.size}${db.storage.storageClass ? ` · ${db.storage.storageClass}` : ""}` },
            ]} />
          </CardBody>
        </Card>
        <Card>
          <CardHeader title="Connection" description="Passwords stay in the Secret; they are never shown here." />
          <CardBody className="space-y-3 text-sm">
            <ConnRow label="Read-write" value={db.connection.readWriteService} />
            <ConnRow label={db.engine === "mysql" ? "Any instance" : "Read-only"} value={db.connection.readOnlyService} />
            <ConnRow label="Port" value={String(db.connection.port)} />
            <ConnRow label="Database" value={db.connection.database} />
            <ConnRow label="User" value={db.connection.user} />
            <ConnRow label="Secret" value={db.connection.secretName} />
            <div className="border-t border-border pt-3">
              <p className="mb-1 text-xs text-muted">Read the password</p>
              <CopyValue value={`kubectl get secret ${db.connection.secretName} -n ${db.namespace} -o jsonpath='{.data.password}' | base64 -d`} />
            </div>
          </CardBody>
        </Card>
      </div>
    </div>
  );
}

function ConnRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-center justify-between gap-3">
      <span className="shrink-0 text-muted">{label}</span>
      <CopyValue value={value} />
    </div>
  );
}

function InstancesTab({ db }: { db: DatabaseDetail }) {
  if (db.instanceList.length === 0) {
    return <Card><EmptyState icon={Server} title="No instances yet" description={`${engineOf(db).operator} creates the primary first, then joins the replicas one by one.`} /></Card>;
  }
  return (
    <Card>
      <Table>
        <thead>
          <tr><Th>Instance</Th><Th>Role</Th><Th>Status</Th><Th>Restarts</Th><Th>Node</Th><Th>Volume</Th><Th>Age</Th></tr>
        </thead>
        <tbody>
          {db.instanceList.map((i) => (
            <Tr key={i.name}>
              <Td className="font-mono text-[13px]">{i.name}<p className="font-sans text-xs text-subtle">{i.podIP}</p></Td>
              <Td>
                <span className={cn("rounded px-1.5 py-0.5 text-xs font-medium", i.role === "primary" ? "bg-brand/12 text-brand" : "bg-surface-2 text-muted")}>
                  {i.role === "primary" ? "Primary" : "Replica"}
                </span>
              </Td>
              <Td><StatusBadge status={i.status} size="sm" /><p className="mt-0.5 text-xs text-subtle">{i.phase}</p></Td>
              <Td className="tabular-nums">
                {i.restarts}
                {i.lastTermination && <p className="text-xs text-st-failed">Last exit: {i.lastTermination}</p>}
              </Td>
              <Td className="text-muted">{i.node ?? "—"}</Td>
              <Td>
                <span className="inline-flex items-center gap-1.5 text-sm"><HardDrive className="size-3.5 text-subtle" />{i.storageSize ?? "—"}</span>
                <p className={cn("text-xs", i.pvcPhase === "Bound" ? "text-subtle" : "text-st-warning")}>{i.pvc} · {i.pvcPhase ?? "—"}</p>
              </Td>
              <Td className="text-muted">{timeAgo(i.createdAt)}</Td>
            </Tr>
          ))}
        </tbody>
      </Table>
    </Card>
  );
}

function MetricsTab({ db }: { db: DatabaseDetail }) {
  const [range, setRange] = useState("1h");
  return (
    <div className="space-y-4">
      <div className="flex items-center justify-end gap-2">
        <label htmlFor="range" className="text-sm text-muted">Time range</label>
        <Select id="range" value={range} onChange={(e) => setRange(e.target.value)} className="w-48">
          {RANGES.map((r) => <option key={r.value} value={r.value}>{r.label}</option>)}
        </Select>
      </div>
      <MetricsGrid namespace={db.namespace} name={db.name} engine={db.engine} range={range} />
    </div>
  );
}

function ConfigurationTab({ db }: { db: DatabaseDetail }) {
  return (
    <div className="grid grid-cols-1 gap-6 xl:grid-cols-2">
      <Card>
        <CardHeader title={<span className="flex items-center gap-2"><Cpu className="size-4 text-muted" /> Compute</span>} />
        <CardBody>
          <KeyValue columns={2} items={[
            { label: "CPU request", value: db.resources.cpuRequest || "—" },
            { label: "CPU limit", value: db.resources.cpuLimit || "—" },
            { label: "Memory request", value: db.resources.memoryRequest || "—" },
            { label: "Memory limit", value: db.resources.memoryLimit || "—" },
            { label: "Image", value: <span className="font-mono text-xs">{db.image}</span> },
            { label: "Instances", value: db.instances },
          ]} />
        </CardBody>
      </Card>
      <Card>
        <CardHeader title={<span className="flex items-center gap-2"><DbIcon className="size-4 text-muted" /> Storage &amp; bootstrap</span>} />
        <CardBody>
          <KeyValue columns={2} items={[
            { label: "Size per instance", value: db.storage.size },
            { label: "StorageClass", value: db.storage.storageClass || "cluster default" },
            { label: "Database", value: db.connection.database },
            { label: "Owner", value: db.connection.user },
          ]} />
        </CardBody>
      </Card>
      <Card className="xl:col-span-2">
        <CardHeader title="Conditions" description={`Status conditions reported by ${engineOf(db).operator}.`} />
        {db.conditions.length === 0 ? (
          <CardBody className="text-sm text-muted">No conditions reported yet.</CardBody>
        ) : (
          <Table>
            <thead><tr><Th>Type</Th><Th>Status</Th><Th>Reason</Th><Th>Message</Th><Th>Since</Th></tr></thead>
            <tbody>
              {db.conditions.map((c) => (
                <Tr key={c.type}>
                  <Td className="font-medium">{c.type}</Td>
                  <Td>{c.status}</Td>
                  <Td className="text-muted">{c.reason}</Td>
                  <Td className="text-muted">{c.message}</Td>
                  <Td className="text-muted">{timeAgo(c.lastTransitionTime)}</Td>
                </Tr>
              ))}
            </tbody>
          </Table>
        )}
      </Card>
      <Card className="xl:col-span-2">
        <CardHeader title={`${engineOf(db).label} settings`} description="Settings changed from their defaults. Use Edit & scale to change them." />
        <CardBody>
          {Object.keys(db.parameters).length === 0
            ? <p className="text-sm text-muted">All settings are at their defaults.</p>
            : <KeyValue items={Object.entries(db.parameters).map(([label, value]) => ({ label, value }))} />}
        </CardBody>
      </Card>
    </div>
  );
}

function BackupsTab({ db }: { db: DatabaseDetail }) {
  return (
    <Card>
      <CardHeader title="Backup policy" />
      <CardBody>
        {db.backup?.enabled ? (
          <KeyValue items={[
            { label: "Method", value: "Volume snapshot" },
            { label: "Schedule", value: db.backup.schedule },
            { label: "Retention", value: `${db.backup.retentionDays} days` },
            { label: "VolumeSnapshotClass", value: db.backup.snapshotClass || "cluster default" },
            { label: "ScheduledBackup", value: <span className="font-mono text-xs">{db.name}-scheduled</span> },
          ]} />
        ) : (
          <EmptyState icon={Archive} title="Backups are not enabled" description={engineOf(db).backups ? "This database has no scheduled backup. Backup history and restore-to-new-database are part of the Backup & Recovery module." : `Scheduled backups are not available for ${engineOf(db).label} yet. Export important data yourself, for example with mysqldump.`} />
        )}
      </CardBody>
    </Card>
  );
}

function EventsTab({ db }: { db: DatabaseDetail }) {
  const { data, error, isLoading } = useQuery({
    queryKey: ["database-events", db.namespace, db.name],
    queryFn: () => api.databaseEvents(db.namespace, db.name),
    refetchInterval: 15_000,
  });
  if (error) return <ErrorState error={error} />;
  return <Card>{isLoading || !data ? <CardBody><Skeleton className="h-32" /></CardBody> : <EventsList events={data} />}</Card>;
}

function YamlTab({ db }: { db: DatabaseDetail }) {
  const { data, error } = useQuery({ queryKey: ["manifest", db.namespace, db.name], queryFn: () => api.manifest(db.namespace, db.name) });
  return (
    <div className="space-y-3">
      <p className="text-sm text-muted">
        The {engineOf(db).operator} resource behind this database, as stored in Kubernetes. Everything in this UI maps to fields here.
      </p>
      {error ? <ErrorState error={error} /> : data ? <CodeBlock code={data.yaml} title={`${db.namespace}/${db.name} · ${engineOf(db).resource}`} /> : <Skeleton className="h-96" />}
    </div>
  );
}

function DeleteDialog({ db }: { db: DatabaseDetail }) {
  const router = useRouter();
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const [confirm, setConfirm] = useState("");
  const del = useMutation({
    mutationFn: () => api.deleteDatabase(db.namespace, db.name, confirm),
    onSuccess: () => {
      toast.success(`Deleted ${db.name}`);
      qc.invalidateQueries({ queryKey: ["databases"] });
      qc.invalidateQueries({ queryKey: ["overview"] });
      router.push("/databases");
    },
    onError: (e) => toast.error("Delete failed", { description: (e as Error).message }),
  });
  return (
    <Dialog open={open} onOpenChange={(o) => { setOpen(o); setConfirm(""); }}>
      <DialogTrigger asChild><Button variant="danger-outline" size="sm"><Trash2 /> Delete</Button></DialogTrigger>
      <DialogContent title={`Delete ${db.name}?`} description="This removes the database, its pods and its credentials Secrets.">
        <form onSubmit={(e) => { e.preventDefault(); del.mutate(); }}>
          <div className="space-y-4 px-5 py-4">
            <div className="rounded-md border border-st-failed/30 bg-st-failed/5 px-3 py-2.5 text-sm">
              Volumes are removed according to the StorageClass reclaim policy. With <code className="font-mono text-xs">Delete</code>, the data is gone for good.
              {db.backup?.enabled ? " Check that a recent backup exists first." : " This database has no scheduled backups."}
            </div>
            <Field label={`Type ${db.name} to confirm`} htmlFor="confirm">
              <Input id="confirm" value={confirm} onChange={(e) => setConfirm(e.target.value)} autoComplete="off" autoFocus />
            </Field>
          </div>
          <div className="flex justify-end gap-2 border-t border-border px-5 py-3">
            <Button type="button" variant="secondary" onClick={() => setOpen(false)}>Cancel</Button>
            <Button type="submit" variant="danger" disabled={confirm !== db.name || del.isPending}>
              {del.isPending ? "Deleting…" : "Delete database"}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}

