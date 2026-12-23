// Backend adapter. The same UI runs against two backends:
//   LocalBackend - the Go app on 127.0.0.1 (cookie session + CSRF header)
//   CloudBackend - the WASync cloud API (Supabase JWT), commercial tier
// Pages only use the `Backend` interface, so features stay identical in both.
import * as cloud from "./cloud";
import type { AppStatus, Campaign, ContactList, SettingsView, Template, WorkerStatus, LocalSettings, LicenseView, ImportContact, ImportResult, ParsedSheet, Attachment, TestMessageInput, ApiToken, ApiTokenUsage, ApiMessagePage, OptOuts, RecipientPage, WhatsAppConnection, WhatsAppQR } from "./types";

export class ApiError extends Error {
  constructor(public status: number, message: string, public body?: unknown) {
    super(message);
  }
}

export interface Backend {
  readonly target: "local" | "cloud";
  status(): Promise<AppStatus>;
  subscribe(onStatus: (s: WorkerStatus) => void, onError?: () => void): () => void;
  campaigns(): Promise<Campaign[]>;
  createCampaign(c: Partial<Campaign>): Promise<Campaign>;
  campaignAction(id: number, action: "start" | "pause" | "resume" | "cancel"): Promise<Campaign>;
  /** Set (ms) or clear (null) the start time of a draft. */
  scheduleCampaign(id: number, scheduledAt: number | null): Promise<Campaign>;
  campaign(id: number): Promise<Campaign>;
  recipients(id: number, opts?: { status?: string; q?: string; limit?: number; offset?: number }): Promise<RecipientPage>;
  lists(): Promise<ContactList[]>;
  createList(name: string): Promise<{ id: number }>;
  importContacts(listId: number, consentSource: string, contacts: ImportContact[], defaultCountryCode?: string): Promise<ImportResult>;
  parseImport(file: File): Promise<ParsedSheet>;
  uploadImage(file: File): Promise<Attachment>;
  attachmentUrl(id: number): string;
  sendTest(t: TestMessageInput): Promise<{ to: string; text: string }>;
  templates(): Promise<Template[]>;
  createTemplate(name: string, body: string): Promise<{ id: number }>;
  pauseAll(): Promise<void>;
  resumeAll(): Promise<void>;
  // One-time WhatsApp setup: the workspace's own session, linked by QR.
  whatsapp(): Promise<WhatsAppConnection>;
  connectWhatsApp(): Promise<WhatsAppConnection>;
  whatsappQR(): Promise<WhatsAppQR>;
  logoutWhatsApp(): Promise<WhatsAppConnection>;
  // Web app only: API tokens for the public API (/api/v1)
  apiTokens?(): Promise<ApiToken[]>;
  /** The secret is returned only here. */
  createApiToken?(t: { name: string; access: ApiToken["access"]; expiresAt?: number; allowedIps: string[] }): Promise<{ token: ApiToken; secret: string }>;
  revokeApiToken?(id: number): Promise<ApiToken>;
  apiTokenUsage?(id: number): Promise<ApiTokenUsage>;
  setApiTokenIps?(id: number, allowedIps: string[]): Promise<ApiToken>;
  // Web app only: numbers that must not be messaged, and STOP replies
  optOuts?(): Promise<OptOuts>;
  turnOnStopReplies?(): Promise<OptOuts>;
  removeOptOut?(phone: string): Promise<void>;
  /** Messages sent one at a time through the API, newest first. */
  apiMessages?(limit?: number): Promise<ApiMessagePage>;
  // Local-only capabilities (undefined in cloud mode)
  settings?(): Promise<SettingsView>;
  saveSettings?(s: LocalSettings): Promise<SettingsView>;
  changePort?(port: number): Promise<{ url: string; activePort: number }>;
  setWahaKey?(apiKey: string): Promise<void>;
  license?(refresh?: boolean): Promise<LicenseView>;
  activateLicense?(key: string, cloudUrl?: string): Promise<LicenseView>;
  deactivateLicense?(): Promise<LicenseView>;
  exit?(force: boolean): Promise<void>;
}

class LocalBackend implements Backend {
  readonly target = "local" as const;
  private csrf: Promise<string> | null = null;

  private token() {
    this.csrf ??= this.req<{ csrfToken: string }>("GET", "/api/session").then((s) => s.csrfToken);
    return this.csrf;
  }

  private async req<T>(method: string, path: string, body?: unknown): Promise<T> {
    const headers: Record<string, string> = {};
    if (body !== undefined) headers["Content-Type"] = "application/json";
    if (method !== "GET") headers["X-WASync-CSRF"] = await this.token();
    const res = await fetch(path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body), credentials: "same-origin" });
    const data = res.headers.get("content-type")?.includes("json") ? await res.json() : undefined;
    if (!res.ok) throw new ApiError(res.status, (data as { error?: string })?.error ?? res.statusText, data);
    return data as T;
  }

  status = () => this.req<AppStatus>("GET", "/api/status");
  subscribe(onStatus: (s: WorkerStatus) => void, onError?: () => void) {
    const es = new EventSource("/api/events");
    es.addEventListener("status", (e) => onStatus(JSON.parse((e as MessageEvent).data)));
    es.onerror = () => onError?.();
    return () => es.close();
  }
  campaigns = () => this.req<Campaign[]>("GET", "/api/campaigns");
  createCampaign = (c: Partial<Campaign>) => this.req<Campaign>("POST", "/api/campaigns", c);
  campaignAction = (id: number, a: string) => this.req<Campaign>("POST", `/api/campaigns/${id}/${a}`);
  scheduleCampaign = (id: number, scheduledAt: number | null) => this.req<Campaign>("POST", `/api/campaigns/${id}/schedule`, { scheduledAt });
  campaign = (id: number) => this.req<Campaign>("GET", `/api/campaigns/${id}`);
  recipients = (id: number, o: { status?: string; q?: string; limit?: number; offset?: number } = {}) => {
    const p = new URLSearchParams();
    for (const [k, v] of Object.entries(o)) if (v !== undefined && v !== "") p.set(k, String(v));
    return this.req<RecipientPage>("GET", `/api/campaigns/${id}/recipients?${p}`);
  };
  lists = () => this.req<ContactList[]>("GET", "/api/lists");
  createList = (name: string) => this.req<{ id: number }>("POST", "/api/lists", { name });
  importContacts = (listId: number, consentSource: string, contacts: ImportContact[], defaultCountryCode = "") =>
    this.req<ImportResult>("POST", `/api/lists/${listId}/contacts`, { consentSource, contacts, defaultCountryCode });
  private async upload<T>(path: string, file: File): Promise<T> {
    const fd = new FormData();
    fd.append("file", file);
    const res = await fetch(path, { method: "POST", body: fd, credentials: "same-origin", headers: { "X-WASync-CSRF": await this.token() } });
    const data = res.headers.get("content-type")?.includes("json") ? await res.json() : undefined;
    if (!res.ok) throw new ApiError(res.status, (data as { error?: string })?.error ?? res.statusText, data);
    return data as T;
  }
  parseImport = (file: File) => this.upload<ParsedSheet>("/api/import/parse", file);
  uploadImage = (file: File) => this.upload<Attachment>("/api/attachments", file);
  attachmentUrl = (id: number) => `/api/attachments/${id}`;
  sendTest = (t: TestMessageInput) => this.req<{ to: string; text: string }>("POST", "/api/test-message", t);
  templates = () => this.req<Template[]>("GET", "/api/templates");
  createTemplate = (name: string, body: string) => this.req<{ id: number }>("POST", "/api/templates", { name, body });
  pauseAll = async () => void (await this.req("POST", "/api/queue/pause"));
  resumeAll = async () => void (await this.req("POST", "/api/queue/resume"));
  whatsapp = () => this.req<WhatsAppConnection>("GET", "/api/whatsapp");
  connectWhatsApp = () => this.req<WhatsAppConnection>("POST", "/api/whatsapp/connect");
  whatsappQR = () => this.req<WhatsAppQR>("GET", "/api/whatsapp/qr");
  logoutWhatsApp = () => this.req<WhatsAppConnection>("POST", "/api/whatsapp/logout");
  settings = () => this.req<SettingsView>("GET", "/api/settings");
  saveSettings = (s: LocalSettings) => this.req<SettingsView>("PUT", "/api/settings", s);
  changePort = (port: number) => this.req<{ url: string; activePort: number }>("POST", "/api/settings/port", { port });
  setWahaKey = async (apiKey: string) => void (await this.req("PUT", "/api/credentials/waha", { apiKey }));
  license = (refresh = false) => this.req<LicenseView>("GET", "/api/license" + (refresh ? "?refresh=1" : ""));
  activateLicense = (key: string, cloudUrl = "") => this.req<LicenseView>("POST", "/api/license/activate", { key, cloudUrl });
  deactivateLicense = () => this.req<LicenseView>("POST", "/api/license/deactivate");
  exit = async (force: boolean) => void (await this.req("POST", "/api/app/exit", { force }));
}

// Cloud backend: the same /api resources, served by the WASync cloud service
// (apps/cloud-worker) with a Supabase sign-in and a chosen workspace.
class CloudBackend implements Backend {
  readonly target = "cloud" as const;
  private mediaToken = "";

  private async headers(extra: Record<string, string> = {}) {
    return { ...extra, Authorization: `Bearer ${await cloud.token()}`, "X-WASync-Workspace": cloud.currentWorkspace() };
  }

  private async parse<T>(res: Response): Promise<T> {
    const data = res.headers.get("content-type")?.includes("json") ? await res.json() : undefined;
    if (res.status === 401) cloud.sessionExpired();
    if (!res.ok) throw new ApiError(res.status, (data as { error?: string })?.error ?? res.statusText, data);
    return data as T;
  }

  private async req<T>(method: string, path: string, body?: unknown): Promise<T> {
    const headers = await this.headers(body === undefined ? {} : { "Content-Type": "application/json" });
    const res = await fetch(cloud.API_URL + path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
    return this.parse<T>(res);
  }

  private async upload<T>(path: string, file: File): Promise<T> {
    const fd = new FormData();
    fd.append("file", file);
    return this.parse<T>(await fetch(cloud.API_URL + path, { method: "POST", body: fd, headers: await this.headers() }));
  }

  status = async () => {
    const s = await this.req<AppStatus & { mediaToken?: string }>("GET", "/api/status");
    if (s.mediaToken) this.mediaToken = s.mediaToken;
    return s;
  };
  // No server push in the cloud: poll the status every few seconds.
  subscribe(onStatus: (s: WorkerStatus) => void, onError?: () => void) {
    let stopped = false;
    const tick = () => this.status().then((s) => !stopped && onStatus(s.worker), () => !stopped && onError?.());
    tick();
    const t = setInterval(tick, 4000);
    return () => { stopped = true; clearInterval(t); };
  }
  campaigns = () => this.req<Campaign[]>("GET", "/api/campaigns");
  createCampaign = (c: Partial<Campaign>) => this.req<Campaign>("POST", "/api/campaigns", { ...c, mode: "cloud" });
  campaignAction = (id: number, a: string) => this.req<Campaign>("POST", `/api/campaigns/${id}/${a}`);
  scheduleCampaign = (id: number, scheduledAt: number | null) => this.req<Campaign>("POST", `/api/campaigns/${id}/schedule`, { scheduledAt });
  campaign = (id: number) => this.req<Campaign>("GET", `/api/campaigns/${id}`);
  recipients = (id: number, o: { status?: string; q?: string; limit?: number; offset?: number } = {}) => {
    const p = new URLSearchParams();
    for (const [k, v] of Object.entries(o)) if (v !== undefined && v !== "") p.set(k, String(v));
    return this.req<RecipientPage>("GET", `/api/campaigns/${id}/recipients?${p}`);
  };
  lists = () => this.req<ContactList[]>("GET", "/api/lists");
  createList = (name: string) => this.req<{ id: number }>("POST", "/api/lists", { name });
  importContacts = (listId: number, consentSource: string, contacts: ImportContact[], defaultCountryCode = "") =>
    this.req<ImportResult>("POST", `/api/lists/${listId}/contacts`, { consentSource, contacts, defaultCountryCode });
  parseImport = (file: File) => this.upload<ParsedSheet>("/api/import/parse", file);
  uploadImage = (file: File) => this.upload<Attachment>("/api/attachments", file);
  // <img> can't send the bearer token, so image links carry a short-lived
  // workspace-bound token from /api/status.
  attachmentUrl = (id: number) =>
    `${cloud.API_URL}/api/attachments/${id}?${new URLSearchParams({ ws: cloud.currentWorkspace(), mt: this.mediaToken })}`;
  sendTest = (t: TestMessageInput) => this.req<{ to: string; text: string }>("POST", "/api/test-message", t);
  templates = () => this.req<Template[]>("GET", "/api/templates");
  createTemplate = (name: string, body: string) => this.req<{ id: number }>("POST", "/api/templates", { name, body });
  pauseAll = async () => void (await this.req("POST", "/api/queue/pause"));
  resumeAll = async () => void (await this.req("POST", "/api/queue/resume"));
  whatsapp = () => this.req<WhatsAppConnection>("GET", "/api/whatsapp");
  connectWhatsApp = () => this.req<WhatsAppConnection>("POST", "/api/whatsapp/connect");
  whatsappQR = () => this.req<WhatsAppQR>("GET", "/api/whatsapp/qr");
  logoutWhatsApp = () => this.req<WhatsAppConnection>("POST", "/api/whatsapp/logout");
  apiTokens = () => this.req<ApiToken[]>("GET", "/api/tokens");
  createApiToken = (t: { name: string; access: ApiToken["access"]; expiresAt?: number; allowedIps: string[] }) => this.req<{ token: ApiToken; secret: string }>("POST", "/api/tokens", t);
  revokeApiToken = (id: number) => this.req<ApiToken>("POST", `/api/tokens/${id}/revoke`);
  apiTokenUsage = (id: number) => this.req<ApiTokenUsage>("GET", `/api/tokens/${id}/usage`);
  setApiTokenIps = (id: number, allowedIps: string[]) => this.req<ApiToken>("POST", `/api/tokens/${id}/allowed-ips`, { allowedIps });
  optOuts = () => this.req<OptOuts>("GET", "/api/opt-outs");
  turnOnStopReplies = () => this.req<OptOuts>("POST", "/api/opt-outs/automatic");
  removeOptOut = async (phone: string) => void (await this.req("POST", "/api/opt-outs/remove", { phone }));
  apiMessages = (limit = 10) => this.req<ApiMessagePage>("GET", `/api/messages?limit=${limit}`);
}

export const backend: Backend = __WASYNC_TARGET__ === "cloud" ? new CloudBackend() : new LocalBackend();
