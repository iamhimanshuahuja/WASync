import { call } from "./api";

export type Platform = "windows" | "macos-arm64" | "macos-amd64" | "linux";
export const PLATFORMS: { id: Platform; label: string }[] = [
  { id: "windows", label: "Windows" },
  { id: "macos-arm64", label: "macOS (Apple Silicon)" },
  { id: "macos-amd64", label: "macOS (Intel)" },
  { id: "linux", label: "Linux" },
];
export const platformLabel = (p: string) => PLATFORMS.find((x) => x.id === p)?.label ?? p;

export interface AppVersion {
  version: string; platform: Platform; channel: string; downloadUrl: string;
  fileName: string | null; sizeBytes: number | null; storagePath: string | null; notes: string | null; releasedAt: string;
}

export const listVersions = () => call<AppVersion[]>("list_versions");

// Newest stable build per platform (list_versions is newest first).
export function latestByPlatform(vs: AppVersion[]) {
  const out: Partial<Record<Platform, AppVersion>> = {};
  for (const v of vs) if (v.channel === "stable" && !out[v.platform]) out[v.platform] = v;
  return out;
}

export function fmtSize(n: number | null) {
  if (!n) return "";
  return n > 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MB` : `${Math.ceil(n / 1024)} KB`;
}

// Message an operator sends to a customer: download links, plus the license key when there is one.
export function inviteText(opts: { links: AppVersion[]; key?: string; workspace?: string; expiresAt?: string }) {
  const lines = [`Hi${opts.workspace ? ` ${opts.workspace} team` : ""}, here is WASync for sending your WhatsApp campaigns.`, ""];
  if (opts.links.length) {
    lines.push("1. Download and install:");
    for (const l of opts.links) lines.push(`   ${platformLabel(l.platform)} (v${l.version}): ${l.downloadUrl}`);
  } else {
    lines.push("1. Install WASync.");
  }
  lines.push("2. Open WASync. It opens in your browser and asks for a license key.");
  if (opts.key) {
    lines.push(`3. Enter this license key: ${opts.key}`);
    if (opts.expiresAt) lines.push(`   (use it before ${new Date(opts.expiresAt).toLocaleString()}; it activates one computer)`);
  } else {
    lines.push("3. Enter the license key we send you.");
  }
  return lines.join("\n");
}

export const whatsappShare = (text: string) => `https://wa.me/?text=${encodeURIComponent(text)}`;
export const emailShare = (subject: string, text: string) => `mailto:?subject=${encodeURIComponent(subject)}&body=${encodeURIComponent(text)}`;
