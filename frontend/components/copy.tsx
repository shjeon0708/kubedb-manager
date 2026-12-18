"use client";
import { Check, Copy } from "lucide-react";
import { useState } from "react";
import { cn } from "@/lib/utils";

export function CopyButton({ value, label = "Copy", className }: { value: string; label?: string; className?: string }) {
  const [done, setDone] = useState(false);
  return (
    <button
      type="button"
      onClick={async () => {
        await navigator.clipboard.writeText(value);
        setDone(true);
        setTimeout(() => setDone(false), 1500);
      }}
      className={cn("inline-flex items-center gap-1 rounded px-1.5 py-1 text-xs text-muted hover:bg-surface-2 hover:text-fg", className)}
      aria-label={label}
      title={label}
    >
      {done ? <Check className="size-3.5 text-st-healthy" /> : <Copy className="size-3.5" />}
    </button>
  );
}

/** Monospace value with a copy button, for hostnames and secret names. */
export function CopyValue({ value }: { value: string }) {
  return (
    <span className="inline-flex min-w-0 max-w-full items-center gap-1">
      <code className="truncate font-mono text-[13px]">{value}</code>
      <CopyButton value={value} label={`Copy ${value}`} className="shrink-0" />
    </span>
  );
}

/** YAML/code viewer with line numbers and a copy action. */
export function CodeBlock({ code, title }: { code: string; title?: string }) {
  const lines = code.replace(/\n$/, "").split("\n");
  return (
    <div className="overflow-hidden rounded-lg border border-border bg-surface">
      <div className="flex items-center justify-between border-b border-border bg-surface-2/60 px-4 py-2">
        <span className="font-mono text-xs text-muted">{title}</span>
        <CopyButton value={code} label="Copy YAML" />
      </div>
      <pre className="max-h-[560px] overflow-auto py-3 font-mono text-[12.5px] leading-5">
        {lines.map((l, i) => (
          <div key={i} className="flex">
            <span className="w-12 shrink-0 select-none pr-4 text-right text-subtle">{i + 1}</span>
            <span className="whitespace-pre pr-4">{highlightYaml(l)}</span>
          </div>
        ))}
      </pre>
    </div>
  );
}

function highlightYaml(line: string) {
  const m = /^(\s*-?\s*)([\w.\-/]+)(:)(.*)$/.exec(line);
  if (!m) return <span className="text-fg">{line}</span>;
  return (
    <>
      {m[1]}
      <span className="text-series-1">{m[2]}</span>
      <span className="text-subtle">{m[3]}</span>
      <span className="text-fg">{m[4]}</span>
    </>
  );
}
