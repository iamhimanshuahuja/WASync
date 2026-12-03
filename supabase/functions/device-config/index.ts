// POST (device token) -> { deviceName, workspaceName, license, waha }
// The desktop app polls this to show plan details and to apply the WAHA
// connection an operator configured for its workspace.
import { admin, deviceFromRequest, json } from "../_shared/device.ts";
import { deviceConfig } from "../_shared/config.ts";

Deno.serve(async (req) => {
  if (req.method !== "POST") return json({ error: "method_not_allowed" }, 405);
  const device = await deviceFromRequest(req);
  if (!device) return json({ error: "device_not_active" }, 403);
  const db = admin();
  let appVersion: unknown;
  try { appVersion = (await req.json()).appVersion; } catch { /* body optional */ }
  await db.from("devices").update({ last_seen_at: new Date().toISOString(), ...(typeof appVersion === "string" ? { app_version: appVersion.slice(0, 50) } : {}) }).eq("id", device);
  const cfg = await deviceConfig(db, device);
  if (!cfg) return json({ error: "device_not_active" }, 403);
  return json(cfg);
});
