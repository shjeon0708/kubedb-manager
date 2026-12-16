"use client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { SlidersHorizontal } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTrigger } from "@/components/ui/dialog";
import { Field, Input } from "@/components/ui/input";
import { api, ApiError } from "@/lib/api";
import type { Database, UpdateDatabaseRequest } from "@/lib/types";

const PARAMETERS = [
  { key: "max_connections", label: "Max connections", hint: "Default 100" },
  { key: "shared_buffers", label: "Shared buffers", hint: "About 25% of memory, e.g. 256MB" },
  { key: "effective_cache_size", label: "Effective cache size", hint: "About 75% of memory, e.g. 768MB" },
  { key: "work_mem", label: "Work memory", hint: "Per sort or hash, e.g. 8MB" },
  { key: "maintenance_work_mem", label: "Maintenance memory", hint: "For VACUUM and CREATE INDEX, e.g. 128MB" },
  { key: "log_min_duration_statement", label: "Log slow queries", hint: "e.g. 500ms; -1 turns it off" },
];

const fromDatabase = (db: Database) => ({
  instances: String(db.instances),
  storageSize: db.storage.size,
  resources: { ...db.resources },
  parameters: Object.fromEntries(PARAMETERS.map((p) => [p.key, db.parameters[p.key] ?? ""])),
});

/** Scale and reconfigure a database. Only changed fields are sent. */
export function EditDialog({ db }: { db: Database }) {
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState(() => fromDatabase(db));
  const { data: classes } = useQuery({ queryKey: ["storageclasses"], queryFn: api.storageClasses, enabled: open });
  const storageClass = classes?.find((c) => (db.storage.storageClass ? c.name === db.storage.storageClass : c.default));
  const canExpand = storageClass?.allowVolumeExpansion ?? false;

  const initial = fromDatabase(db);
  const req: UpdateDatabaseRequest = {};
  if (form.instances !== initial.instances) req.instances = Number(form.instances);
  if (form.storageSize !== initial.storageSize) req.storageSize = form.storageSize.trim();
  if (JSON.stringify(form.resources) !== JSON.stringify(initial.resources)) req.resources = form.resources;
  const changed = PARAMETERS.filter((p) => form.parameters[p.key].trim() !== initial.parameters[p.key]);
  if (changed.length > 0) req.parameters = Object.fromEntries(changed.map((p) => [p.key, form.parameters[p.key].trim()]));
  const dirty = Object.keys(req).length > 0;
  const restarts = Boolean(req.resources || req.parameters);

  const save = useMutation({
    mutationFn: () => api.updateDatabase(db.namespace, db.name, req),
    onSuccess: () => {
      toast.success(`Updating ${db.name}`, { description: "CloudNativePG is applying the change." });
      for (const key of [["database", db.namespace, db.name], ["databases"], ["overview"], ["manifest", db.namespace, db.name]]) {
        qc.invalidateQueries({ queryKey: key });
      }
      setOpen(false);
    },
  });
  const errors = (save.error instanceof ApiError && save.error.fields) || {};
  const res = (k: keyof Database["resources"], label: string, id: string) => (
    <Field label={label} htmlFor={id} error={errors[`resources.${k}`]}>
      <Input id={id} value={form.resources[k]} onChange={(e) => setForm({ ...form, resources: { ...form.resources, [k]: e.target.value } })} />
    </Field>
  );

  return (
    <Dialog open={open} onOpenChange={(o) => { setOpen(o); if (o) { setForm(fromDatabase(db)); save.reset(); } }}>
      <DialogTrigger asChild><Button variant="secondary" size="sm"><SlidersHorizontal /> Edit &amp; scale</Button></DialogTrigger>
      <DialogContent title={`Edit ${db.name}`} description="CloudNativePG applies changes one instance at a time." className="max-w-2xl">
        <form onSubmit={(e) => { e.preventDefault(); save.mutate(); }}>
          <div className="max-h-[65vh] space-y-6 overflow-y-auto px-5 py-4">
            <section className="grid gap-4 sm:grid-cols-2">
              <Field label="Instances" htmlFor="edit-instances" error={errors.instances}
                hint={Number(form.instances) === 1 ? "One instance has no failover" : "One primary; the rest are replicas"}>
                <Input id="edit-instances" type="number" min={1} max={9} required value={form.instances} onChange={(e) => setForm({ ...form, instances: e.target.value })} />
              </Field>
              <Field label="Storage per instance" htmlFor="edit-storage" error={errors.storageSize}
                hint={!classes ? "Checking the StorageClass…" : canExpand ? "Can grow, never shrink" : `StorageClass ${storageClass?.name ?? "unknown"} cannot expand volumes`}>
                <Input id="edit-storage" value={form.storageSize} disabled={!canExpand} onChange={(e) => setForm({ ...form, storageSize: e.target.value })} />
              </Field>
              {res("cpuRequest", "CPU request", "edit-cpu-request")}
              {res("cpuLimit", "CPU limit", "edit-cpu-limit")}
              {res("memoryRequest", "Memory request", "edit-memory-request")}
              {res("memoryLimit", "Memory limit", "edit-memory-limit")}
            </section>
            <section>
              <h3 className="text-sm font-medium">PostgreSQL settings</h3>
              <p className="mb-3 text-xs text-muted">Leave a field empty to use the default.</p>
              <div className="grid gap-4 sm:grid-cols-2">
                {PARAMETERS.map((p) => (
                  <Field key={p.key} label={p.label} htmlFor={`edit-${p.key}`} hint={p.hint} error={errors[`parameters.${p.key}`]}>
                    <Input id={`edit-${p.key}`} value={form.parameters[p.key]} onChange={(e) => setForm({ ...form, parameters: { ...form.parameters, [p.key]: e.target.value } })} />
                  </Field>
                ))}
              </div>
            </section>
            {restarts && (
              <p className="rounded-md border border-st-warning/30 bg-st-warning/5 px-3 py-2.5 text-sm">
                This change can restart instances.{" "}
                {db.instances > 1 ? "Expect a few seconds without writes while the primary role moves." : "The database is unavailable while its only instance restarts."}
              </p>
            )}
            {save.error && Object.keys(errors).length === 0 && <p role="alert" className="text-sm text-st-failed">{save.error.message}</p>}
          </div>
          <div className="flex justify-end gap-2 border-t border-border px-5 py-3">
            <Button type="button" variant="secondary" onClick={() => setOpen(false)}>Cancel</Button>
            <Button type="submit" disabled={!dirty || save.isPending}>{save.isPending ? "Applying…" : "Apply changes"}</Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
