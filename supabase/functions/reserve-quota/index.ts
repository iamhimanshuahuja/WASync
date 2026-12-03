// POST { idempotencyKey } -> { reservationId } | 403 { error }
import { admin, deviceFromRequest, json } from "../_shared/device.ts";

Deno.serve(async (req) => {
  if (req.method !== "POST") return json({ error: "method_not_allowed" }, 405);
  const device = await deviceFromRequest(req);
  if (!device) return json({ error: "device_not_active" }, 403);
  const { idempotencyKey } = await req.json();
  if (typeof idempotencyKey !== "string" || idempotencyKey.length > 200) return json({ error: "bad_request" }, 400);
  const { data, error } = await admin().rpc("reserve_quota", { p_device: device, p_key: idempotencyKey, p_source: "local" });
  if (error) return json({ error: "internal" }, 500);
  const row = data?.[0];
  if (row?.error) return json({ error: row.error }, 403);
  return json({ reservationId: row.reservation_id });
});
