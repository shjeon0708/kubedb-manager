"use client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, ChevronLeft, ChevronRight, Code2, Info, Rocket } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useMemo, useState } from "react";
import { toast } from "sonner";
import { CodeBlock } from "@/components/copy";
import { KeyValue, PageHeader } from "@/components/page";
import { useNamespace } from "@/components/providers";
import { Button } from "@/components/ui/button";
import { Card, CardBody, CardHeader } from "@/components/ui/card";
import { Field, Input, Select } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { api, ApiError } from "@/lib/api";
import { ENGINES } from "@/lib/engines";
import { formatBytes, parseQuantity } from "@/lib/format";
import type { CreateDatabaseRequest } from "@/lib/types";
import { cn } from "@/lib/utils";

const STEPS = [
  { id: "basics", title: "Basics", description: "Engine, name and version" },
  { id: "instances", title: "Instances", description: "Topology and compute" },
  { id: "storage", title: "Storage", description: "Volume size and class" },
  { id: "backup", title: "Backup", description: "Schedule and retention" },
  { id: "review", title: "Review", description: "Confirm and create" },
] as const;

const NAME_RE = /^[a-z]([a-z0-9-]{0,38}[a-z0-9])?$/;
const IDENT_RE = /^[a-z_][a-z0-9_]{0,62}$/;

type Errors = Record<string, string>;

function validateStep(step: number, f: CreateDatabaseRequest): Errors {
  const e: Errors = {};
  const engine = ENGINES[f.engine];
  if (step === 0) {
    if (!NAME_RE.test(f.name)) e.name = "1-40 lowercase letters, digits or hyphens, starting with a letter";
    else if (f.name.endsWith("-mysql")) e.name = "Names ending in -mysql are reserved";
    if (!f.namespace) e.namespace = "Choose a namespace";
    if (!IDENT_RE.test(f.database) || engine.reservedDatabases.includes(f.database)) e.database = "Lowercase identifier, not a reserved name";
    if (!IDENT_RE.test(f.owner) || engine.reservedUsers.includes(f.owner)) e.owner = "Lowercase identifier, not a reserved role";
  }
  if (step === 1) {
    if (!engine.counts.includes(f.instances)) e.instances = engine.countHint;
    const r = f.resources;
    if (parseQuantity(r.cpuRequest) <= 0) e["resources.cpuRequest"] = "Use a quantity such as 500m or 2";
    if (parseQuantity(r.cpuLimit) < parseQuantity(r.cpuRequest)) e["resources.cpuLimit"] = "Limit must be ≥ request";
    if (parseQuantity(r.memoryRequest) <= 0) e["resources.memoryRequest"] = "Use a quantity such as 2Gi";
    else if (engine.minMemory && parseQuantity(r.memoryRequest) < parseQuantity(engine.minMemory)) e["resources.memoryRequest"] = `${engine.label} needs at least ${engine.minMemory}`;
    if (parseQuantity(r.memoryLimit) < parseQuantity(r.memoryRequest)) e["resources.memoryLimit"] = "Limit must be ≥ request";
  }
  if (step === 2 && parseQuantity(f.storage.size) < parseQuantity(engine.minStorage)) e["storage.size"] = `At least ${engine.minStorage}`;
  if (step === 3 && f.backup.enabled && (!f.backup.retentionDays || f.backup.retentionDays < 1 || f.backup.retentionDays > 365)) {
    e["backup.retentionDays"] = "Between 1 and 365 days";
  }
  return e;
}

/** Maps a server field key to the wizard step that owns it. */
function stepOf(field: string): number {
  if (["engine", "name", "namespace", "version", "database", "owner"].includes(field)) return 0;
  if (field === "instances" || field.startsWith("resources")) return 1;
  if (field.startsWith("storage")) return 2;
  if (field.startsWith("backup")) return 3;
  return 4;
}

export function CreateWizard() {
  const router = useRouter();
  const qc = useQueryClient();
  const { namespace, namespaces } = useNamespace();
  const { data: info } = useQuery({ queryKey: ["system-info"], queryFn: api.systemInfo, staleTime: Infinity });
  const { data: cluster } = useQuery({ queryKey: ["cluster", "local"], queryFn: () => api.cluster("local") });
  const { data: storageClasses = [] } = useQuery({ queryKey: ["storageclasses"], queryFn: api.storageClasses });

  const [step, setStep] = useState(0);
  const [errors, setErrors] = useState<Errors>({});
  const [preset, setPreset] = useState("standard");
  const [draft, setForm] = useState<CreateDatabaseRequest>({
    engine: "postgresql",
    name: "",
    namespace: "",
    version: "16",
    instances: 2,
    resources: { cpuRequest: "500m", cpuLimit: "500m", memoryRequest: "1Gi", memoryLimit: "1Gi" },
    storage: { size: "10Gi", storageClass: "" },
    database: "app",
    owner: "app",
    backup: { enabled: false, schedule: "daily", retentionDays: 7, snapshotClass: "" },
  });

  // Until the user picks one, use the namespace chosen in the top bar, then the first managed one.
  const form = useMemo(
    () => ({ ...draft, namespace: draft.namespace || namespace || namespaces[0] || "" }),
    [draft, namespace, namespaces],
  );

  const set = <K extends keyof CreateDatabaseRequest>(k: K, v: CreateDatabaseRequest[K]) => setForm((f) => ({ ...f, [k]: v }));
  const setRes = (k: keyof CreateDatabaseRequest["resources"], v: string) => setForm((f) => ({ ...f, resources: { ...f.resources, [k]: v } }));

  const engine = ENGINES[form.engine];
  const versionsOf = (id: string) => info?.engines.find((e) => e.id === id)?.versions ?? [];
  const installed = (id: string) => cluster?.operators.find((o) => o.engine === id)?.installed ?? true;

  const applyPreset = (id: string, engineId = form.engine) => {
    const p = ENGINES[engineId].presets.find((x) => x.id === id);
    if (!p) return;
    setPreset(id);
    setForm((f) => ({
      ...f,
      instances: p.instances,
      resources: { cpuRequest: p.cpu, cpuLimit: p.cpu, memoryRequest: p.mem, memoryLimit: p.mem },
      storage: { ...f.storage, size: p.storage },
    }));
  };

  const chooseEngine = (id: string) => {
    if (id === form.engine) return;
    const versions = versionsOf(id);
    applyPreset("standard", id);
    setErrors({});
    setForm((f) => ({
      ...f,
      engine: id,
      version: id === "postgresql" ? "16" : (versions[versions.length - 1] ?? ""),
      backup: { ...f.backup, enabled: f.backup.enabled && ENGINES[id].backups },
    }));
  };

  const preview = useQuery({
    queryKey: ["preview", form],
    queryFn: () => api.previewDatabase(form),
    enabled: step === 4,
    retry: false,
  });

  const create = useMutation({
    mutationFn: () => api.createDatabase(form),
    onSuccess: (d) => {
      toast.success(`Creating ${d.name}`, { description: `${engine.operator} is provisioning the instances.` });
      qc.invalidateQueries({ queryKey: ["databases"] });
      qc.invalidateQueries({ queryKey: ["overview"] });
      router.push(`/databases/${d.namespace}/${d.name}`);
    },
    onError: (err) => {
      if (err instanceof ApiError && err.fields) {
        setErrors(err.fields);
        setStep(Math.min(...Object.keys(err.fields).map(stepOf)));
      }
      toast.error("Could not create the database", { description: err instanceof Error ? err.message : undefined });
    },
  });

  const next = () => {
    const e = validateStep(step, form);
    setErrors(e);
    if (Object.keys(e).length === 0) setStep((s) => Math.min(s + 1, STEPS.length - 1));
  };

  const defaultSC = storageClasses.find((s) => s.default)?.name;
  const totals = useMemo(() => ({
    cpu: parseQuantity(form.resources.cpuLimit) * form.instances,
    mem: parseQuantity(form.resources.memoryLimit) * form.instances,
    disk: parseQuantity(form.storage.size) * form.instances,
  }), [form]);

  return (
    <>
      <PageHeader
        title="Create database"
        description="Answer a few questions. KubeDB Manager turns them into the Kubernetes resource of the database operator."
        breadcrumbs={[{ label: "Databases", href: "/databases" }, { label: "Create" }]}
      />
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-[240px_1fr]">
        <ol className="flex gap-2 overflow-x-auto lg:flex-col lg:gap-1" aria-label="Steps">
          {STEPS.map((s, i) => {
            const done = i < step;
            const current = i === step;
            return (
              <li key={s.id}>
                <button type="button" disabled={i > step} onClick={() => setStep(i)}
                  aria-current={current ? "step" : undefined}
                  className={cn("flex w-full items-center gap-3 rounded-md px-3 py-2 text-left transition-colors",
                    current ? "bg-surface-2" : "hover:bg-surface-2/50 disabled:hover:bg-transparent")}>
                  <span className={cn("flex size-6 shrink-0 items-center justify-center rounded-full border text-xs font-medium",
                    done ? "border-brand bg-brand text-brand-fg" : current ? "border-brand text-brand" : "border-border-strong text-subtle")}>
                    {done ? <Check className="size-3.5" /> : i + 1}
                  </span>
                  <span className="min-w-0">
                    <span className={cn("block whitespace-nowrap text-sm", current ? "font-medium text-fg" : "text-muted")}>{s.title}</span>
                    <span className="hidden text-xs text-subtle lg:block">{s.description}</span>
                  </span>
                </button>
              </li>
            );
          })}
        </ol>

        <Card>
          <CardHeader title={`Step ${step + 1} · ${STEPS[step].title}`} description={STEPS[step].description} />
          <CardBody className="space-y-6">
            {step === 0 && (
              <div className="grid grid-cols-1 gap-5 md:grid-cols-2">
                <div className="md:col-span-2">
                  <p className="mb-2 text-sm font-medium">Engine</p>
                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-2" role="radiogroup" aria-label="Engine">
                    {Object.entries(ENGINES).map(([id, e]) => (
                      <button key={id} type="button" role="radio" aria-checked={form.engine === id} disabled={!installed(id)} onClick={() => chooseEngine(id)}
                        className={cn("rounded-lg border p-3 text-left transition-colors disabled:cursor-not-allowed disabled:opacity-60",
                          form.engine === id ? "border-brand bg-brand/5" : "border-border enabled:hover:border-border-strong")}>
                        <p className="text-sm font-medium">{e.label}</p>
                        <p className="mt-0.5 text-xs text-muted">{installed(id) ? `Runs on ${e.operator}` : `Install the ${e.operator} in this cluster first`}</p>
                      </button>
                    ))}
                  </div>
                  {errors.engine && <p role="alert" className="mt-1.5 text-xs text-st-failed">{errors.engine}</p>}
                </div>
                <Field label="Cluster name" htmlFor="name" error={errors.name} hint={`Applications connect to the Service ${engine.readWrite(form.name || "<name>")}.`}>
                  <Input id="name" value={form.name} onChange={(e) => set("name", e.target.value.toLowerCase())} placeholder="orders" aria-invalid={!!errors.name} autoFocus />
                </Field>
                <Field label="Namespace" htmlFor="namespace" error={errors.namespace} hint="Only namespaces managed by KubeDB Manager are listed.">
                  <Select id="namespace" value={form.namespace} onChange={(e) => set("namespace", e.target.value)}>
                    {namespaces.map((n) => <option key={n} value={n}>{n}</option>)}
                  </Select>
                </Field>
                <Field label={`${engine.label} version`} htmlFor="version" error={errors.version}>
                  <Select id="version" value={form.version} onChange={(e) => set("version", e.target.value)}>
                    {(info ? versionsOf(form.engine) : [form.version]).map((v) => <option key={v} value={v}>{engine.label} {v}</option>)}
                  </Select>
                </Field>
                <div />
                <Field label="Database name" htmlFor="database" error={errors.database} hint="Created at bootstrap.">
                  <Input id="database" value={form.database} onChange={(e) => set("database", e.target.value)} aria-invalid={!!errors.database} />
                </Field>
                <Field label={form.engine === "mysql" ? "User" : "Owner role"} htmlFor="owner" error={errors.owner} hint="Application user; its password is generated and stored in a Secret.">
                  <Input id="owner" value={form.owner} onChange={(e) => set("owner", e.target.value)} aria-invalid={!!errors.owner} />
                </Field>
              </div>
            )}

            {step === 1 && (
              <>
                <div>
                  <p className="mb-2 text-sm font-medium">Preset</p>
                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-3" role="radiogroup" aria-label="Preset">
                    {engine.presets.map((p) => (
                      <button key={p.id} type="button" role="radio" aria-checked={preset === p.id} onClick={() => applyPreset(p.id)}
                        className={cn("rounded-lg border p-3 text-left transition-colors",
                          preset === p.id ? "border-brand bg-brand/5" : "border-border hover:border-border-strong")}>
                        <p className="text-sm font-medium">{p.label}</p>
                        <p className="mt-0.5 text-xs text-muted">{p.note}</p>
                        <p className="mt-2 font-mono text-[11px] text-subtle">{p.cpu} CPU · {p.mem} · {p.storage}</p>
                      </button>
                    ))}
                  </div>
                </div>
                <div className="grid grid-cols-1 gap-5 md:grid-cols-2">
                  <Field label="Instances" htmlFor="instances" error={errors.instances}
                    hint={form.instances === 1 ? "Single instance: no replica, no automatic failover." : `1 primary + ${form.instances - 1} ${form.instances === 2 ? "replica" : "replicas"} with automatic failover.`}>
                    <Select id="instances" value={form.instances} onChange={(e) => { setPreset(""); set("instances", Number(e.target.value)); }}>
                      {engine.counts.map((n) => <option key={n} value={n}>{n}</option>)}
                    </Select>
                  </Field>
                  <TopologyPreview instances={form.instances} />
                  <Field label="CPU request" htmlFor="cpuRequest" error={errors["resources.cpuRequest"]} hint="Per instance, e.g. 500m or 2">
                    <Input id="cpuRequest" value={form.resources.cpuRequest} onChange={(e) => { setPreset(""); setRes("cpuRequest", e.target.value); }} />
                  </Field>
                  <Field label="CPU limit" htmlFor="cpuLimit" error={errors["resources.cpuLimit"]}>
                    <Input id="cpuLimit" value={form.resources.cpuLimit} onChange={(e) => { setPreset(""); setRes("cpuLimit", e.target.value); }} />
                  </Field>
                  <Field label="Memory request" htmlFor="memoryRequest" error={errors["resources.memoryRequest"]} hint={engine.minMemory ? `Per instance, at least ${engine.minMemory}` : "Per instance, e.g. 1Gi"}>
                    <Input id="memoryRequest" value={form.resources.memoryRequest} onChange={(e) => { setPreset(""); setRes("memoryRequest", e.target.value); }} />
                  </Field>
                  <Field label="Memory limit" htmlFor="memoryLimit" error={errors["resources.memoryLimit"]} hint="Equal to the request avoids OOM kills under node pressure.">
                    <Input id="memoryLimit" value={form.resources.memoryLimit} onChange={(e) => { setPreset(""); setRes("memoryLimit", e.target.value); }} />
                  </Field>
                </div>
              </>
            )}

            {step === 2 && (
              <div className="grid grid-cols-1 gap-5 md:grid-cols-2">
                <Field label="Storage size" htmlFor="size" error={errors["storage.size"]} hint="Per instance. Each instance gets its own PersistentVolumeClaim.">
                  <Input id="size" value={form.storage.size} onChange={(e) => set("storage", { ...form.storage, size: e.target.value })} />
                </Field>
                <Field label="StorageClass" htmlFor="storageClass" error={errors["storage.storageClass"]}
                  hint={storageClasses.find((s) => s.name === (form.storage.storageClass || defaultSC))?.allowVolumeExpansion ? "Supports volume expansion." : "Choose a class that supports volume expansion for production."}>
                  <Select id="storageClass" value={form.storage.storageClass} onChange={(e) => set("storage", { ...form.storage, storageClass: e.target.value })}>
                    <option value="">Cluster default{defaultSC ? ` (${defaultSC})` : ""}</option>
                    {storageClasses.map((s) => <option key={s.name} value={s.name}>{s.name} · {s.provisioner}</option>)}
                  </Select>
                </Field>
                <div className="rounded-lg border border-border bg-surface-2/40 p-4 text-sm md:col-span-2">
                  <p className="font-medium">Total provisioned storage: {formatBytes(totals.disk)}</p>
                  <p className="mt-1 text-muted">{form.instances} × {form.storage.size} PVCs named <code className="font-mono text-xs">{engine.volumes(form.name || "<name>", form.instances)[0]}</code> … <code className="font-mono text-xs">{engine.volumes(form.name || "<name>", form.instances)[1]}</code>.</p>
                </div>
              </div>
            )}

            {step === 3 && !engine.backups && (
              <p className="flex gap-2 rounded-lg border border-border p-4 text-sm text-muted">
                <Info className="mt-0.5 size-4 shrink-0" /> Scheduled backups are not available for {engine.label} yet. Export important data yourself, for example with mysqldump.
              </p>
            )}

            {step === 3 && engine.backups && (
              <div className="space-y-5">
                <label className="flex items-start justify-between gap-6 rounded-lg border border-border p-4">
                  <span>
                    <span className="block text-sm font-medium">Scheduled backups</span>
                    <span className="mt-0.5 block text-sm text-muted">Volume-snapshot backups taken by CloudNativePG. Requires a CSI driver with a VolumeSnapshotClass.</span>
                  </span>
                  <Switch checked={form.backup.enabled} onCheckedChange={(v) => set("backup", { ...form.backup, enabled: v })} aria-label="Enable scheduled backups" />
                </label>
                {form.backup.enabled && (
                  <div className="grid grid-cols-1 gap-5 md:grid-cols-3">
                    <Field label="Schedule" htmlFor="schedule">
                      <Select id="schedule" value={form.backup.schedule} onChange={(e) => set("backup", { ...form.backup, schedule: e.target.value })}>
                        <option value="hourly">Hourly</option>
                        <option value="daily">Daily at 03:00</option>
                        <option value="weekly">Weekly, Sunday 03:00</option>
                      </Select>
                    </Field>
                    <Field label="Retention (days)" htmlFor="retention" error={errors["backup.retentionDays"]}>
                      <Input id="retention" type="number" min={1} max={365} value={form.backup.retentionDays}
                        onChange={(e) => set("backup", { ...form.backup, retentionDays: Number(e.target.value) })} />
                    </Field>
                    <Field label="VolumeSnapshotClass" htmlFor="snapshotClass" hint="Empty uses the cluster default." error={errors["backup.snapshotClass"]}>
                      <Input id="snapshotClass" value={form.backup.snapshotClass} placeholder="csi-snapclass"
                        onChange={(e) => set("backup", { ...form.backup, snapshotClass: e.target.value })} />
                    </Field>
                  </div>
                )}
                <p className="flex gap-2 text-xs text-muted"><Info className="size-3.5 shrink-0" /> Object-store (S3) backups and point-in-time recovery arrive with the Backup &amp; Recovery module.</p>
              </div>
            )}

            {step === 4 && (
              <div className="space-y-6">
                <KeyValue columns={3} items={[
                  { label: "Name", value: form.name },
                  { label: "Namespace", value: form.namespace },
                  { label: "Engine", value: `${engine.label} ${form.version}` },
                  { label: "Topology", value: form.instances === 1 ? "1 primary" : `1 primary + ${form.instances - 1} replicas` },
                  { label: "Per instance", value: `${form.resources.cpuLimit} CPU · ${form.resources.memoryLimit}` },
                  { label: "Total compute", value: `${totals.cpu} CPU · ${formatBytes(totals.mem)}` },
                  { label: "Storage", value: `${form.storage.size} × ${form.instances} (${form.storage.storageClass || defaultSC || "default"})` },
                  { label: "Database / owner", value: `${form.database} / ${form.owner}` },
                  { label: "Backups", value: form.backup.enabled ? `${form.backup.schedule}, keep ${form.backup.retentionDays} days` : "Disabled" },
                ]} />
                <div>
                  <p className="mb-2 flex items-center gap-2 text-sm font-medium"><Code2 className="size-4 text-muted" /> Resource that will be applied</p>
                  {preview.data ? (
                    <CodeBlock code={preview.data.yaml} title={engine.resource} />
                  ) : preview.error ? (
                    <p className="text-sm text-st-failed">{(preview.error as Error).message}</p>
                  ) : (
                    <p className="text-sm text-muted">Rendering…</p>
                  )}
                </div>
              </div>
            )}
          </CardBody>
          <div className="flex items-center justify-between border-t border-border px-5 py-3">
            {step === 0 ? (
              <Button variant="ghost" asChild><Link href="/databases">Cancel</Link></Button>
            ) : (
              <Button variant="secondary" onClick={() => setStep((s) => s - 1)}><ChevronLeft /> Back</Button>
            )}
            {step < STEPS.length - 1 ? (
              <Button onClick={next}>Next <ChevronRight /></Button>
            ) : (
              <Button onClick={() => create.mutate()} disabled={create.isPending}>
                <Rocket /> {create.isPending ? "Creating…" : "Create database"}
              </Button>
            )}
          </div>
        </Card>
      </div>
    </>
  );
}

function TopologyPreview({ instances }: { instances: number }) {
  const n = Math.max(1, Math.min(instances || 1, 9));
  return (
    <div className="rounded-lg border border-dashed border-border-strong p-3" aria-label="Topology preview">
      <p className="mb-2 text-xs text-muted">Topology</p>
      <div className="flex flex-wrap gap-2">
        {Array.from({ length: n }, (_, i) => (
          <span key={i} className={cn("rounded-md border px-2 py-1 text-xs",
            i === 0 ? "border-brand/50 bg-brand/10 text-brand" : "border-border text-muted")}>
            {i === 0 ? "Primary" : `Replica ${i}`}
          </span>
        ))}
      </div>
    </div>
  );
}
