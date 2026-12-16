"use client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BellRing, CheckCircle2, History, Info, Pencil, Plus, Send, SlidersHorizontal, Trash2, TriangleAlert } from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { toast } from "sonner";
import { ChannelDialog } from "@/components/alerts/channel-dialog";
import { newRule, RuleDialog } from "@/components/alerts/rule-dialog";
import { EmptyState, ErrorState, PageHeader } from "@/components/page";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { Table, Td, Th, Tr } from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { describeRule } from "@/lib/alerts";
import { api } from "@/lib/api";
import { formatDateTime, timeAgo } from "@/lib/format";
import type { AlertChannel, AlertRule, AlertSeverity } from "@/lib/types";
import { cn } from "@/lib/utils";

const SEVERITY: Record<AlertSeverity, { label: string; className: string }> = {
  critical: { label: "Critical", className: "bg-st-failed/12 text-st-failed" },
  warning: { label: "Warning", className: "bg-st-warning/12 text-st-warning" },
  info: { label: "Info", className: "bg-st-progressing/12 text-st-progressing" },
};

function Severity({ value }: { value: AlertSeverity }) {
  return <span className={cn("rounded px-1.5 py-0.5 text-xs font-medium", SEVERITY[value].className)}>{SEVERITY[value].label}</span>;
}

export function AlertsView() {
  const qc = useQueryClient();
  const { data, error } = useQuery({ queryKey: ["alerts"], queryFn: api.alerts, refetchInterval: 15_000 });
  const [tab, setTab] = useState("active");
  const [rule, setRule] = useState<AlertRule | null>(null);
  const [channel, setChannel] = useState<AlertChannel | null>(null);

  const run = useMutation({
    mutationFn: ({ action }: { action: () => Promise<unknown>; done: string }) => action(),
    onSuccess: (_, { done }) => toast.success(done),
    onError: (e) => toast.error("That did not work", { description: e.message }),
    onSettled: () => qc.invalidateQueries({ queryKey: ["alerts"] }),
  });

  const addRule = () => data && setRule(newRule(data.metrics));
  const addChannel = () => data && setChannel({ id: "", name: "", type: data.channelTypes[0].type, enabled: true, config: {} });
  const header = (
    <PageHeader title="Alerts" description="Choose what to watch and where to be told about it."
      actions={<>
        <Button variant="secondary" onClick={addChannel} disabled={!data}><Plus /> Add channel</Button>
        <Button onClick={addRule} disabled={!data}><Plus /> New rule</Button>
      </>} />
  );
  if (error) return <>{header}<ErrorState error={error} /></>;
  if (!data) return <>{header}<Skeleton className="h-64" /></>;
  const firing = data.active.filter((a) => a.state === "firing").length;

  return (
    <>
      {header}
      {data.problem && (
        <p className="mb-4 flex gap-2 rounded-md border border-st-warning/30 bg-st-warning/5 px-3 py-2.5 text-sm"><TriangleAlert className="mt-0.5 size-4 shrink-0 text-st-warning" />{data.problem}</p>
      )}
      {data.channels.length === 0 && (
        <p className="mb-4 flex flex-wrap items-center gap-2 rounded-md border border-border bg-surface px-3 py-2.5 text-sm">
          <Info className="size-4 shrink-0 text-muted" /> Alerts only appear here for now. Add a channel to receive them by Slack, email, Telegram and more.
        </p>
      )}
      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="active"><BellRing /> Active{firing > 0 && ` (${firing})`}</TabsTrigger>
          <TabsTrigger value="rules"><SlidersHorizontal /> Rules</TabsTrigger>
          <TabsTrigger value="channels"><Send /> Channels</TabsTrigger>
          <TabsTrigger value="history"><History /> History</TabsTrigger>
        </TabsList>

        <TabsContent value="active">
          <Card>
            {data.active.length === 0 ? (
              <EmptyState icon={CheckCircle2} title="No active alerts" description={data.lastCheck ? `Last checked ${timeAgo(data.lastCheck)}.` : "The first check is about to run."} />
            ) : (
              <Table>
                <thead><tr><Th>Severity</Th><Th>Alert</Th><Th>Database</Th><Th>State</Th><Th>Since</Th></tr></thead>
                <tbody>
                  {data.active.map((a) => (
                    <Tr key={a.ruleId + a.database}>
                      <Td><Severity value={a.severity} /></Td>
                      <Td className="font-medium">{a.name}<p className="text-xs font-normal text-muted">{a.summary}</p></Td>
                      <Td><Link className="hover:underline" href={`/databases/${a.database}`}>{a.database}</Link></Td>
                      <Td>{a.state === "firing" ? "Firing" : <span className="text-muted" title="The condition holds, but not for long enough yet">Pending</span>}</Td>
                      <Td className="text-muted">{timeAgo(a.since)}</Td>
                    </Tr>
                  ))}
                </tbody>
              </Table>
            )}
          </Card>
        </TabsContent>

        <TabsContent value="rules">
          <Card>
            {data.rules.length === 0 ? (
              <EmptyState icon={SlidersHorizontal} title="No rules" action={<Button onClick={addRule}><Plus /> New rule</Button>} />
            ) : (
              <Table>
                <thead><tr><Th>On</Th><Th>Rule</Th><Th>Severity</Th><Th>Databases</Th><Th>Messages</Th><Th><span className="sr-only">Actions</span></Th></tr></thead>
                <tbody>
                  {data.rules.map((r) => (
                    <Tr key={r.id}>
                      <Td><Switch checked={r.enabled} aria-label={`Turn ${r.name} on or off`}
                        onCheckedChange={(enabled) => run.mutate({ action: () => api.saveAlertRule({ ...r, enabled }), done: `${r.name} is ${enabled ? "on" : "off"}` })} /></Td>
                      <Td className="font-medium">{r.name}<p className="text-xs font-normal text-muted">{describeRule(r, data.metrics.find((m) => m.key === r.metric))}</p></Td>
                      <Td><Severity value={r.severity} /></Td>
                      <Td className="text-muted">{r.databases.length === 0 ? "All" : r.databases.join(", ")}</Td>
                      <Td className="text-muted">{!r.notify ? "Console only" : r.channels.length === 0 ? "All channels" : r.channels.map((id) => data.channels.find((c) => c.id === id)?.name).filter(Boolean).join(", ")}</Td>
                      <Td className="whitespace-nowrap text-right">
                        <Button variant="ghost" size="sm" aria-label={`Edit ${r.name}`} onClick={() => setRule(r)}><Pencil /></Button>
                        <Button variant="ghost" size="sm" aria-label={`Delete ${r.name}`}
                          onClick={() => window.confirm(`Delete the rule “${r.name}”?`) && run.mutate({ action: () => api.deleteAlertRule(r.id), done: `Deleted ${r.name}` })}><Trash2 /></Button>
                      </Td>
                    </Tr>
                  ))}
                </tbody>
              </Table>
            )}
          </Card>
        </TabsContent>

        <TabsContent value="channels">
          <Card>
            {data.channels.length === 0 ? (
              <EmptyState icon={Send} title="No channels yet" description={`Choose from ${data.channelTypes.map((t) => t.label).join(", ")}.`}
                action={<Button onClick={addChannel}><Plus /> Add channel</Button>} />
            ) : (
              <Table>
                <thead><tr><Th>On</Th><Th>Channel</Th><Th>Last message</Th><Th><span className="sr-only">Actions</span></Th></tr></thead>
                <tbody>
                  {data.channels.map((c) => (
                    <Tr key={c.id}>
                      <Td><Switch checked={c.enabled} aria-label={`Turn ${c.name} on or off`}
                        onCheckedChange={(enabled) => run.mutate({ action: () => api.saveAlertChannel({ ...c, enabled }), done: `${c.name} is ${enabled ? "on" : "off"}` })} /></Td>
                      <Td className="font-medium">{c.name}<p className="text-xs font-normal text-muted">{data.channelTypes.find((t) => t.type === c.type)?.label}</p></Td>
                      <Td className="text-muted">
                        {!c.lastDelivery ? "—" : c.lastDelivery.error
                          ? <span className="text-st-failed">Failed {timeAgo(c.lastDelivery.time)}: {c.lastDelivery.error}</span>
                          : `Delivered ${timeAgo(c.lastDelivery.time)}`}
                      </Td>
                      <Td className="whitespace-nowrap text-right">
                        <Button variant="secondary" size="sm" disabled={run.isPending} onClick={() => run.mutate({ action: () => api.testAlertChannel(c.id), done: `Test message sent to ${c.name}` })}><Send /> Send test</Button>
                        <Button variant="ghost" size="sm" aria-label={`Edit ${c.name}`} onClick={() => setChannel(c)}><Pencil /></Button>
                        <Button variant="ghost" size="sm" aria-label={`Delete ${c.name}`}
                          onClick={() => window.confirm(`Delete the channel “${c.name}”?`) && run.mutate({ action: () => api.deleteAlertChannel(c.id), done: `Deleted ${c.name}` })}><Trash2 /></Button>
                      </Td>
                    </Tr>
                  ))}
                </tbody>
              </Table>
            )}
          </Card>
        </TabsContent>

        <TabsContent value="history">
          <Card>
            {data.history.length === 0 ? <EmptyState icon={History} title="Nothing has happened yet" /> : (
              <Table>
                <thead><tr><Th>Time</Th><Th>State</Th><Th>Severity</Th><Th>Alert</Th><Th>Database</Th></tr></thead>
                <tbody>
                  {data.history.map((h, i) => (
                    <Tr key={i}>
                      <Td className="whitespace-nowrap text-muted">{formatDateTime(h.time)}</Td>
                      <Td className={h.state === "resolved" ? "text-st-healthy" : ""}>{h.state === "resolved" ? "Resolved" : "Firing"}</Td>
                      <Td><Severity value={h.severity} /></Td>
                      <Td className="font-medium">{h.name}<p className="text-xs font-normal text-muted">{h.summary}</p></Td>
                      <Td>{h.database}</Td>
                    </Tr>
                  ))}
                </tbody>
              </Table>
            )}
          </Card>
        </TabsContent>
      </Tabs>
      {rule && <RuleDialog key={rule.id} rule={rule} data={data} onClose={() => setRule(null)} />}
      {channel && <ChannelDialog key={channel.id} channel={channel} types={data.channelTypes} onClose={() => setChannel(null)} />}
    </>
  );
}
