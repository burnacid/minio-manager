export class ApiError extends Error {
  status: number;
  data: unknown;
  constructor(status: number, message: string, data?: unknown) {
    super(message);
    this.status = status;
    this.data = data;
  }
}

let onUnauthorized: (() => void) | null = null;
export function setUnauthorizedHandler(fn: () => void) {
  onUnauthorized = fn;
}

let onMfaSetupRequired: (() => void) | null = null;
export function setMfaSetupRequiredHandler(fn: () => void) {
  onMfaSetupRequired = fn;
}

// The server that server-scoped calls go to. Pages call '/api/users' etc.;
// request() rewrites that to '/api/s/{server}/users'. App-level calls use '/api/app/...'.
let activeServer: string | null = null;
export function setActiveServer(id: string | null) {
  activeServer = id;
}

/** Maps a server-scoped '/api/...' URL to the active server. */
export function serverUrl(url: string): string {
  if (!url.startsWith('/api/') || url.startsWith('/api/app/') || url.startsWith('/api/s/')) return url;
  if (!activeServer) throw new ApiError(400, 'No server selected');
  return `/api/s/${encodeURIComponent(activeServer)}/${url.slice(5)}`;
}

async function request<T>(method: string, url: string, body?: unknown): Promise<T> {
  const init: RequestInit = {
    method,
    credentials: 'same-origin',
    headers: { 'X-Requested-With': 'minio-manager' },
  };
  if (body instanceof FormData) {
    init.body = body;
  } else if (body !== undefined) {
    (init.headers as Record<string, string>)['Content-Type'] = 'application/json';
    init.body = JSON.stringify(body);
  }
  const res = await fetch(serverUrl(url), init);
  const text = await res.text();
  let data: unknown = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = null;
  }
  if (!res.ok) {
    const msg = (data as { error?: string } | null)?.error || `${res.status} ${res.statusText}`;
    if (res.status === 401 && !url.startsWith('/api/app/login') && !url.startsWith('/api/app/setup') && onUnauthorized) onUnauthorized();
    if (res.status === 403 && (data as { mfaSetupRequired?: boolean } | null)?.mfaSetupRequired && onMfaSetupRequired) onMfaSetupRequired();
    throw new ApiError(res.status, msg, data);
  }
  return data as T;
}

export const api = {
  get: <T>(url: string) => request<T>('GET', url),
  post: <T>(url: string, body?: unknown) => request<T>('POST', url, body ?? {}),
  put: <T>(url: string, body?: unknown) => request<T>('PUT', url, body ?? {}),
  del: <T>(url: string, body?: unknown) => request<T>('DELETE', url, body),
};

export const enc = encodeURIComponent;

// ---------- Types ----------

export interface AppMe {
  id: string;
  username: string;
  isAdmin: boolean;
  hasMfa: boolean;
  /** MFA is required on this server but not set up yet: only setup is possible. */
  mfaSetupRequired: boolean;
}

/** Response of a password login when a second factor is needed. */
export interface MfaChallenge {
  mfaRequired: true;
  methods: { totp: boolean; passkey: boolean; recovery: boolean };
}

export interface PasskeyInfo {
  id: string;
  name: string;
  passwordless: boolean;
  createdAt: string;
  lastUsedAt?: string;
}

export interface Security {
  totp: boolean;
  recoveryRemaining: number;
  passkeys: PasskeyInfo[];
  requireMfa: boolean;
}

export interface ServerEntry {
  id: string;
  name: string;
  endpoint: string;
  skipVerify: boolean;
  accessKey: string;
  hasSecret: boolean;
  createdAt: string;
}

export interface OverviewItem extends ServerEntry {
  status: 'ok' | 'error' | 'credentials';
  error?: string;
  isAdmin: boolean;
  version?: string;
  uptime?: number;
  nodes?: number;
  nodesOnline?: number;
  drives?: number;
  drivesOnline?: number;
  users?: number;
  groups?: number;
  policies?: number;
  buckets?: number;
  usage?: number;
  objects?: number;
}

export interface AppUser {
  id: string;
  username: string;
  isAdmin: boolean;
  mfa: boolean;
  servers: number;
  createdAt: string;
}

export interface TestResult {
  ok: boolean;
  error?: string;
  admin: boolean;
  version?: string;
}

export interface Permissions {
  users: boolean;
  groups: boolean;
  policies: boolean;
  accessKeys: boolean;
  buckets: boolean;
  serverInfo: boolean;
}

export interface Me {
  accessKey: string;
  endpoint: string;
  isAdmin: boolean;
  permissions: Permissions;
  createBucket: { unrestricted: boolean; patterns: string[] };
}

export interface User {
  name: string;
  status: 'enabled' | 'disabled' | string;
  policies: string[];
  groups: string[];
  updatedAt?: string;
}

export interface Group {
  name: string;
  status: string;
  members: string[];
  policies: string[];
}

export interface Policy {
  name: string;
  builtin: boolean;
  users: string[];
  groups: string[];
  policy?: unknown;
}

export interface AccessKey {
  accessKey: string;
  parentUser: string;
  status: 'on' | 'off' | string;
  name?: string;
  description?: string;
  expiration?: string;
  impliedPolicy: boolean;
  policy?: string;
}

export interface Bucket {
  name: string;
  created: string;
  size?: number;
  objects?: number;
  read?: boolean;
  write?: boolean;
}

export interface BucketDetail {
  name: string;
  versioning?: string;
  objectLock: boolean;
  objectLockMode?: string;
  quota?: number;
  anonymous?: string;
  bucketPolicy?: string;
  errors: Record<string, string>;
}

export interface ObjectEntry {
  key: string;
  name: string;
  isFolder: boolean;
  size: number;
  lastModified?: string;
  contentType?: string;
}

export interface Count {
  value?: number;
  error?: string;
}

export interface Dashboard {
  users: Count;
  groups: Count;
  policies: Count;
  buckets: Count;
  usage?: { size: number; objects: number };
  server?: {
    mode: string;
    region: string;
    deployment: string;
    usage: number;
    servers: { endpoint: string; state: string; version: string; uptime: number; drives: number; drivesOk: number }[] | null;
  };
  serverError?: string;
}

export interface ChangelogRelease {
  version: string;
  date?: string;
  sections: { title: string; items: string[] }[];
}

export interface About {
  version: string;
  repository: string;
  changelog: ChangelogRelease[];
}

/** Public project page (also shown before login). */
export const REPOSITORY_URL = 'https://github.com/burnacid/minio-manager';
