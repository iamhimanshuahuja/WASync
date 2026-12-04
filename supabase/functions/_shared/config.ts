// Device configuration returned to an activated desktop app: workspace,
// current license (plan, quota, usage) and the operator-managed WAHA connection.
import { admin } from "./device.ts";

export async function deviceConfig(db: ReturnType<typeof admin>, deviceId: string) {
  const { data: dev } = await db.from("devices").select("id, name, workspace_id, workspaces(name)").eq("id", deviceId).single();
  if (!dev) return null;
  const ws = dev.workspace_id as string;
  const [{ data: lics }, { data: waha }, { data: session }] = await Promise.all([
    db.from("licenses").select("*, plans(name, monthly_quota, max_devices)").eq("workspace_id", ws)
      .eq("status", "active").order("expires_at", { ascending: false }).limit(1),
    db.from("workspace_waha").select("base_url, session, api_key").eq("workspace_id", ws).maybeSingle(),
    // The workspace's own WhatsApp session (named after it), linked by QR in the app.
    db.rpc("workspace_waha_session", { p_workspace: ws }),
  ]);
  const l = lics?.[0];
  let license = null;
  if (l) {
    const { count } = await db.from("quota_reservations").select("id", { count: "exact", head: true })
      .eq("license_id", l.id).in("status", ["reserved", "consumed"]).gte("created_at", l.period_start);
    license = {
      status: new Date(l.expires_at) < new Date() ? "expired" : "active",
      planId: l.plan_id, planName: l.plans?.name ?? l.plan_id,
      quota: l.quota_override ?? l.plans?.monthly_quota ?? 0, used: count ?? 0,
      maxDevices: l.plans?.max_devices ?? 1,
      periodStart: l.period_start, periodEnd: l.period_end, expiresAt: l.expires_at,
    };
  }
  // deno-lint-ignore no-explicit-any
  const wsName = (dev as any).workspaces?.name ?? "";
  return {
    deviceName: dev.name,
    workspaceName: wsName,
    license,
    waha: waha ? { baseUrl: waha.base_url, session: (session as string | null) ?? waha.session, apiKey: waha.api_key ?? "" } : null,
  };
}
