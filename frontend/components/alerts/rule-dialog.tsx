"use client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent } from "@/components/ui/dialog";
import { Field, Input, Select } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { describeRule, formatMinutes } from "@/lib/alerts";
import { api, ApiError } from "@/lib/api";
import { engineOf } from "@/lib/engines";
import type { AlertMetric, AlertRule, Alerts } from "@/lib/types";

const FOR = [0, 1, 2, 5, 10, 15, 30, 60, 120, 360, 1440];
const REPEAT = [0, 5, 15, 30, 60, 120, 240, 720, 1440, 10080];

const suggested = (m: AlertMetric) => ({ name: m.label, metric: m.key, operator: m.operator, threshold: m.threshold, forMinutes: m.forMinutes });

export function newRule(metrics: AlertMetric[]): AlertRule {
  const m = metrics.find((x) => x.key === "storagePercent") ?? metrics[0];
  return { id: "", enabled: true, severity: "warning", databases: [], notify: true, channels: [], repeatMinutes: 240, notifyResolved: true, ...suggested(m) };
}

/** Keeps a value that was set through the API selectable. */
const withCurrent = (list: number[], v: number) => (list.includes(v) ? list : [...list, v].sort((a, b) => a - b));

export function RuleDialog({ rule, data, onClose }: { rule: AlertRule; data: Alerts; onClose: () => void }) {
  const qc = useQueryClient();
  const [form, setForm] = useState(rule);
  const [threshold, setThreshold] = useState(String(rule.threshold));
  const [named, setNamed] = useState(Boolean(rule.id));
  const { data: dbs = [] } = useQuery({ queryKey: ["databases", ""], queryFn: () => api.databases() });
  const metric = data.metrics.find((m) => m.key === form.metric);
  const set = (patch: Partial<AlertRule>) => setForm((f) => ({ ...f, ...patch }));
  const value = { ...form, threshold: threshold.trim() === "" ? NaN : Number(threshold) };

  const save = useMutation({
    mutationFn: () => api.saveAlertRule(value),
    onSuccess: () => {
      toast.success(`Saved ${form.name}`);
      qc.invalidateQueries({ queryKey: ["alerts"] });
      onClose();
    },
  });
  const errors = (save.error instanceof ApiError && save.error.fields) || {};
  const groups = [...new Set(data.metrics.map((m) => m.group))];
  // Databases that were deleted stay visible, so that they can be unticked.
  const dbIds = [...new Set([...dbs.map((d) => d.id), ...form.databases])];

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={rule.id ? `Edit ${rule.name}` : "New alert rule"} className="max-w-2xl">
        <form onSubmit={(e) => { e.preventDefault(); save.mutate(); }}>
          <div className="max-h-[68vh] space-y-6 overflow-y-auto px-5 py-4">
            <section className="space-y-4">
              <h3 className="text-sm font-semibold">When</h3>
              <Field label="Condition" htmlFor="rule-metric" error={errors.metric} hint={metric?.description}>
                <Select id="rule-metric" value={form.metric} onChange={(e) => {
                  const m = data.metrics.find((x) => x.key === e.target.value);
                  if (!m) return;
                  set(named ? { ...suggested(m), name: form.name } : suggested(m));
                  setThreshold(String(m.threshold));
                }}>
                  {groups.map((g) => (
                    <optgroup key={g} label={g}>
                      {data.metrics.filter((m) => m.group === g).map((m) => <option key={m.key} value={m.key}>{m.label}{m.engine ? ` (${engineOf({ engine: m.engine }).label} only)` : ""}</option>)}
                    </optgroup>
                  ))}
                </Select>
              </Field>
              {metric?.options ? (
                <Field label="Level" htmlFor="rule-level" error={errors.threshold}>
                  <Select id="rule-level" value={threshold} onChange={(e) => { setThreshold(e.target.value); set({ operator: ">=" }); }}>
                    {metric.options.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
                  </Select>
                </Field>
              ) : (
                <div className="grid gap-4 sm:grid-cols-2">
                  <Field label="Comparison" htmlFor="rule-operator" error={errors.operator}>
                    <Select id="rule-operator" value={form.operator} onChange={(e) => set({ operator: e.target.value as AlertRule["operator"] })}>
                      <option value=">">is above</option>
                      <option value=">=">is at or above</option>
                      <option value="<">is below</option>
                      <option value="<=">is at or below</option>
                    </Select>
                  </Field>
                  <Field label={`Value${metric?.unit ? ` (${metric.unit})` : ""}`} htmlFor="rule-threshold" error={errors.threshold}>
                    <Input id="rule-threshold" type="number" step="any" min={metric?.min} max={metric?.max} required value={threshold} onChange={(e) => setThreshold(e.target.value)} />
                  </Field>
                </div>
              )}
              <div className="grid gap-4 sm:grid-cols-2">
                <Field label="Must last" htmlFor="rule-for" error={errors.forMinutes} hint="Ignores short spikes">
                  <Select id="rule-for" value={form.forMinutes} onChange={(e) => set({ forMinutes: Number(e.target.value) })}>
                    {withCurrent(FOR, form.forMinutes).map((m) => <option key={m} value={m}>{m === 0 ? "Alert at once" : formatMinutes(m)}</option>)}
                  </Select>
                </Field>
                <Field label="Severity" htmlFor="rule-severity" error={errors.severity}>
                  <Select id="rule-severity" value={form.severity} onChange={(e) => set({ severity: e.target.value as AlertRule["severity"] })}>
                    <option value="info">Info</option>
                    <option value="warning">Warning</option>
                    <option value="critical">Critical</option>
                  </Select>
                </Field>
              </div>
              <Choices label="Databases" all="All databases, including new ones" some="Only these" empty="There are no databases yet."
                options={dbIds.map((id) => ({ id, label: id }))} selected={form.databases} onChange={(databases) => set({ databases })} />
            </section>

            <section className="space-y-4 border-t border-border pt-5">
              <label className="flex items-center justify-between gap-4">
                <span>
                  <span className="block text-sm font-semibold">Send messages</span>
                  <span className="text-xs text-muted">When off, the alert only appears in this console.</span>
                </span>
                <Switch checked={form.notify} onCheckedChange={(notify) => set({ notify })} />
              </label>
              {form.notify && (
                <>
                  <Choices label="Send to" all="All channels" some="Only these" empty="Add a channel on the Channels tab first."
                    options={data.channels.map((c) => ({ id: c.id, label: c.name }))} selected={form.channels} onChange={(channels) => set({ channels })} />
                  {errors.channels && <p role="alert" className="text-xs text-st-failed">{errors.channels}</p>}
                  <Field label="Remind me while it continues" htmlFor="rule-repeat" error={errors.repeatMinutes}>
                    <Select id="rule-repeat" value={form.repeatMinutes} onChange={(e) => set({ repeatMinutes: Number(e.target.value) })}>
                      {withCurrent(REPEAT, form.repeatMinutes).map((m) => <option key={m} value={m}>{m === 0 ? "Never, one message only" : `Every ${formatMinutes(m)}`}</option>)}
                    </Select>
                  </Field>
                  <label className="flex items-center justify-between gap-4 text-sm">
                    Also tell me when it is resolved
                    <Switch checked={form.notifyResolved} onCheckedChange={(notifyResolved) => set({ notifyResolved })} />
                  </label>
                </>
              )}
            </section>

            <section className="space-y-4 border-t border-border pt-5">
              <Field label="Rule name" htmlFor="rule-name" error={errors.name}>
                <Input id="rule-name" required maxLength={80} value={form.name} onChange={(e) => { setNamed(true); set({ name: e.target.value }); }} />
              </Field>
              <p className="rounded-md bg-surface-2 px-3 py-2.5 text-sm">Alerts when <strong className="font-medium">{describeRule({ ...value, threshold: Number(threshold) }, metric)}</strong>.</p>
            </section>
            {save.error && Object.keys(errors).length === 0 && <p role="alert" className="text-sm text-st-failed">{save.error.message}</p>}
          </div>
          <div className="flex justify-end gap-2 border-t border-border px-5 py-3">
            <Button type="button" variant="secondary" onClick={onClose}>Cancel</Button>
            <Button type="submit" disabled={save.isPending}>{save.isPending ? "Saving…" : "Save rule"}</Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** "All" or a list of checkboxes. An empty selection means all. */
function Choices({ label, all, some, empty, options, selected, onChange }: {
  label: string; all: string; some: string; empty: string;
  options: { id: string; label: string }[]; selected: string[]; onChange: (ids: string[]) => void;
}) {
  const [picking, setPicking] = useState(selected.length > 0);
  return (
    <fieldset className="space-y-2 text-sm">
      <legend className="mb-1.5 font-medium">{label}</legend>
      <label className="flex items-center gap-2"><input type="radio" className="accent-brand" checked={!picking} onChange={() => { setPicking(false); onChange([]); }} /> {all}</label>
      <label className="flex items-center gap-2"><input type="radio" className="accent-brand" checked={picking} onChange={() => setPicking(true)} /> {some}</label>
      {picking && (
        <div className="ml-6 space-y-1.5">
          {options.length === 0 && <p className="text-muted">{empty}</p>}
          {options.map((o) => (
            <label key={o.id} className="flex items-center gap-2">
              <input type="checkbox" className="accent-brand" checked={selected.includes(o.id)}
                onChange={(e) => onChange(e.target.checked ? [...selected, o.id] : selected.filter((x) => x !== o.id))} />
              {o.label}
            </label>
          ))}
          {options.length > 0 && selected.length === 0 && <p className="text-xs text-st-warning">Nothing is ticked, so this still applies to all.</p>}
        </div>
      )}
    </fieldset>
  );
}
