"use client";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent } from "@/components/ui/dialog";
import { Field, Input, Select } from "@/components/ui/input";
import { api, ApiError } from "@/lib/api";
import type { AlertChannel, AlertChannelType } from "@/lib/types";

export function ChannelDialog({ channel, types, onClose }: { channel: AlertChannel; types: AlertChannelType[]; onClose: () => void }) {
  const qc = useQueryClient();
  const [form, setForm] = useState(channel);
  const type = types.find((t) => t.type === form.type);
  const save = useMutation({
    mutationFn: async () => {
      const saved = await api.saveAlertChannel({ ...form, name: form.name.trim() || (type?.label ?? "") });
      // Keep the ID, so that a second try after a failed test updates this channel instead of adding another.
      setForm((f) => ({ ...f, id: saved.id, name: saved.name }));
      await qc.invalidateQueries({ queryKey: ["alerts"] });
      await api.testAlertChannel(saved.id);
    },
    onSuccess: () => {
      toast.success("Saved. A test message is on its way.");
      onClose();
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["alerts"] }),
  });
  const errors = (save.error instanceof ApiError && save.error.fields) || {};

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={channel.id ? `Edit ${channel.name}` : "Add a channel"} description={type?.help}>
        <form onSubmit={(e) => { e.preventDefault(); save.mutate(); }} autoComplete="off">
          <div className="max-h-[65vh] space-y-4 overflow-y-auto px-5 py-4">
            <Field label="Send alerts to" htmlFor="channel-type" error={errors.type}>
              <Select id="channel-type" value={form.type} disabled={Boolean(form.id)} onChange={(e) => setForm({ ...form, type: e.target.value, config: {} })}>
                {types.map((t) => <option key={t.type} value={t.type}>{t.label}</option>)}
              </Select>
            </Field>
            <Field label="Name" htmlFor="channel-name" error={errors.name}>
              <Input id="channel-name" maxLength={80} placeholder={type?.label} value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
            </Field>
            {type?.fields.map((f) => (
              <Field key={f.key} label={f.label} htmlFor={`channel-${f.key}`} error={errors[`config.${f.key}`]} hint={f.hint}>
                <Input id={`channel-${f.key}`} type={f.secret ? "password" : "text"} autoComplete={f.secret ? "new-password" : "off"} required={f.required} placeholder={f.placeholder}
                  value={form.config[f.key] ?? ""} onFocus={(e) => f.secret && e.target.select()}
                  onChange={(e) => setForm({ ...form, config: { ...form.config, [f.key]: e.target.value } })} />
              </Field>
            ))}
            {save.error && Object.keys(errors).length === 0 && <p role="alert" className="text-sm text-st-failed">{save.error.message}</p>}
          </div>
          <div className="flex justify-end gap-2 border-t border-border px-5 py-3">
            <Button type="button" variant="secondary" onClick={onClose}>Cancel</Button>
            <Button type="submit" disabled={save.isPending}>{save.isPending ? "Sending…" : "Save and send a test"}</Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
