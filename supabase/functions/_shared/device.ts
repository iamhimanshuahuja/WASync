// Shared helpers for device-authenticated edge functions (Deno).
import { createClient } from "jsr:@supabase/supabase-js@2";

export const admin = () =>
  createClient(Deno.env.get("SUPABASE_URL")!, Deno.env.get("SUPABASE_SERVICE_ROLE_KEY")!, { auth: { persistSession: false } });

export async function sha256(s: string) {
  const d = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(s));
  return [...new Uint8Array(d)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

export async function deviceFromRequest(req: Request) {
  const tok = req.headers.get("Authorization")?.replace(/^Bearer /, "");
  if (!tok) return null;
  const { data } = await admin().from("devices").select("id").eq("token_hash", await sha256(tok)).is("revoked_at", null).maybeSingle();
  return data?.id as string | undefined ?? null;
}

export const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
