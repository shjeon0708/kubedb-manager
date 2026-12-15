import { Bell } from "lucide-react";
import { EmptyState } from "@/components/page";
import { StatusBadge } from "@/components/status-badge";
import { formatDateTime, timeAgo } from "@/lib/format";
import type { KubeEvent } from "@/lib/types";

/** Troubleshooting feed: what happened, on which object, probable cause and next step. */
export function EventsList({ events, showDatabase = false }: { events: KubeEvent[]; showDatabase?: boolean }) {
  if (events.length === 0) return <EmptyState icon={Bell} title="No events" description="Kubernetes keeps events for about an hour by default." />;
  return (
    <ul className="divide-y divide-border">
      {events.map((e) => (
        <li key={e.id} className="grid grid-cols-1 gap-2 px-5 py-4 md:grid-cols-[150px_1fr]">
          <div className="flex items-center gap-2 md:block">
            {e.type === "Normal" && e.severity === "Healthy" ? (
              <span className="inline-flex items-center rounded-full bg-surface-2 px-2 py-0.5 text-[11px] font-medium text-muted">Info</span>
            ) : (
              <StatusBadge status={e.severity} size="sm" />
            )}
            <p className="text-xs text-muted md:mt-1.5" title={formatDateTime(e.time)}>{timeAgo(e.time)}</p>
          </div>
          <div className="min-w-0">
            <p className="text-sm">
              <span className="font-medium">{e.reason}</span>
              <span className="text-muted"> · {e.category}</span>
              {e.count > 1 && <span className="ml-2 rounded bg-surface-2 px-1.5 py-0.5 text-[11px] text-muted">×{e.count}</span>}
            </p>
            <p className="mt-0.5 break-words text-sm text-muted">{e.message}</p>
            <p className="mt-1 font-mono text-[11px] text-subtle">
              {showDatabase && e.database ? `${e.namespace}/${e.database} · ` : `${e.namespace} · `}{e.object}
            </p>
            {(e.cause || e.action) && (
              <div className="mt-2.5 rounded-md border border-border bg-surface-2/50 px-3 py-2 text-sm">
                {e.cause && <p><span className="text-subtle">Likely cause: </span>{e.cause}</p>}
                {e.action && <p className="mt-0.5"><span className="text-subtle">What to do: </span>{e.action}</p>}
              </div>
            )}
          </div>
        </li>
      ))}
    </ul>
  );
}
