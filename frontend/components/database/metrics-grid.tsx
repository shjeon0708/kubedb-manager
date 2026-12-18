"use client";
import { useQuery } from "@tanstack/react-query";
import { Activity } from "lucide-react";
import { MetricChart } from "@/components/charts/metric-chart";
import { EmptyState } from "@/components/page";
import { Skeleton } from "@/components/ui/skeleton";
import { api, ApiError } from "@/lib/api";
import { METRIC_ORDER } from "@/lib/metrics";

/** Small multiples of every database metric for one time range. */
export function MetricsGrid({ namespace, name, engine, range }: { namespace: string; name: string; engine?: string; range: string }) {
  const { data, error, isLoading } = useQuery({
    queryKey: ["metrics", namespace, name, range],
    queryFn: () => api.metrics(namespace, name, range),
    refetchInterval: range === "15m" ? 15_000 : 60_000,
    retry: false,
  });
  const { data: info } = useQuery({ queryKey: ["system-info"], queryFn: api.systemInfo, staleTime: Infinity });

  if (error) {
    const unavailable = error instanceof ApiError && error.status === 503;
    return (
      <EmptyState icon={Activity} title={unavailable ? "Monitoring is not configured" : "Metrics unavailable"}
        description={error.message} className="rounded-lg border border-border bg-surface" />
    );
  }
  if (isLoading || !data) {
    return <div className="grid grid-cols-1 gap-4 md:grid-cols-2">{METRIC_ORDER.map((m) => <Skeleton key={m} className="h-60" />)}</div>;
  }
  return (
    <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
      {METRIC_ORDER.map((m) => (
        <MetricChart key={m} metric={m} engine={engine} points={data.series[m] ?? []}
          threshold={m === "replicationLag" && info ? { value: info.replicationLagSec.warning, label: "warning" } : undefined} />
      ))}
      {data.source === "demo" && <p className="text-xs text-subtle md:col-span-2">Demo mode: these series are generated, not measured.</p>}
    </div>
  );
}
