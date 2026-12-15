"use client";
import { useQuery } from "@tanstack/react-query";
import { useMemo, useState } from "react";
import { EventsList } from "@/components/database/events-list";
import { ErrorState, PageHeader } from "@/components/page";
import { useNamespace } from "@/components/providers";
import { Card, CardBody } from "@/components/ui/card";
import { Select } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { api } from "@/lib/api";

export function EventsView() {
  const { namespace } = useNamespace();
  const [type, setType] = useState("");
  const [category, setCategory] = useState("");
  const [database, setDatabase] = useState("");
  const { data, error, isLoading } = useQuery({
    queryKey: ["events", namespace, type],
    queryFn: () => api.events({ namespace: namespace || undefined, type: type || undefined, limit: 300 }),
    refetchInterval: 15_000,
  });
  const categories = useMemo(() => [...new Set((data ?? []).map((e) => e.category))].sort(), [data]);
  const databases = useMemo(() => [...new Set((data ?? []).map((e) => e.database).filter(Boolean) as string[])].sort(), [data]);
  const rows = (data ?? []).filter((e) => (!category || e.category === category) && (!database || e.database === database));

  return (
    <>
      <PageHeader title="Events & troubleshooting" description="Kubernetes events from managed namespaces, tied to databases, with likely causes and next steps." />
      {error && <ErrorState error={error} className="mb-4" />}
      <Card>
        <div className="flex flex-wrap items-center gap-3 border-b border-border p-3">
          <Select value={type} onChange={(e) => setType(e.target.value)} className="w-40" aria-label="Event type">
            <option value="">All types</option>
            <option value="Warning">Warnings</option>
            <option value="Normal">Normal</option>
          </Select>
          <Select value={category} onChange={(e) => setCategory(e.target.value)} className="w-44" aria-label="Category">
            <option value="">All categories</option>
            {categories.map((c) => <option key={c}>{c}</option>)}
          </Select>
          <Select value={database} onChange={(e) => setDatabase(e.target.value)} className="w-44" aria-label="Database">
            <option value="">All databases</option>
            {databases.map((d) => <option key={d}>{d}</option>)}
          </Select>
          <span className="ml-auto text-xs text-muted">{rows.length} events</span>
        </div>
        {isLoading ? <CardBody><Skeleton className="h-48" /></CardBody> : <EventsList events={rows} showDatabase />}
      </Card>
    </>
  );
}
