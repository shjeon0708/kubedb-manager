import type {
  AlertChannel,
  AlertRule,
  Alerts,
  ClusterDetail,
  ClusterSummary,
  CreateDatabaseRequest,
  Database,
  DatabaseDetail,
  KubeEvent,
  MetricSeries,
  Overview,
  StorageClass,
  SystemInfo,
  UpdateDatabaseRequest,
  User,
} from "./types";

/** Error returned by the API, with field errors for forms. */
export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public fields?: Record<string, string>,
  ) {
    super(message);
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(`/api/v1${path}`, {
    method,
    credentials: "same-origin",
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (res.status === 401 && !path.startsWith("/auth/login") && !window.location.pathname.startsWith("/login")) {
    // Session expired: go back to login, keeping the current page to return to.
    const next = encodeURIComponent(window.location.pathname);
    // A full reload drops all cached query data of the expired session.
    // eslint-disable-next-line @next/next/no-location-assign-relative-destination
    window.location.href = `/login?next=${next}`;
    throw new ApiError(401, "unauthorized", "Login required");
  }
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    const e = data?.error ?? {};
    throw new ApiError(res.status, e.code ?? "error", e.message ?? res.statusText, e.fields);
  }
  return data as T;
}

const enc = encodeURIComponent;
const dbPath = (ns: string, name: string) => `/databases/${enc(ns)}/${enc(name)}`;
const qs = (params: Record<string, string | number | undefined>) => {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== "") p.set(k, String(v));
  const s = p.toString();
  return s ? `?${s}` : "";
};

export const api = {
  login: (username: string, password: string) =>
    request<{ user: User }>("POST", "/auth/login", { username, password }),
  logout: () => request<void>("POST", "/auth/logout", {}),
  me: () => request<User>("GET", "/auth/me"),
  systemInfo: () => request<SystemInfo>("GET", "/system/info"),

  overview: () => request<Overview>("GET", "/overview"),
  clusters: () => request<ClusterSummary[]>("GET", "/clusters"),
  cluster: (id: string) => request<ClusterDetail>("GET", `/clusters/${enc(id)}`),
  storageClasses: () => request<StorageClass[]>("GET", "/storageclasses"),
  namespaces: () => request<string[]>("GET", "/namespaces"),

  databases: (namespace?: string) => request<Database[]>("GET", `/databases${qs({ namespace })}`),
  database: (ns: string, name: string) => request<DatabaseDetail>("GET", dbPath(ns, name)),
  createDatabase: (req: CreateDatabaseRequest) => request<Database>("POST", "/databases", req),
  previewDatabase: (req: CreateDatabaseRequest) => request<{ yaml: string }>("POST", "/databases/preview", req),
  updateDatabase: (ns: string, name: string, req: UpdateDatabaseRequest) => request<Database>("PATCH", dbPath(ns, name), req),
  deleteDatabase: (ns: string, name: string, confirm: string) =>
    request<void>("DELETE", dbPath(ns, name), { confirm }),
  manifest: (ns: string, name: string) => request<{ yaml: string }>("GET", `${dbPath(ns, name)}/manifest`),
  metrics: (ns: string, name: string, range: string) =>
    request<MetricSeries>("GET", `${dbPath(ns, name)}/metrics${qs({ range })}`),
  databaseEvents: (ns: string, name: string) => request<KubeEvent[]>("GET", `${dbPath(ns, name)}/events`),
  events: (f: { namespace?: string; database?: string; type?: string; limit?: number } = {}) =>
    request<KubeEvent[]>("GET", `/events${qs(f)}`),

  alerts: () => request<Alerts>("GET", "/alerts"),
  saveAlertRule: ({ id, ...rule }: AlertRule) =>
    id ? request<AlertRule>("PUT", `/alerts/rules/${enc(id)}`, rule) : request<AlertRule>("POST", "/alerts/rules", rule),
  deleteAlertRule: (id: string) => request<void>("DELETE", `/alerts/rules/${enc(id)}`),
  saveAlertChannel: ({ id, name, type, enabled, config }: AlertChannel) => {
    const body = { name, type, enabled, config };
    return id ? request<AlertChannel>("PUT", `/alerts/channels/${enc(id)}`, body) : request<AlertChannel>("POST", "/alerts/channels", body);
  },
  deleteAlertChannel: (id: string) => request<void>("DELETE", `/alerts/channels/${enc(id)}`),
  testAlertChannel: (id: string) => request<void>("POST", `/alerts/channels/${enc(id)}/test`, {}),
};
