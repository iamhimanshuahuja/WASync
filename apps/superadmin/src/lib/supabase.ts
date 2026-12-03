import { createClient } from "@supabase/supabase-js";

const url = import.meta.env.VITE_SUPABASE_URL;
const key = import.meta.env.VITE_SUPABASE_ANON_KEY;
export const configured = Boolean(url && key);

// The portal only signs in and calls the `admin` edge function. All reads and
// writes happen there with the service role after a superadmin check.
export const supabase = createClient(url || "http://invalid.local", key || "missing", {
  auth: { persistSession: true, autoRefreshToken: true, storageKey: "wasync-admin-auth" },
});
