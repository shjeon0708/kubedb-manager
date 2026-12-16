import type { AlertMetric, AlertRule } from "./types";

const COMPARE = { ">": "above", ">=": "at or above", "<": "below", "<=": "at or below" } as const;

export function formatMinutes(m: number): string {
  if (m > 0 && m % 1440 === 0) return `${m / 1440} day${m === 1440 ? "" : "s"}`;
  if (m > 0 && m % 60 === 0) return `${m / 60} hour${m === 60 ? "" : "s"}`;
  return `${m} minute${m === 1 ? "" : "s"}`;
}

/** The rule as a sentence, so that people can check what they configured. */
export function describeRule(rule: Pick<AlertRule, "operator" | "threshold" | "forMinutes">, metric?: AlertMetric): string {
  if (!metric) return "Unknown condition";
  const wait = rule.forMinutes > 0 ? ` for ${formatMinutes(rule.forMinutes)}` : "";
  const option = metric.options?.find((o) => o.value === rule.threshold);
  if (option) return `${metric.label} is ${option.label}${wait}`;
  const unit = metric.unit === "%" ? "%" : metric.unit ? ` ${metric.unit}` : "";
  return `${metric.label} is ${COMPARE[rule.operator]} ${rule.threshold}${unit}${wait}`;
}
