import { CheckCircle2, CircleDashed, HelpCircle, Loader2, TriangleAlert, XCircle, type LucideIcon } from "lucide-react";
import type { Status } from "./types";

/** One status vocabulary for every screen: color + icon + label, never color alone. */
export const STATUS: Record<Status, { label: string; icon: LucideIcon; text: string; bg: string; dot: string; description: string }> = {
  Healthy: { label: "Healthy", icon: CheckCircle2, text: "text-st-healthy", bg: "bg-st-healthy/12", dot: "bg-st-healthy", description: "Running as specified" },
  Progressing: { label: "Progressing", icon: Loader2, text: "text-st-progressing", bg: "bg-st-progressing/12", dot: "bg-st-progressing", description: "An operation is in progress" },
  Warning: { label: "Warning", icon: TriangleAlert, text: "text-st-warning", bg: "bg-st-warning/12", dot: "bg-st-warning", description: "Works, needs attention" },
  Degraded: { label: "Degraded", icon: CircleDashed, text: "text-st-degraded", bg: "bg-st-degraded/12", dot: "bg-st-degraded", description: "Part of the service is impaired" },
  Failed: { label: "Failed", icon: XCircle, text: "text-st-failed", bg: "bg-st-failed/12", dot: "bg-st-failed", description: "Not serving or operation failed" },
  Unknown: { label: "Unknown", icon: HelpCircle, text: "text-st-unknown", bg: "bg-st-unknown/12", dot: "bg-st-unknown", description: "State cannot be determined" },
};

export const STATUS_ORDER: Status[] = ["Failed", "Degraded", "Warning", "Unknown", "Progressing", "Healthy"];
