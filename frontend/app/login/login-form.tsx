"use client";
import { useQuery } from "@tanstack/react-query";
import { ArrowRight, Info } from "lucide-react";
import { useState } from "react";
import { Logo } from "@/components/logo";
import { Button } from "@/components/ui/button";
import { Field, Input } from "@/components/ui/input";
import { api, ApiError } from "@/lib/api";

export function LoginForm() {
  const [username, setUsername] = useState("admin");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);
  const { data: info } = useQuery({ queryKey: ["system-info"], queryFn: api.systemInfo, retry: false });

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setPending(true);
    setError(null);
    try {
      await api.login(username, password);
      const next = new URLSearchParams(window.location.search).get("next");
      // Only follow same-site paths to avoid an open redirect.
      window.location.href = next && next.startsWith("/") && !next.startsWith("//") ? next : "/overview";
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Cannot reach the server");
      setPending(false);
    }
  }

  return (
    <main className="grid min-h-screen lg:grid-cols-[1fr_1.1fr]">
      <div className="flex flex-col justify-center px-6 py-12 sm:px-16">
        <div className="mx-auto w-full max-w-sm">
          <div className="mb-10 flex items-center gap-2.5">
            <Logo className="size-8" />
            <span className="text-lg font-semibold tracking-tight">KubeDB Manager</span>
          </div>
          <h1 className="text-2xl font-semibold tracking-tight">Welcome back</h1>
          <p className="mt-1.5 text-sm text-muted">Sign in to manage PostgreSQL on your Kubernetes cluster.</p>

          {info?.demo && (
            <div className="mt-6 flex gap-2.5 rounded-md border border-st-progressing/30 bg-st-progressing/8 px-3 py-2.5 text-sm">
              <Info className="mt-0.5 size-4 shrink-0 text-st-progressing" />
              <p className="text-muted">
                Demo mode with sample data. Sign in with <code className="text-fg">admin</code> / <code className="text-fg">demo</code>.
              </p>
            </div>
          )}

          <form onSubmit={submit} className="mt-8 space-y-5">
            <Field label="Username" htmlFor="username">
              <Input id="username" autoComplete="username" value={username} onChange={(e) => setUsername(e.target.value)} required />
            </Field>
            <Field label="Password" htmlFor="password" error={error ?? undefined}>
              <Input id="password" type="password" autoComplete="current-password" value={password}
                onChange={(e) => setPassword(e.target.value)} aria-invalid={!!error} required autoFocus />
            </Field>
            <Button type="submit" className="w-full" disabled={pending}>
              {pending ? "Signing in…" : <>Sign in <ArrowRight /></>}
            </Button>
          </form>
          <p className="mt-10 text-xs text-subtle">{info ? `Version ${info.version}` : " "}</p>
        </div>
      </div>

      <div className="relative hidden overflow-hidden border-l border-border bg-surface lg:block">
        <div className="absolute inset-0 bg-[radial-gradient(ellipse_at_top_right,color-mix(in_srgb,var(--brand)_14%,transparent),transparent_60%)]" />
        <div className="relative flex h-full flex-col justify-center px-16">
          <p className="text-sm font-medium text-brand">Kubernetes-native database operations</p>
          <h2 className="mt-3 max-w-md text-3xl font-semibold leading-tight tracking-tight">
            Create, observe and recover PostgreSQL clusters without writing YAML.
          </h2>
          <ul className="mt-8 space-y-3 text-sm text-muted">
            {[
              "Guided creation with CloudNativePG under the hood",
              "Replication, lag and resource health in one place",
              "Diagnoses that say what is wrong and what to check",
              "Every UI action maps to a Kubernetes resource you can inspect",
            ].map((t) => (
              <li key={t} className="flex items-center gap-2.5">
                <span className="size-1.5 rounded-full bg-brand" />
                {t}
              </li>
            ))}
          </ul>
        </div>
      </div>
    </main>
  );
}
