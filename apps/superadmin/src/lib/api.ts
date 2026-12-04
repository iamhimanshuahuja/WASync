import { FunctionsHttpError } from "@supabase/supabase-js";
import { supabase } from "./supabase";

export class AdminError extends Error {
  constructor(public status: number, message: string) { super(message); }
}

// Calls one action of the `admin` edge function.
export async function call<T = { ok: true }>(action: string, params: Record<string, unknown> = {}): Promise<T> {
  const { data, error } = await supabase.functions.invoke("admin", { body: { action, ...params } });
  if (error) {
    if (error instanceof FunctionsHttpError) {
      const res = error.context as Response;
      let msg = res.statusText;
      try { msg = (await res.json()).error ?? msg; } catch { /* not JSON */ }
      throw new AdminError(res.status, msg);
    }
    throw new AdminError(0, error.message);
  }
  return data as T;
}

export interface Overview { users: number; workspaces: number; activeLicenses: number; activeDevices: number; sentThisMonth: number }

export interface User {
  id: string; email: string; createdAt: string; lastSignInAt: string | null;
  banned: boolean; superadmin: boolean; workspaces: { id: string; name: string; role: string }[];
}

export interface Plan { id: string; name: string; monthly_quota: number; max_devices: number; features?: { web_app?: boolean } }

export interface WorkspaceRow {
  id: string; name: string; ownerEmail: string | null; createdAt: string; activeDevices: number;
  license: null | { id: string; planId: string; planName: string; status: string; expiresAt: string; quota: number; used: number; maxDevices: number };
}

export interface License {
  id: string; planId: string; planName: string; status: "active" | "suspended" | "cancelled";
  periodStart: string; periodEnd: string; expiresAt: string;
  quotaOverride: number | null; planQuota: number; maxDevices: number; webApp?: boolean; notes: string | null; used: number; createdAt: string;
}

export interface Device {
  id: string; name: string; platform: string; appVersion: string | null;
  activatedAt: string; lastSeenAt: string | null; revokedAt: string | null;
}

export interface Workspace {
  id: string; name: string; ownerId: string; ownerEmail: string | null; createdAt: string;
  members: { userId: string; email: string | null; role: string }[];
  licenses: License[];
  devices: Device[];
  activationCodes: { id: string; createdAt: string; expiresAt: string; usedAt: string | null; deviceId: string | null }[];
  usage: { day: string; sent: number }[];
  waha: null | { baseUrl: string; session: string; apiKeyConfigured: boolean; updatedAt: string };
}

export interface AuditEntry { id: number; actor: string; action: string; target: string | null; details: unknown; createdAt: string }
