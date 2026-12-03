// POST { code, name, platform, appVersion } -> { deviceToken, workspaceName }
// Called by the desktop app (no user session). The one-time code was issued
// by an operator in the superadmin portal. The device token is returned once
// and only its hash is stored.
import { admin, json, sha256 } from "../_shared/device.ts";
import { deviceToken, normalizeCode } from "../_shared/codes.ts";

const PLATFORMS = ["windows", "macos", "linux"];

Deno.serve(async (req) => {
  if (req.method !== "POST") return json({ error: "method_not_allowed" }, 405);
  let body: { code?: unknown; name?: unknown; platform?: unknown; appVersion?: unknown };
  try { body = await req.json(); } catch { return json({ error: "bad_request" }, 400); }
  const { code, name, platform, appVersion } = body;
  if (typeof code !== "string" || code.length > 64 || typeof name !== "string" || !PLATFORMS.includes(platform as string)) {
    return json({ error: "bad_request" }, 400);
  }
  const token = deviceToken();
  const db = admin();
  const { data, error } = await db.rpc("activate_device", {
    p_code_hash: await sha256(normalizeCode(code)),
    p_token_hash: await sha256(token),
    p_name: name.trim() || "Device",
    p_platform: platform,
    p_version: typeof appVersion === "string" ? appVersion : null,
  });
  if (error) return json({ error: "internal" }, 500);
  const row = data?.[0];
  if (row?.error) return json({ error: row.error }, 403);
  const { data: ws } = await db.from("workspaces").select("name").eq("id", row.workspace_id).single();
  await db.from("audit_log").insert({
    action: "device.activate", target: `device:${row.device_id}`,
    details: { workspace_id: row.workspace_id, name, platform, appVersion },
  });
  return json({ deviceToken: token, workspaceName: ws?.name ?? "" });
});
