// Mirrors packages/api-contracts/openapi/local-api.yaml.
export type WorkerState =
  | "idle" | "processing" | "paused" | "waha_disconnected" | "internet_disconnected"
  | "license_expired" | "quota_exhausted" | "not_activated" | "error" | "stopped";

export interface WorkerStatus {
  state: WorkerState;
  detail?: string;
  activeCampaignId?: number;
  pending: number;
  sentToday: number;
  updatedAt: number;
}

export interface ServerStatus {
  status: string;
  host: string;
  activePort: number;
  preferredPort: number;
  url: string;
  startedAt: number;
  uptimeSeconds: number;
}

export interface AppStatus {
  server: ServerStatus;
  worker: WorkerStatus;
  version: string;
  edition: string;
}

export interface LocalSettings {
  host: string;
  preferredPort: number;
  autoSelectPort: boolean;
  openBrowserOnLaunch: boolean;
  backgroundProcessing: boolean;
  startOnLogin: boolean;
  desktopNotifications: boolean;
  wahaBaseUrl: string;
  wahaSession: string;
  cloudUrl: string;
  retentionDays: number;
}

export interface SettingsView extends LocalSettings {
  wahaApiKeyConfigured: boolean;
  wahaManaged: boolean;
  activeHost: string;
  activePort: number;
  activeUrl: string;
  portFellBack: boolean;
  dataDir: string;
  databasePath: string;
}

export type CampaignStatus = "draft" | "running" | "paused" | "completed" | "cancelled";
export type CampaignMode = "local" | "cloud";

export interface Campaign {
  id: number;
  name: string;
  templateId: number;
  listId: number;
  status: CampaignStatus;
  mode: CampaignMode;
  minDelayMs: number;
  maxDelayMs: number;
  attachmentId?: number;
  /** Unix ms: a draft with this set starts by itself at that time. */
  scheduledAt?: number;
  scheduleError?: string;
  createdAt: number;
  startedAt?: number;
  completedAt?: number;
  counts: { pending: number; sent: number; failed: number; unknown: number; skipped: number; cancelled: number };
}

export interface ContactList { id: number; name: string; contactCount: number }
export interface Template { id: number; name: string; body: string }

export interface LicensePlan {
  status: "active" | "expired";
  planId: string;
  planName: string;
  quota: number;
  used: number;
  maxDevices: number;
  periodStart: string;
  periodEnd: string;
  expiresAt: string;
}

export interface LicenseView {
  edition: "community" | "cloud";
  cloudUrl: string;
  activated: boolean;
  revoked: boolean;
  workspaceName?: string;
  deviceName?: string;
  license: LicensePlan | null;
  wahaManaged: boolean;
  checkedAt: number;
  syncError?: string;
}

export const needsActivation = (l: LicenseView) => l.edition === "cloud" && (!l.activated || l.revoked);

export interface ImportContact { phone: string; name: string; attributes?: Record<string, string> }
export interface ImportResult { imported: number; errors: { index: number; error: string }[] }
export interface ParsedSheet { headers: string[]; rows: string[][]; total: number }
export interface Attachment { id: number; fileName: string; mimeType: string; size: number }
export interface TestMessageInput { phone: string; defaultCountryCode: string; body: string; name?: string; attributes?: Record<string, string>; attachmentId?: number }

export type RecipientStatus = "draft" | "pending" | "sending" | "sent" | "failed" | "unknown" | "skipped" | "cancelled";
export interface Recipient { phone: string; name: string; status: RecipientStatus; error?: string; sentAt?: number; updatedAt: number }
export interface RecipientPage { total: number; items: Recipient[] }

export type WhatsAppStatus = "MISSING" | "STOPPED" | "STARTING" | "SCAN_QR_CODE" | "WORKING" | "FAILED" | "PASSKEY_REQUIRED" | "PASSKEY_CONFIRMATION_REQUIRED";
export interface WhatsAppConnection { configured: boolean; session: string; status: WhatsAppStatus; phone?: string; name?: string; error?: string }
export interface WhatsAppQR { mimetype: string; data: string }

// Public API (web app only): see packages/api-contracts/openapi/cloud-api.md.
export interface ApiToken {
  id: number; name: string; hint: string; access: "read" | "full"; status: "active" | "expired" | "revoked";
  createdBy: string; createdAt: number; expiresAt?: number; lastUsedAt?: number; revokedAt?: number;
  requests: number; messages: number; waiting: number; last24h: number; dailyLimit: number; canRevoke: boolean;
  lastIp?: string; allowedIps: string[]; deniedAt?: number; deniedIp?: string;
}
export interface OptOuts {
  /** Whether STOP replies are handled: off = can be turned on. */
  automatic: "on" | "off" | "unavailable";
  total: number;
  items: { phone: string; reason: string; createdAt: number; removable: boolean }[];
}
export interface ApiTokenUsage {
  token: ApiToken;
  days: { day: string; requests: number; errors: number }[];
  routes: { route: string; requests: number; errors: number }[];
}
export interface ApiMessage { id: number; phone: string; name: string; body: string; status: RecipientStatus; error?: string; createdAt: number; sentAt?: number }
export interface ApiMessagePage { total: number; items: ApiMessage[] }
