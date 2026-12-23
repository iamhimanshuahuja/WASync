// Admin area of the web app (superadmins only). Talks to the `admin` edge
// function with the same sign-in as the rest of the web app; that function
// re-checks the superadmin role on every call. Cloud target only.
import * as cloud from "@/lib/cloud";

export class AdminError extends Error {
  constructor(public status: number, message: string) { super(message); }
}

async function headers(extra: Record<string, string> = {}) {
  return { apikey: cloud.ANON_KEY, Authorization: `Bearer ${await cloud.token()}`, ...extra };
}

// Calls one action of the `admin` edge function.
export async function call<T = { ok: true }>(action: string, params: Record<string, unknown> = {}): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`${cloud.SUPABASE_URL}/functions/v1/admin`, {
      method: "POST", headers: await headers({ "Content-Type": "application/json" }), body: JSON.stringify({ action, ...params }),
    });
  } catch (e) {
    throw new AdminError(0, (e as Error).message);
  }
  const body = await res.json().catch(() => null);
  if (!res.ok) throw new AdminError(res.status, body?.error ?? res.statusText);
  return body as T;
}

// Installer uploads go to the public `downloads` storage bucket.
export async function uploadDownload(path: string, file: File) {
  const res = await fetch(`${cloud.SUPABASE_URL}/storage/v1/object/downloads/${path}`, {
    method: "POST", headers: await headers({ "x-upsert": "true", "Content-Type": file.type || "application/octet-stream" }), body: file,
  });
  if (!res.ok) throw new Error(`Upload failed: ${(await res.json().catch(() => null))?.message ?? res.statusText}`);
}
export const downloadUrl = (path: string) => `${cloud.SUPABASE_URL}/storage/v1/object/public/downloads/${path}`;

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
  /** Messages per API token in 24 hours; null = the default of 1,000. */
  apiDailyLimit: number | null;
  members: { userId: string; email: string | null; role: string }[];
  licenses: License[];
  devices: Device[];
  activationCodes: { id: string; createdAt: string; expiresAt: string; usedAt: string | null; deviceId: string | null }[];
  usage: { day: string; sent: number }[];
  waha: null | { baseUrl: string; session: string; apiKeyConfigured: boolean; updatedAt: string };
}

export interface AuditEntry { id: number; actor: string; action: string; target: string | null; details: unknown; createdAt: string }

export type ApiAlert = "spike" | "near_limit" | "failing" | "opt_outs" | "wrong_address" | "errors";
export interface ApiUse {
  workspaceId: string; name: string; activeTokens: number; dailyLimit: number;
  messages24h: number; usualPerDay: number; sent24h: number; failed24h: number;
  requestsToday: number; errorsToday: number; stops7d: number; lastUsedAt: string | null; alerts: ApiAlert[];
}
