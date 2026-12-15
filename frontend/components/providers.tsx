"use client";
import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { usePathname } from "next/navigation";
import { ThemeProvider } from "next-themes";
import * as React from "react";
import { Toaster } from "sonner";
import { api } from "@/lib/api";

export function Providers({ children }: { children: React.ReactNode }) {
  const [client] = React.useState(
    () =>
      new QueryClient({
        defaultOptions: {
          queries: {
            staleTime: 10_000,
            refetchOnWindowFocus: true,
            retry: (count, err) => count < 2 && !(err && typeof err === "object" && "status" in err && (err as { status: number }).status < 500),
          },
        },
      }),
  );
  return (
    <ThemeProvider attribute="class" defaultTheme="dark" enableSystem={false} disableTransitionOnChange>
      <QueryClientProvider client={client}>
        <NamespaceProvider>{children}</NamespaceProvider>
        <Toaster theme="system" position="bottom-right" richColors closeButton />
      </QueryClientProvider>
    </ThemeProvider>
  );
}

// ---- namespace scope (top bar selector) ----

const ALL = "";
type NamespaceCtx = { namespace: string; setNamespace: (ns: string) => void; namespaces: string[] };
const NamespaceContext = React.createContext<NamespaceCtx>({ namespace: ALL, setNamespace: () => {}, namespaces: [] });

// The selection lives in localStorage so it survives reloads; useSyncExternalStore
// reads it without a hydration mismatch (the server snapshot is "all namespaces").
const NS_KEY = "kdm.namespace";
const NS_EVENT = "kdm-namespace";

function subscribeNamespace(cb: () => void) {
  window.addEventListener("storage", cb);
  window.addEventListener(NS_EVENT, cb);
  return () => {
    window.removeEventListener("storage", cb);
    window.removeEventListener(NS_EVENT, cb);
  };
}

function NamespaceProvider({ children }: { children: React.ReactNode }) {
  const namespace = React.useSyncExternalStore(subscribeNamespace, () => window.localStorage.getItem(NS_KEY) ?? ALL, () => ALL);
  const onLogin = usePathname().startsWith("/login");
  const { data: namespaces = [] } = useQuery({ queryKey: ["namespaces"], queryFn: api.namespaces, staleTime: Infinity, retry: false, enabled: !onLogin });
  const setNamespace = React.useCallback((ns: string) => {
    window.localStorage.setItem(NS_KEY, ns);
    window.dispatchEvent(new Event(NS_EVENT));
  }, []);
  const value = React.useMemo(
    () => ({ namespace: namespaces.length && !namespaces.includes(namespace) ? ALL : namespace, setNamespace, namespaces }),
    [namespace, setNamespace, namespaces],
  );
  return <NamespaceContext.Provider value={value}>{children}</NamespaceContext.Provider>;
}

/** The namespace chosen in the top bar; "" means all managed namespaces. */
export function useNamespace() {
  return React.useContext(NamespaceContext);
}
