import { cn } from "@/lib/utils";

/** Meter of used vs limit. Turns yellow at 75% and red at 90%; the number is always printed. */
export function UsageBar({ used, limit, label }: { used: number; limit: number; label: string }) {
  const ratio = limit > 0 ? Math.min(used / limit, 1) : 0;
  const pct = Math.round(ratio * 100);
  const tone = ratio >= 0.9 ? "bg-st-failed" : ratio >= 0.75 ? "bg-st-warning" : "bg-series-1";
  return (
    <div className="min-w-24" title={`${label}: ${pct}%`}>
      <div className="flex items-center gap-2">
        <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-surface-2" role="meter" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100} aria-label={label}>
          <div className={cn("h-full rounded-full", tone)} style={{ width: `${Math.max(pct, 2)}%` }} />
        </div>
        <span className="w-9 text-right text-xs tabular-nums text-muted">{limit > 0 ? `${pct}%` : "—"}</span>
      </div>
    </div>
  );
}
