/// <reference types="vite/client" />
declare const __WASYNC_TARGET__: "local" | "cloud";

interface ImportMetaEnv {
  readonly VITE_SUPABASE_URL?: string;
  readonly VITE_SUPABASE_ANON_KEY?: string;
  readonly VITE_CLOUD_API_URL?: string;
}
