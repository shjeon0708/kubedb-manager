"use client";
import { useQuery } from "@tanstack/react-query";
import { Boxes, HardDrive, Layers, Puzzle, Server } from "lucide-react";
import { ErrorState, KeyValue, PageHeader } from "@/components/page";
import { StatusBadge } from "@/components/status-badge";
import { Card, CardBody, CardHeader } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, Td, Th, Tr } from "@/components/ui/table";
import { api } from "@/lib/api";
import { engineOf } from "@/lib/engines";
import { formatBytes, parseQuantity, timeAgo } from "@/lib/format";

export function ClustersView() {
  const { data, error, isLoading } = useQuery({ queryKey: ["cluster", "local"], queryFn: () => api.cluster("local"), refetchInterval: 30_000 });

  return (
    <>
      <PageHeader title="Clusters" description="The Kubernetes cluster KubeDB Manager is connected to: nodes, storage, operator and managed namespaces." />
      {error && <ErrorState error={error} className="mb-6" />}
      {isLoading || !data ? (
        <div className="space-y-6"><Skeleton className="h-32" /><Skeleton className="h-64" /></div>
      ) : (
        <div className="space-y-6">
          <Card>
            <CardHeader title={<span className="flex items-center gap-2"><Server className="size-4 text-muted" />{data.name}</span>}
              description="Connected through the in-cluster ServiceAccount." action={<StatusBadge status={data.status} />} />
            <CardBody>
              <KeyValue columns={4} items={[
                { label: "Kubernetes version", value: data.kubernetesVersion },
                { label: "Nodes ready", value: `${data.readyNodes} / ${data.nodeCount}` },
                { label: "Storage classes", value: data.storageClasses.length },
                { label: "Managed namespaces", value: data.namespaces.length },
              ]} />
            </CardBody>
          </Card>

          <div className="grid grid-cols-1 gap-6 xl:grid-cols-2">
            {data.operators.map((op) => (
              <Card key={op.engine}>
                <CardHeader title={<span className="flex items-center gap-2"><Puzzle className="size-4 text-muted" />{engineOf(op).label} operator</span>} action={<StatusBadge status={op.status} size="sm" />} />
                <CardBody>
                  <KeyValue columns={2} items={[
                    { label: "Operator", value: op.name },
                    { label: "Installed", value: op.installed ? "Yes" : "No" },
                    { label: "Version", value: op.version || "—" },
                    { label: "Namespace", value: op.namespace || "—" },
                  ]} />
                  {op.message && <p className="mt-4 text-sm text-muted">{op.message}</p>}
                </CardBody>
              </Card>
            ))}
          </div>

          <Card>
            <CardHeader title={<span className="flex items-center gap-2"><Boxes className="size-4 text-muted" />Nodes</span>} />
            <Table>
              <thead><tr><Th>Name</Th><Th>Status</Th><Th>Roles</Th><Th>CPU</Th><Th>Memory</Th><Th>DB pods</Th><Th>Kubelet</Th><Th>Age</Th></tr></thead>
              <tbody>
                {data.nodes.map((n) => (
                  <Tr key={n.name}>
                    <Td className="font-medium">{n.name}</Td>
                    <Td><StatusBadge status={n.status} size="sm" />{n.conditions.length > 0 && <p className="mt-0.5 text-xs text-st-warning">{n.conditions.join(", ")}</p>}</Td>
                    <Td className="text-muted">{n.roles.join(", ")}</Td>
                    <Td className="tabular-nums">{n.cpuAllocatable} cores</Td>
                    <Td className="tabular-nums">{formatBytes(parseQuantity(n.memoryAllocatable))}</Td>
                    <Td className="tabular-nums">{n.pods}</Td>
                    <Td className="text-muted">{n.kubeletVersion}</Td>
                    <Td className="text-muted">{timeAgo(n.createdAt)}</Td>
                  </Tr>
                ))}
              </tbody>
            </Table>
          </Card>

          <div className="grid grid-cols-1 gap-6 xl:grid-cols-2">
            <Card>
              <CardHeader title={<span className="flex items-center gap-2"><HardDrive className="size-4 text-muted" />Storage classes</span>} />
              <Table>
                <thead><tr><Th>Name</Th><Th>Provisioner</Th><Th>Expansion</Th><Th>Reclaim</Th></tr></thead>
                <tbody>
                  {data.storageClasses.map((s) => (
                    <Tr key={s.name}>
                      <Td className="font-medium">{s.name}{s.default && <span className="ml-2 rounded bg-brand/12 px-1.5 py-0.5 text-[10px] font-medium text-brand">default</span>}</Td>
                      <Td className="font-mono text-xs text-muted">{s.provisioner}</Td>
                      <Td>{s.allowVolumeExpansion ? "Yes" : "No"}</Td>
                      <Td className={s.reclaimPolicy === "Delete" ? "text-st-warning" : ""}>{s.reclaimPolicy}</Td>
                    </Tr>
                  ))}
                </tbody>
              </Table>
            </Card>
            <Card>
              <CardHeader title={<span className="flex items-center gap-2"><Layers className="size-4 text-muted" />Managed namespaces</span>} />
              <Table>
                <thead><tr><Th>Namespace</Th><Th>Pods ready</Th><Th>Volumes bound</Th></tr></thead>
                <tbody>
                  {data.namespaces.map((n) => (
                    <Tr key={n.name}>
                      <Td className="font-medium">{n.name}{!n.exists && <span className="ml-2 text-xs text-st-warning">missing</span>}</Td>
                      <Td className="tabular-nums">{n.podsReady} / {n.pods}</Td>
                      <Td className="tabular-nums">{n.pvcsBound} / {n.pvcs}</Td>
                    </Tr>
                  ))}
                </tbody>
              </Table>
            </Card>
          </div>
        </div>
      )}
    </>
  );
}
