// POST { reservationId, result: "consumed" | "released" } -> 204
import { admin, deviceFromRequest, json } from "../_shared/device.ts";

Deno.serve(async (req) => {
  if (req.method !== "POST") return json({ error: "method_not_allowed" }, 405);
  const device = await deviceFromRequest(req);
  if (!device) return json({ error: "device_not_active" }, 403);
  const { reservationId, result } = await req.json();
  if (!["consumed", "released"].includes(result)) return json({ error: "bad_request" }, 400);
  const { error } = await admin().rpc("settle_quota", { p_device: device, p_reservation: reservationId, p_result: result });
  if (error) return json({ error: "internal" }, 500);
  return new Response(null, { status: 204 });
});
