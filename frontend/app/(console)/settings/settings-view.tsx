"use client";
import { useQuery } from "@tanstack/react-query";
import { Activity, Info, KeyRound, Server, Users } from "lucide-react";
import { KeyValue, PageHeader } from "@/components/page";
import { useNamespace } from "@/components/providers";
import { Card, CardBody, CardHeader } from "@/components/ui/card";
import { api } from "@/lib/api";

export function SettingsView() {
  const { data: info } = useQuery({ queryKey: ["system-info"], queryFn: api.systemInfo, staleTime: Infinity });
  const { data: me } = useQuery({ queryKey: ["me"], queryFn: api.me, staleTime: Infinity });
  const { namespaces } = useNamespace();

  return (
    <>
      <PageHeader title="Settings" description="v0.1 is configured through Helm values and environment variables; this page shows the effective settings." />
      <div className="grid grid-cols-1 gap-6 xl:grid-cols-2">
        <Card>
          <CardHeader title={<span className="flex items-center gap-2"><Users className="size-4 text-muted" />Users &amp; access</span>} />
          <CardBody>
            <KeyValue columns={2} items={[
              { label: "Signed in as", value: me?.name ?? "—" },
              { label: "Role", value: me?.role ?? "—" },
              { label: "Authentication", value: "Single administrator (bcrypt)" },
              { label: "Session", value: "HttpOnly cookie, SameSite=Strict" },
            ]} />
            <p className="mt-4 flex gap-2 text-xs text-muted"><Info className="size-3.5 shrink-0" />OIDC sign-in and role-based access (viewer / operator / admin) are planned for v0.2.</p>
          </CardBody>
        </Card>
        <Card>
          <CardHeader title={<span className="flex items-center gap-2"><Server className="size-4 text-muted" />Kubernetes</span>} />
          <CardBody>
            <KeyValue columns={2} items={[
              { label: "Connection", value: info?.demo ? "Demo (in-memory)" : "In-cluster ServiceAccount" },
              { label: "Operators", value: "CloudNativePG, Percona" },
              { label: "Managed namespaces", value: namespaces.join(", ") || "—" },
              { label: "Engines", value: info?.engines.map((e) => e.label).join(", ") ?? "—" },
            ]} />
          </CardBody>
        </Card>
        <Card>
          <CardHeader title={<span className="flex items-center gap-2"><Activity className="size-4 text-muted" />Monitoring</span>} />
          <CardBody>
            <KeyValue columns={2} items={[
              { label: "Provider", value: info?.monitoring ?? "—" },
              { label: "Lag warning", value: info ? `${info.replicationLagSec.warning} s` : "—" },
              { label: "Lag degraded", value: info ? `${info.replicationLagSec.degraded} s` : "—" },
            ]} />
          </CardBody>
        </Card>
        <Card>
          <CardHeader title={<span className="flex items-center gap-2"><KeyRound className="size-4 text-muted" />System</span>} />
          <CardBody>
            <KeyValue columns={2} items={[
              { label: "Version", value: info?.version ?? "—" },
              ...(info?.engines ?? []).map((e) => ({ label: `${e.label} versions`, value: e.versions.join(", ") })),
              { label: "Mode", value: info?.demo ? "Demo" : "Production" },
            ]} />
          </CardBody>
        </Card>
      </div>
    </>
  );
}
