"use client";
import { useQuery } from "@tanstack/react-query";
import { Database } from "lucide-react";
import { useState } from "react";
import { MetricsGrid } from "@/components/database/metrics-grid";
import { EmptyState, PageHeader } from "@/components/page";
import { useNamespace } from "@/components/providers";
import { StatusBadge } from "@/components/status-badge";
import { Card } from "@/components/ui/card";
import { Select } from "@/components/ui/input";
import { api } from "@/lib/api";
import { engineOf } from "@/lib/engines";
import { RANGES } from "@/lib/metrics";

export function MonitoringView() {
  const { namespace } = useNamespace();
  const { data: dbs = [], isLoading } = useQuery({ queryKey: ["databases", namespace], queryFn: () => api.databases(namespace || undefined) });
  const [choice, setSelected] = useState("");
  const [range, setRange] = useState("1h");
  // Fall back to the first database when nothing (or a database no longer listed) is chosen.
  const selected = dbs.some((d) => d.id === choice) ? choice : (dbs[0]?.id ?? "");
  const db = dbs.find((d) => d.id === selected);

  return (
    <>
      <PageHeader title="Monitoring" description="Database and resource metrics from Prometheus, per database."
        actions={
          <>
            <Select value={selected} onChange={(e) => setSelected(e.target.value)} className="w-60" aria-label="Database">
              {dbs.map((d) => <option key={d.id} value={d.id}>{d.namespace} / {d.name}</option>)}
            </Select>
            <Select value={range} onChange={(e) => setRange(e.target.value)} className="w-44" aria-label="Time range">
              {RANGES.map((r) => <option key={r.value} value={r.value}>{r.label}</option>)}
            </Select>
          </>
        }
      />
      {!isLoading && dbs.length === 0 && <Card><EmptyState icon={Database} title="No databases to monitor" /></Card>}
      {db && (
        <>
          <div className="mb-4 flex items-center gap-3 text-sm">
            <span className="font-medium">{db.name}</span><StatusBadge status={db.status} size="sm" />
            <span className="text-muted">{engineOf(db).label} {db.version} · {db.readyInstances}/{db.instances} ready</span>
          </div>
          <MetricsGrid namespace={db.namespace} name={db.name} engine={db.engine} range={range} />
        </>
      )}
    </>
  );
}
