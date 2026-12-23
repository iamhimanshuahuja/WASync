/// <reference types="vite/client" />
declare const __WASYNC_TARGET__: "local" | "cloud";

interface ImportMetaEnv {
  readonly VITE_SUPABASE_URL?: string;
  readonly VITE_SUPABASE_ANON_KEY?: string;
  readonly VITE_CLOUD_API_URL?: string;
}

declare module "swagger-ui-dist/swagger-ui-es-bundle.js" {
  export interface SwaggerSystem { preauthorizeApiKey(scheme: string, value: string): void }
  export default function SwaggerUI(options: Record<string, unknown>): SwaggerSystem;
}
