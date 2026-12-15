import { STATUS } from "@/lib/status";
import type { Status } from "@/lib/types";
import { cn } from "@/lib/utils";

/** Status pill: icon + label + color, so state never relies on color alone. */
export function StatusBadge({ status, className, size = "md" }: { status: Status; className?: string; size?: "sm" | "md" }) {
  const s = STATUS[status] ?? STATUS.Unknown;
  const Icon = s.icon;
  return (
    <span
      title={s.description}
      className={cn(
        "inline-flex items-center gap-1.5 rounded-full font-medium",
        s.bg, s.text,
        size === "sm" ? "px-2 py-0.5 text-[11px]" : "px-2.5 py-1 text-xs",
        className,
      )}
    >
      <Icon className={cn(size === "sm" ? "size-3" : "size-3.5", status === "Progressing" && "animate-spin")} aria-hidden />
      {s.label}
    </span>
  );
}

/** Small colored dot with an accessible label, for dense lists. */
export function StatusDot({ status }: { status: Status }) {
  const s = STATUS[status] ?? STATUS.Unknown;
  return <span className={cn("inline-block size-2 shrink-0 rounded-full", s.dot)} role="img" aria-label={s.label} title={s.label} />;
}
