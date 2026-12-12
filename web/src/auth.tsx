import { createContext, useContext } from 'react';
import type { AppMe, Me, ServerEntry } from './api';

/** The logged-in app user and their saved servers. */
export interface AppCtx {
  app: AppMe;
  servers: ServerEntry[];
  reloadServers: () => Promise<void>;
  /** Re-reads the app user (e.g. after MFA changes). */
  refreshMe: () => void;
  logout: () => void;
}

export const AppContext = createContext<AppCtx | null>(null);

export function useApp() {
  const ctx = useContext(AppContext);
  if (!ctx) throw new Error('useApp outside AppContext');
  return ctx;
}

/** The active MinIO server and what the saved identity may do there. */
export const ServerContext = createContext<{ server: ServerEntry; me: Me } | null>(null);

export function useServer() {
  const ctx = useContext(ServerContext);
  if (!ctx) throw new Error('useServer outside ServerContext');
  return ctx;
}

/** Kept for the server pages: `me` is the MinIO identity on the active server. */
export function useAuth() {
  const { me } = useServer();
  const { logout } = useApp();
  return { me, logout };
}
