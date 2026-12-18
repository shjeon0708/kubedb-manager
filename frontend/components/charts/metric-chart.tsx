"use client";
import { Area, AreaChart, CartesianGrid, ReferenceLine, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { Card } from "@/components/ui/card";
import { METRICS, metricLabel } from "@/lib/metrics";
import type { MetricKey, Point } from "@/lib/types";

/**
 * One metric, one series, one axis. Small multiples instead of dual axes;
 * no legend for a single series - the card title names it.
 */
export function MetricChart({ metric, engine, points, threshold, height = 180 }: {
  metric: MetricKey;
  engine?: string;
  points: Point[];
  threshold?: { value: number; label: string };
  height?: number;
}) {
  const meta = { ...METRICS[metric], label: metricLabel(metric, engine) };
  const last = points.at(-1)?.v;
  const spanSec = points.length > 1 ? points[points.length - 1].t - points[0].t : 0;
  const tick = (t: number) =>
    new Date(t * 1000).toLocaleString("en-US", spanSec > 2 * 86400 ? { month: "short", day: "numeric" } : { hour: "2-digit", minute: "2-digit", hour12: false });
  const gradientId = `grad-${metric}`;

  return (
    <Card className="p-4">
      <div className="mb-3 flex items-baseline justify-between gap-2">
        <div>
          <p className="text-[11px] font-medium uppercase tracking-wide text-subtle">{meta.category}</p>
          <h3 className="text-sm font-medium text-fg">{meta.label}</h3>
        </div>
        <p className="text-lg font-semibold tabular-nums text-fg">{last === undefined ? "—" : meta.format(last)}</p>
      </div>
      <div style={{ height }} role="img" aria-label={`${meta.label} over time, latest ${last === undefined ? "no data" : meta.format(last)}`}>
        {points.length === 0 ? (
          <div className="flex h-full items-center justify-center text-sm text-muted">No data for this range</div>
        ) : (
          <ResponsiveContainer width="100%" height="100%">
            <AreaChart data={points} margin={{ top: 4, right: 4, bottom: 0, left: 0 }}>
              <defs>
                <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor="var(--series-1)" stopOpacity={0.22} />
                  <stop offset="100%" stopColor="var(--series-1)" stopOpacity={0} />
                </linearGradient>
              </defs>
              <CartesianGrid vertical={false} stroke="var(--grid)" />
              <XAxis dataKey="t" type="number" domain={["dataMin", "dataMax"]} scale="time" tickFormatter={tick}
                tick={{ fill: "var(--text-subtle)", fontSize: 11 }} axisLine={false} tickLine={false} minTickGap={40} />
              <YAxis width={68} domain={metric === "cacheHitRatio" ? [0, 1] : [0, "auto"]} tickFormatter={(v: number) => (meta.tick ?? meta.format)(v)} tick={{ fill: "var(--text-subtle)", fontSize: 11 }}
                axisLine={false} tickLine={false} tickCount={4} />
              {threshold && (
                <ReferenceLine y={threshold.value} stroke="var(--color-st-warning)" strokeDasharray="4 4"
                  label={{ value: threshold.label, position: "insideTopRight", fill: "var(--text-muted)", fontSize: 11 }} />
              )}
              <Tooltip
                cursor={{ stroke: "var(--border-strong)", strokeWidth: 1 }}
                content={({ active, payload }) => {
                  if (!active || !payload?.length) return null;
                  const p = payload[0].payload as Point;
                  return (
                    <div className="rounded-md border border-border bg-surface px-3 py-2 text-xs shadow-lg">
                      <p className="text-muted">{new Date(p.t * 1000).toLocaleString("en-US", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false })}</p>
                      <p className="mt-0.5 font-medium tabular-nums text-fg">{meta.format(p.v)}</p>
                    </div>
                  );
                }}
              />
              <Area type="monotone" dataKey="v" stroke="var(--series-1)" strokeWidth={2} fill={`url(#${gradientId})`}
                isAnimationActive={false} activeDot={{ r: 4, strokeWidth: 2, stroke: "var(--surface)" }} />
            </AreaChart>
          </ResponsiveContainer>
        )}
      </div>
    </Card>
  );
}
