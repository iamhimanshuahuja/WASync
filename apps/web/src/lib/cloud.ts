// Cloud sign-in (web app only). Talks to Supabase Auth's REST API directly so
// the desktop bundle carries no cloud SDK. The session is kept in
// localStorage like supabase-js does; no campaign state is ever kept here.

export const SUPABASE_URL = (import.meta.env.VITE_SUPABASE_URL ?? "").replace(/\/$/, "");
export const ANON_KEY = import.meta.env.VITE_SUPABASE_ANON_KEY ?? "";
export const API_URL = (import.meta.env.VITE_CLOUD_API_URL ?? "").replace(/\/$/, "");

const SESSION_KEY = "wasync.session";
const WS_KEY = "wasync.workspace";

export interface Session {
  access_token: string;
  refresh_token: string;
  expires_at: number; // unix seconds
  user: { id: string; email: string };
}

export interface CloudWorkspace {
  id: string;
  name: string;
  role: string;
  wahaConnected: boolean;
  webApp: boolean; // false: the plan includes the desktop app only
  license: { status: string; planName: string; quota: number; used: number; expiresAt: number } | null;
}

export class AuthError extends Error {}

type Listener = () => void;
const listeners = new Set<Listener>();
export function onAuthChange(l: Listener) {
  listeners.add(l);
  return () => void listeners.delete(l);
}
const emit = () => listeners.forEach((l) => l());

// Loaded lazily so this module has no side effects (and is dropped from the
// desktop bundle).
let session: Session | null | undefined;
function load(): Session | null {
  if (session === undefined) {
    try {
      session = JSON.parse(localStorage.getItem(SESSION_KEY) ?? "null");
    } catch {
      session = null;
    }
  }
  return session ?? null;
}

function save(s: Session | null) {
  session = s;
  if (s) localStorage.setItem(SESSION_KEY, JSON.stringify(s));
  else localStorage.removeItem(SESSION_KEY);
  emit();
}

export const currentSession = () => load();

async function gotrue<T>(path: string, init: RequestInit & { token?: string } = {}): Promise<T> {
  if (!SUPABASE_URL || !ANON_KEY) throw new AuthError("This web app is not configured (VITE_SUPABASE_URL / VITE_SUPABASE_ANON_KEY).");
  const res = await fetch(`${SUPABASE_URL}/auth/v1${path}`, {
    ...init,
    headers: { apikey: ANON_KEY, "Content-Type": "application/json", ...(init.token ? { Authorization: `Bearer ${init.token}` } : {}) },
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new AuthError(data.msg ?? data.error_description ?? data.message ?? "Sign-in failed");
  return data as T;
}

const toSession = (d: { access_token: string; refresh_token: string; expires_in: number; user: { id: string; email: string } }): Session => ({
  access_token: d.access_token, refresh_token: d.refresh_token,
  expires_at: Math.floor(Date.now() / 1000) + d.expires_in, user: { id: d.user.id, email: d.user.email },
});

export async function signIn(email: string, password: string) {
  const d = await gotrue<Parameters<typeof toSession>[0]>("/token?grant_type=password", { method: "POST", body: JSON.stringify({ email, password }) });
  save(toSession(d));
}

export async function signOut() {
  const s = load();
  save(null);
  if (s) await gotrue("/logout", { method: "POST", token: s.access_token }).catch(() => {});
}

export const sendPasswordReset = (email: string) =>
  gotrue("/recover", { method: "POST", body: JSON.stringify({ email, redirect_to: location.origin + "/" }) });

export async function setPassword(password: string) {
  const t = await token();
  await gotrue("/user", { method: "PUT", token: t, body: JSON.stringify({ password }) });
}

// After a reset link, Supabase redirects here with the session in the URL
// fragment (#access_token=...&type=recovery).
export function takeSessionFromUrl(): "recovery" | "signed_in" | null {
  const h = new URLSearchParams(location.hash.slice(1));
  const at = h.get("access_token"), rt = h.get("refresh_token");
  if (!at || !rt) return null;
  const payload = JSON.parse(atob(at.split(".")[1].replace(/-/g, "+").replace(/_/g, "/")));
  save({ access_token: at, refresh_token: rt, expires_at: Number(h.get("expires_at")) || payload.exp, user: { id: payload.sub, email: payload.email } });
  history.replaceState(null, "", location.pathname);
  return h.get("type") === "recovery" ? "recovery" : "signed_in";
}

let refreshing: Promise<void> | null = null;

// token returns a valid access token, refreshing it shortly before expiry.
export async function token(): Promise<string> {
  const session = load();
  if (!session) throw new AuthError("Sign in to continue.");
  if (session.expires_at - Date.now() / 1000 < 60) {
    refreshing ??= gotrue<Parameters<typeof toSession>[0]>("/token?grant_type=refresh_token", {
      method: "POST", body: JSON.stringify({ refresh_token: session.refresh_token }),
    }).then((d) => save(toSession(d)), (e) => { save(null); throw e; }).finally(() => { refreshing = null; });
    await refreshing;
  }
  return load()!.access_token;
}

export function sessionExpired() {
  save(null);
}

// ---- workspace ----

let workspace: string | undefined;
export const currentWorkspace = () => (workspace ??= localStorage.getItem(WS_KEY) ?? "");
export function chooseWorkspace(id: string) {
  workspace = id;
  localStorage.setItem(WS_KEY, id);
}

export async function me(): Promise<{ user: { id: string; email: string }; workspaces: CloudWorkspace[]; superadmin?: boolean }> {
  const res = await fetch(`${API_URL}/api/me`, { headers: { Authorization: `Bearer ${await token()}` } });
  if (res.status === 401) {
    sessionExpired();
    throw new AuthError("Your session has ended. Sign in again.");
  }
  if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error ?? res.statusText);
  return res.json();
}

// Latest published desktop builds (public table), for desktop-only accounts.
export async function desktopDownloads(): Promise<{ platform: string; version: string; download_url: string }[]> {
  if (!SUPABASE_URL || !ANON_KEY) return [];
  const res = await fetch(`${SUPABASE_URL}/rest/v1/application_versions?select=platform,version,download_url&channel=eq.stable&order=released_at.desc`,
    { headers: { apikey: ANON_KEY } });
  if (!res.ok) return [];
  const rows: { platform: string; version: string; download_url: string }[] = await res.json();
  return rows.filter((r, i) => rows.findIndex((x) => x.platform === r.platform) === i);
}
