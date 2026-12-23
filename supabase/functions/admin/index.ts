// Superadmin API for the admin area of the web app (apps/web/src/admin, /admin).
//
// POST { action, ...params } with the operator's Supabase session JWT.
// Every call checks that the caller is in public.superadmins. Writes use the
// service role and always add a row to audit_log.
import { admin, json as plainJson, sha256 } from "../_shared/device.ts";
import { activationCode, normalizeCode } from "../_shared/codes.ts";

type Db = ReturnType<typeof admin>;
type Params = Record<string, unknown>;
type Ctx = { db: Db; actor: string; p: Params };

// The web app (admin area, /admin) runs on its own origin and sends a bearer
// token (no cookies), so CORS is needed. Restrict it with ADMIN_ALLOWED_ORIGINS (comma-separated).
function cors(req: Request): Record<string, string> {
  const allowed = (Deno.env.get("ADMIN_ALLOWED_ORIGINS") ?? "").split(",").map((s) => s.trim()).filter(Boolean);
  const origin = req.headers.get("Origin") ?? "";
  const allow = allowed.length === 0 ? "*" : allowed.includes(origin) ? origin : allowed[0];
  return {
    "Access-Control-Allow-Origin": allow,
    "Access-Control-Allow-Headers": "authorization, x-client-info, apikey, content-type",
    "Access-Control-Allow-Methods": "POST, OPTIONS",
    "Vary": "Origin",
  };
}

class HttpError extends Error {
  constructor(public status: number, message: string) { super(message); }
}
const bad = (m: string) => new HttpError(400, m);

const str = (p: Params, k: string, opt = false): string => {
  const v = p[k];
  if (typeof v === "string" && v.trim() !== "") return v.trim();
  if (opt && (v === undefined || v === null || v === "")) return "";
  throw bad(`${k} is required`);
};
const int = (p: Params, k: string, opt = false): number | null => {
  const v = p[k];
  if ((v === undefined || v === null || v === "") && opt) return null;
  const n = Number(v);
  if (!Number.isInteger(n) || n < 0) throw bad(`${k} must be a whole number`);
  return n;
};
const date = (p: Params, k: string, opt = false): string | null => {
  const v = p[k];
  if ((v === undefined || v === null || v === "") && opt) return null;
  const d = new Date(String(v));
  if (isNaN(d.getTime())) throw bad(`${k} must be a date`);
  return d.toISOString();
};
const must = <T>(r: { data: T; error: { message: string } | null }): T => {
  if (r.error) throw new HttpError(400, r.error.message);
  return r.data;
};

async function audit(c: Ctx, action: string, target: string, details: unknown = {}) {
  must(await c.db.from("audit_log").insert({ actor_id: c.actor, action, target, details }));
}

// Lists every auth user (the admin API pages at most 1000 per call).
async function allUsers(db: Db) {
  const out: { id: string; email?: string; created_at: string; last_sign_in_at?: string; banned_until?: string }[] = [];
  for (let page = 1; ; page++) {
    const { data, error } = await db.auth.admin.listUsers({ page, perPage: 1000 });
    if (error) throw new HttpError(500, error.message);
    out.push(...data.users);
    if (data.users.length < 1000) return out;
  }
}

async function activeLicense(db: Db, workspaceId: string) {
  const { data } = await db.from("licenses").select("*, plans(name, monthly_quota, max_devices)")
    .eq("workspace_id", workspaceId).eq("status", "active").order("expires_at", { ascending: false }).limit(1);
  return data?.[0] ?? null;
}

async function usedInPeriod(db: Db, licenseId: string, periodStart: string) {
  const { count } = await db.from("quota_reservations").select("id", { count: "exact", head: true })
    .eq("license_id", licenseId).in("status", ["reserved", "consumed"]).gte("created_at", periodStart);
  return count ?? 0;
}

const actions: Record<string, (c: Ctx) => Promise<unknown>> = {
  async me(c) {
    const { data } = await c.db.auth.admin.getUserById(c.actor);
    return { id: c.actor, email: data.user?.email };
  },

  async overview(c) {
    const today = new Date().toISOString().slice(0, 10);
    const monthStart = today.slice(0, 8) + "01";
    const [users, ws, lic, dev, usage] = await Promise.all([
      allUsers(c.db),
      c.db.from("workspaces").select("id", { count: "exact", head: true }),
      c.db.from("licenses").select("id", { count: "exact", head: true }).eq("status", "active").gt("expires_at", new Date().toISOString()),
      c.db.from("devices").select("id", { count: "exact", head: true }).is("revoked_at", null),
      c.db.from("usage_daily").select("sent").gte("day", monthStart),
    ]);
    return {
      users: users.length,
      workspaces: ws.count ?? 0,
      activeLicenses: lic.count ?? 0,
      activeDevices: dev.count ?? 0,
      sentThisMonth: (usage.data ?? []).reduce((s, r) => s + r.sent, 0),
    };
  },

  // ---- users ----
  async list_users(c) {
    const [users, sa, members] = await Promise.all([
      allUsers(c.db),
      c.db.from("superadmins").select("user_id"),
      c.db.from("workspace_members").select("user_id, role, workspaces(id, name)"),
    ]);
    const admins = new Set((sa.data ?? []).map((r) => r.user_id));
    return users.map((u) => ({
      id: u.id, email: u.email, createdAt: u.created_at, lastSignInAt: u.last_sign_in_at ?? null,
      banned: !!u.banned_until && new Date(u.banned_until) > new Date(),
      superadmin: admins.has(u.id),
      workspaces: (members.data ?? []).filter((m) => m.user_id === u.id)
        // deno-lint-ignore no-explicit-any
        .map((m: any) => ({ id: m.workspaces?.id, name: m.workspaces?.name, role: m.role })),
    })).sort((a, b) => (a.email ?? "").localeCompare(b.email ?? ""));
  },

  async create_user(c) {
    const email = str(c.p, "email").toLowerCase();
    const password = str(c.p, "password");
    if (password.length < 8) throw bad("password must be at least 8 characters");
    const { data, error } = await c.db.auth.admin.createUser({ email, password, email_confirm: true });
    if (error) throw bad(error.message);
    if (c.p.superadmin === true) must(await c.db.from("superadmins").insert({ user_id: data.user.id }));
    await audit(c, "user.create", `user:${data.user.id}`, { email, superadmin: c.p.superadmin === true });
    return { id: data.user.id };
  },

  async set_password(c) {
    const id = str(c.p, "userId");
    const password = str(c.p, "password");
    if (password.length < 8) throw bad("password must be at least 8 characters");
    const { error } = await c.db.auth.admin.updateUserById(id, { password });
    if (error) throw bad(error.message);
    await audit(c, "user.set_password", `user:${id}`);
    return { ok: true };
  },

  async set_banned(c) {
    const id = str(c.p, "userId");
    if (id === c.actor) throw bad("you cannot block yourself");
    const banned = c.p.banned === true;
    const { error } = await c.db.auth.admin.updateUserById(id, { ban_duration: banned ? "876000h" : "none" });
    if (error) throw bad(error.message);
    // A blocked user's API tokens stop for good, with everything they still have waiting.
    const revokedTokens = banned ? must(await c.db.rpc("revoke_api_tokens", { p_user: id })) : 0;
    await audit(c, banned ? "user.block" : "user.unblock", `user:${id}`, banned ? { revokedTokens } : {});
    return { ok: true };
  },

  async set_superadmin(c) {
    const id = str(c.p, "userId");
    if (c.p.value === true) {
      must(await c.db.from("superadmins").upsert({ user_id: id }));
    } else {
      if (id === c.actor) throw bad("you cannot remove your own superadmin role");
      must(await c.db.from("superadmins").delete().eq("user_id", id));
    }
    await audit(c, c.p.value === true ? "superadmin.grant" : "superadmin.revoke", `user:${id}`);
    return { ok: true };
  },

  // ---- workspaces ----
  async list_workspaces(c) {
    const [ws, users, devices] = await Promise.all([
      c.db.from("workspaces").select("id, name, owner_id, cloud_sync, created_at").order("created_at", { ascending: false }),
      allUsers(c.db),
      c.db.from("devices").select("workspace_id").is("revoked_at", null),
    ]);
    const email = new Map(users.map((u) => [u.id, u.email]));
    return await Promise.all(must(ws).map(async (w) => {
      const lic = await activeLicense(c.db, w.id);
      return {
        id: w.id, name: w.name, ownerEmail: email.get(w.owner_id) ?? null, createdAt: w.created_at,
        activeDevices: (devices.data ?? []).filter((d) => d.workspace_id === w.id).length,
        license: lic && {
          id: lic.id, planId: lic.plan_id, planName: lic.plans?.name, status: lic.status, expiresAt: lic.expires_at,
          quota: lic.quota_override ?? lic.plans?.monthly_quota, used: await usedInPeriod(c.db, lic.id, lic.period_start),
          maxDevices: lic.plans?.max_devices,
        },
      };
    }));
  },

  async get_workspace(c) {
    const id = str(c.p, "workspaceId");
    const ws = must(await c.db.from("workspaces").select("*").eq("id", id).single());
    const [users, members, licenses, devices, codes, usage, waha] = await Promise.all([
      allUsers(c.db),
      c.db.from("workspace_members").select("user_id, role").eq("workspace_id", id),
      c.db.from("licenses").select("*, plans(name, monthly_quota, max_devices, features)").eq("workspace_id", id).order("created_at", { ascending: false }),
      c.db.from("devices").select("id, name, platform, app_version, activated_at, last_seen_at, revoked_at").eq("workspace_id", id).order("activated_at", { ascending: false }),
      c.db.from("device_activation_codes").select("id, created_at, expires_at, used_at, device_id").eq("workspace_id", id).order("created_at", { ascending: false }).limit(20),
      c.db.from("usage_daily").select("day, sent").eq("workspace_id", id).order("day", { ascending: false }).limit(31),
      c.db.from("workspace_waha").select("base_url, session, api_key, updated_at").eq("workspace_id", id).maybeSingle(),
    ]);
    const email = new Map(users.map((u) => [u.id, u.email]));
    return {
      id: ws.id, name: ws.name, ownerId: ws.owner_id, ownerEmail: email.get(ws.owner_id) ?? null, createdAt: ws.created_at,
      apiDailyLimit: ws.api_daily_limit, // null = default
      members: (members.data ?? []).map((m) => ({ userId: m.user_id, email: email.get(m.user_id) ?? null, role: m.role })),
      licenses: await Promise.all((licenses.data ?? []).map(async (l) => ({
        id: l.id, planId: l.plan_id, planName: l.plans?.name, status: l.status,
        periodStart: l.period_start, periodEnd: l.period_end, expiresAt: l.expires_at,
        quotaOverride: l.quota_override, planQuota: l.plans?.monthly_quota, maxDevices: l.plans?.max_devices, webApp: l.plans?.features?.web_app === true,
        notes: l.notes, used: await usedInPeriod(c.db, l.id, l.period_start), createdAt: l.created_at,
      }))),
      devices: (devices.data ?? []).map((d) => ({
        id: d.id, name: d.name, platform: d.platform, appVersion: d.app_version,
        activatedAt: d.activated_at, lastSeenAt: d.last_seen_at, revokedAt: d.revoked_at,
      })),
      activationCodes: (codes.data ?? []).map((k) => ({ id: k.id, createdAt: k.created_at, expiresAt: k.expires_at, usedAt: k.used_at, deviceId: k.device_id })),
      usage: usage.data ?? [],
      // The API key itself is never sent to the portal.
      waha: waha.data ? { baseUrl: waha.data.base_url, session: waha.data.session, apiKeyConfigured: !!waha.data.api_key, updatedAt: waha.data.updated_at } : null,
    };
  },

  // WAHA connection pushed to every device of the workspace.
  // apiKey: omitted = keep the stored key, "" = remove it.
  async set_waha(c) {
    const id = str(c.p, "workspaceId");
    // Accept a pasted endpoint such as https://waha.example.com/api/sendText: keep only the server address.
    const baseUrl = str(c.p, "baseUrl").trim().replace(/\/+$/, "").replace(/\/api(\/[A-Za-z]*)?$/, "");
    if (!/^https?:\/\/[^\s/]+/.test(baseUrl)) throw bad("WAHA URL must start with http:// or https://");
    const row: Record<string, unknown> = {
      workspace_id: id, base_url: baseUrl, session: str(c.p, "session", true) || "default",
      updated_by: c.actor, updated_at: new Date().toISOString(),
    };
    if (c.p.apiKey !== undefined && c.p.apiKey !== null) row.api_key = String(c.p.apiKey) || null;
    must(await c.db.from("workspace_waha").upsert(row));
    await audit(c, "waha.set", `workspace:${id}`, { baseUrl, session: row.session, apiKeyChanged: "api_key" in row });
    return { ok: true };
  },

  async clear_waha(c) {
    const id = str(c.p, "workspaceId");
    must(await c.db.from("workspace_waha").delete().eq("workspace_id", id));
    await audit(c, "waha.clear", `workspace:${id}`);
    return { ok: true };
  },

  async create_workspace(c) {
    const name = str(c.p, "name");
    const ownerId = str(c.p, "ownerId");
    const ws = must(await c.db.from("workspaces").insert({ name, owner_id: ownerId }).select("id").single());
    must(await c.db.from("workspace_members").insert({ workspace_id: ws.id, user_id: ownerId, role: "owner" }));
    await audit(c, "workspace.create", `workspace:${ws.id}`, { name, ownerId });
    return { id: ws.id };
  },

  async rename_workspace(c) {
    const id = str(c.p, "workspaceId");
    const name = str(c.p, "name");
    must(await c.db.from("workspaces").update({ name }).eq("id", id));
    await audit(c, "workspace.rename", `workspace:${id}`, { name });
    return { ok: true };
  },

  async api_usage(c) {
    const rows = must(await c.db.rpc("api_usage_overview")) as Record<string, unknown>[];
    return rows.map((r) => ({
      workspaceId: r.workspace_id, name: r.name, activeTokens: r.active_tokens, dailyLimit: r.daily_limit,
      messages24h: r.messages_24h, usualPerDay: r.usual_per_day, sent24h: r.sent_24h, failed24h: r.failed_24h,
      requestsToday: r.requests_today, errorsToday: r.errors_today, stops7d: r.stops_7d, lastUsedAt: r.last_used_at, alerts: r.alerts,
    }));
  },

  // Emergency stop: revokes every token of the workspace and cancels what they have waiting.
  async revoke_api_tokens(c) {
    const id = str(c.p, "workspaceId");
    const revoked = must(await c.db.rpc("revoke_api_tokens", { p_workspace: id }));
    await audit(c, "workspace.api_revoke_all", `workspace:${id}`, { revoked });
    return { revoked };
  },

  // Messages each API token of the workspace may queue in 24 hours.
  // null = the default (1,000), 0 = no sending through the API.
  async set_api_limit(c) {
    const id = str(c.p, "workspaceId");
    const limit = int(c.p, "dailyLimit", true);
    must(await c.db.from("workspaces").update({ api_daily_limit: limit }).eq("id", id));
    await audit(c, "workspace.api_limit", `workspace:${id}`, { dailyLimit: limit });
    return { ok: true };
  },

  async delete_workspace(c) {
    const id = str(c.p, "workspaceId");
    const ws = must(await c.db.from("workspaces").select("name").eq("id", id).single());
    // quota_reservations reference licenses without cascade; remove them first.
    must(await c.db.from("quota_reservations").delete().eq("workspace_id", id));
    must(await c.db.from("workspaces").delete().eq("id", id));
    await audit(c, "workspace.delete", `workspace:${id}`, { name: ws.name });
    return { ok: true };
  },

  async add_member(c) {
    const id = str(c.p, "workspaceId");
    const email = str(c.p, "email").toLowerCase();
    const role = str(c.p, "role");
    if (!["owner", "admin", "member"].includes(role)) throw bad("role must be owner, admin or member");
    const user = (await allUsers(c.db)).find((u) => u.email?.toLowerCase() === email);
    if (!user) throw bad(`no user with email ${email}; create the user first`);
    must(await c.db.from("workspace_members").upsert({ workspace_id: id, user_id: user.id, role }));
    await audit(c, "workspace.member_set", `workspace:${id}`, { userId: user.id, email, role });
    return { ok: true };
  },

  async remove_member(c) {
    const id = str(c.p, "workspaceId");
    const userId = str(c.p, "userId");
    const ws = must(await c.db.from("workspaces").select("owner_id").eq("id", id).single());
    if (ws.owner_id === userId) throw bad("the workspace owner cannot be removed");
    must(await c.db.from("workspace_members").delete().eq("workspace_id", id).eq("user_id", userId));
    await audit(c, "workspace.member_remove", `workspace:${id}`, { userId });
    return { ok: true };
  },

  // ---- plans ----
  async list_plans(c) {
    return must(await c.db.from("plans").select("*").order("monthly_quota"));
  },

  async save_plan(c) {
    const id = str(c.p, "id").toLowerCase();
    if (!/^[a-z0-9_-]{2,40}$/.test(id)) throw bad("plan id: 2-40 lowercase letters, digits, - or _");
    // Keep other feature flags; web_app = desktop app + web app (cloud sending).
    const { data: cur } = await c.db.from("plans").select("features").eq("id", id).maybeSingle();
    const features = { ...(cur?.features ?? {}), web_app: c.p.webApp === true };
    const row = { id, name: str(c.p, "name"), monthly_quota: int(c.p, "monthlyQuota")!, max_devices: Math.max(1, int(c.p, "maxDevices")!), features };
    must(await c.db.from("plans").upsert(row));
    await audit(c, "plan.save", `plan:${id}`, row);
    return { ok: true };
  },

  // ---- downloads (app builds shared with customers) ----
  async list_versions(c) {
    const rows = must(await c.db.from("application_versions").select("*").order("released_at", { ascending: false }));
    return (rows as Record<string, unknown>[]).map((r) => ({
      version: r.version, platform: r.platform, channel: r.channel, downloadUrl: r.download_url,
      fileName: r.file_name, sizeBytes: r.size_bytes, storagePath: r.storage_path, notes: r.notes, releasedAt: r.released_at,
    }));
  },

  // Either storagePath (a file the portal uploaded to the "downloads" bucket)
  // or downloadUrl (an https link hosted elsewhere, e.g. a GitHub release).
  async save_version(c) {
    const version = str(c.p, "version");
    if (!/^\d+\.\d+\.\d+([-.+][0-9A-Za-z.-]+)?$/.test(version)) throw bad("version must look like 1.2.3");
    const platform = str(c.p, "platform");
    if (!["windows", "macos-arm64", "macos-amd64", "linux"].includes(platform)) throw bad("unknown platform");
    const storagePath = str(c.p, "storagePath", true);
    let downloadUrl = str(c.p, "downloadUrl", true);
    // The portal sends the public URL of an uploaded file (inside the function
    // SUPABASE_URL can be an internal address); fall back to computing it.
    if (storagePath && !downloadUrl) {
      downloadUrl = c.db.storage.from("downloads").getPublicUrl(storagePath).data.publicUrl;
    } else if (!/^https?:\/\/\S+$/.test(downloadUrl)) {
      throw bad("upload a file or give a download link starting with https://");
    }
    const row = {
      version, platform, channel: str(c.p, "channel", true) || "stable", download_url: downloadUrl,
      file_name: str(c.p, "fileName", true) || null, size_bytes: int(c.p, "sizeBytes", true),
      storage_path: storagePath || null, notes: str(c.p, "notes", true) || null, released_at: new Date().toISOString(),
    };
    must(await c.db.from("application_versions").upsert(row));
    await audit(c, "version.save", `version:${version}/${platform}`, { downloadUrl, storagePath });
    return { ok: true, downloadUrl };
  },

  async delete_version(c) {
    const version = str(c.p, "version"), platform = str(c.p, "platform");
    const row = must(await c.db.from("application_versions").select("storage_path").eq("version", version).eq("platform", platform).maybeSingle()) as { storage_path: string | null } | null;
    if (row?.storage_path) await c.db.storage.from("downloads").remove([row.storage_path]);
    must(await c.db.from("application_versions").delete().eq("version", version).eq("platform", platform));
    await audit(c, "version.delete", `version:${version}/${platform}`);
    return { ok: true };
  },

  // ---- licenses ----
  async create_license(c) {
    const workspaceId = str(c.p, "workspaceId");
    const planId = str(c.p, "planId");
    const periodStart = date(c.p, "periodStart")!;
    const periodEnd = date(c.p, "periodEnd")!;
    const expiresAt = date(c.p, "expiresAt")!;
    if (periodEnd <= periodStart) throw bad("period end must be after period start");
    const row = {
      workspace_id: workspaceId, plan_id: planId, period_start: periodStart, period_end: periodEnd, expires_at: expiresAt,
      quota_override: int(c.p, "quotaOverride", true), notes: str(c.p, "notes", true) || null,
    };
    // One active license per workspace keeps quota accounting unambiguous.
    must(await c.db.from("licenses").update({ status: "cancelled" }).eq("workspace_id", workspaceId).eq("status", "active"));
    const lic = must(await c.db.from("licenses").insert(row).select("id").single());
    await audit(c, "license.create", `license:${lic.id}`, row);
    return { id: lic.id };
  },

  async update_license(c) {
    const id = str(c.p, "licenseId");
    const patch: Record<string, unknown> = {};
    if (c.p.planId !== undefined) patch.plan_id = str(c.p, "planId");
    if (c.p.status !== undefined) {
      const s = str(c.p, "status");
      if (!["active", "suspended", "cancelled"].includes(s)) throw bad("status must be active, suspended or cancelled");
      patch.status = s;
    }
    if (c.p.periodStart !== undefined) patch.period_start = date(c.p, "periodStart");
    if (c.p.periodEnd !== undefined) patch.period_end = date(c.p, "periodEnd");
    if (c.p.expiresAt !== undefined) patch.expires_at = date(c.p, "expiresAt");
    if (c.p.quotaOverride !== undefined) patch.quota_override = int(c.p, "quotaOverride", true);
    if (c.p.notes !== undefined) patch.notes = str(c.p, "notes", true) || null;
    if (Object.keys(patch).length === 0) throw bad("nothing to change");
    const lic = must(await c.db.from("licenses").select("workspace_id").eq("id", id).single());
    if (patch.status === "active") {
      must(await c.db.from("licenses").update({ status: "cancelled" }).eq("workspace_id", lic.workspace_id).eq("status", "active").neq("id", id));
    }
    must(await c.db.from("licenses").update(patch).eq("id", id));
    await audit(c, "license.update", `license:${id}`, patch);
    return { ok: true };
  },

  // Starts a new quota period today (e.g. after a monthly renewal).
  async renew_license(c) {
    const id = str(c.p, "licenseId");
    const months = int(c.p, "months") || 1;
    const lic = must(await c.db.from("licenses").select("expires_at").eq("id", id).single());
    const start = new Date();
    const end = new Date(start); end.setMonth(end.getMonth() + months);
    const expires = new Date(Math.max(end.getTime(), new Date(lic.expires_at).getTime()));
    const patch = { status: "active", period_start: start.toISOString(), period_end: end.toISOString(), expires_at: expires.toISOString() };
    must(await c.db.from("licenses").update(patch).eq("id", id));
    await audit(c, "license.renew", `license:${id}`, patch);
    return { ok: true };
  },

  // ---- devices ----
  async create_activation_code(c) {
    const workspaceId = str(c.p, "workspaceId");
    const hours = int(c.p, "validHours", true) ?? 168;
    if (hours < 1 || hours > 24 * 30) throw bad("validHours must be between 1 and 720");
    const code = activationCode();
    const row = must(await c.db.from("device_activation_codes").insert({
      workspace_id: workspaceId, code_hash: await sha256(normalizeCode(code)), created_by: c.actor,
      expires_at: new Date(Date.now() + hours * 3600_000).toISOString(),
    }).select("id, expires_at").single());
    await audit(c, "device.code_create", `workspace:${workspaceId}`, { codeId: row.id, validHours: hours });
    return { code, expiresAt: row.expires_at };
  },

  async revoke_code(c) {
    const id = str(c.p, "codeId");
    must(await c.db.from("device_activation_codes").update({ expires_at: new Date().toISOString() }).eq("id", id).is("used_at", null));
    await audit(c, "device.code_revoke", `code:${id}`);
    return { ok: true };
  },

  async revoke_device(c) {
    const id = str(c.p, "deviceId");
    must(await c.db.from("devices").update({ revoked_at: new Date().toISOString() }).eq("id", id).is("revoked_at", null));
    await audit(c, "device.revoke", `device:${id}`);
    return { ok: true };
  },

  async rename_device(c) {
    const id = str(c.p, "deviceId");
    const name = str(c.p, "name");
    must(await c.db.from("devices").update({ name }).eq("id", id));
    await audit(c, "device.rename", `device:${id}`, { name });
    return { ok: true };
  },

  // ---- audit ----
  async audit_log(c) {
    const limit = Math.min(int(c.p, "limit", true) ?? 100, 500);
    const [rows, users] = await Promise.all([
      c.db.from("audit_log").select("*").order("id", { ascending: false }).limit(limit),
      allUsers(c.db),
    ]);
    const email = new Map(users.map((u) => [u.id, u.email]));
    return must(rows).map((r) => ({ id: r.id, actor: r.actor_id ? email.get(r.actor_id) ?? r.actor_id : "system", action: r.action, target: r.target, details: r.details, createdAt: r.created_at }));
  },
};

Deno.serve(async (req) => {
  const headers = cors(req);
  const json = (body: unknown, status = 200) => {
    const r = plainJson(body, status);
    for (const [k, v] of Object.entries(headers)) r.headers.set(k, v);
    return r;
  };
  if (req.method === "OPTIONS") return new Response("ok", { headers });
  if (req.method !== "POST") return json({ error: "method_not_allowed" }, 405);

  const db = admin();
  const jwt = req.headers.get("Authorization")?.replace(/^Bearer /, "") ?? "";
  const { data: auth } = jwt ? await db.auth.getUser(jwt) : { data: { user: null } };
  if (!auth.user) return json({ error: "not_signed_in" }, 401);
  const { data: sa } = await db.from("superadmins").select("user_id").eq("user_id", auth.user.id).maybeSingle();
  if (!sa) return json({ error: "not_superadmin" }, 403);

  let p: Params;
  try { p = await req.json(); } catch { return json({ error: "bad_request" }, 400); }
  const fn = actions[String(p.action)];
  if (!fn) return json({ error: `unknown action ${p.action}` }, 400);
  try {
    return json(await fn({ db, actor: auth.user.id, p }) ?? { ok: true });
  } catch (e) {
    if (e instanceof HttpError) return json({ error: e.message }, e.status);
    console.error(e);
    return json({ error: "internal" }, 500);
  }
});
