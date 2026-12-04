import { useRef, useState } from "react";
import { Copy, Download, Mail, MessageCircle, Trash2, Upload } from "lucide-react";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@wasync/ui/card";
import { Input, Label, Textarea } from "@wasync/ui/input";
import { Button } from "@wasync/ui/button";
import { Badge } from "@wasync/ui/badge";
import { call } from "@/lib/api";
import { supabase } from "@/lib/supabase";
import { fmtDate } from "@/lib/format";
import { ErrorText, Notice, PageHeader, Select, Table, Td, Th, useAction, useLoad } from "@/components/kit";
import { type AppVersion, type Platform, PLATFORMS, emailShare, fmtSize, inviteText, latestByPlatform, listVersions, platformLabel, whatsappShare } from "@/lib/share";

function CopyButton({ text, label = "Copy link" }: { text: string; label?: string }) {
  const [done, setDone] = useState(false);
  return (
    <Button size="sm" variant="outline" onClick={() => { navigator.clipboard.writeText(text); setDone(true); setTimeout(() => setDone(false), 1500); }}>
      <Copy className="h-3 w-3" /> {done ? "Copied" : label}
    </Button>
  );
}

function ShareCard({ latest }: { latest: Partial<Record<Platform, AppVersion>> }) {
  const builds = PLATFORMS.map((p) => latest[p.id]).filter(Boolean) as AppVersion[];
  const message = inviteText({ links: builds });
  return (
    <Card>
      <CardHeader>
        <CardTitle>Share WASync</CardTitle>
        <CardDescription>The newest stable build for each platform. Send the link, then generate a license key on the customer's workspace page.</CardDescription>
      </CardHeader>
      <CardContent className="grid gap-4">
        {!builds.length && <p className="text-sm text-muted-foreground">No builds published yet. Publish one below.</p>}
        {builds.map((b) => (
          <div key={b.platform} className="flex flex-wrap items-center gap-3 rounded-md border border-border p-3">
            <div className="min-w-0 flex-1">
              <div className="font-medium">{platformLabel(b.platform)} <span className="text-muted-foreground">v{b.version}</span></div>
              <a href={b.downloadUrl} className="block truncate text-xs text-primary underline" target="_blank" rel="noreferrer">{b.downloadUrl}</a>
              <div className="text-xs text-muted-foreground">{[b.fileName, fmtSize(b.sizeBytes), fmtDate(b.releasedAt)].filter(Boolean).join(" · ")}</div>
            </div>
            <div className="flex flex-wrap gap-2">
              <CopyButton text={b.downloadUrl} />
              <a href={whatsappShare(`Download WASync for ${platformLabel(b.platform)}: ${b.downloadUrl}`)} target="_blank" rel="noreferrer">
                <Button size="sm" variant="outline"><MessageCircle className="h-3 w-3" /> WhatsApp</Button>
              </a>
              <a href={b.downloadUrl}><Button size="sm" variant="ghost"><Download className="h-3 w-3" /> Download</Button></a>
            </div>
          </div>
        ))}
        {builds.length > 0 && (
          <div className="grid gap-1.5">
            <Label htmlFor="invite">Message to send with the link</Label>
            <Textarea id="invite" readOnly value={message} className="min-h-32 font-mono text-xs" />
            <div className="flex flex-wrap gap-2">
              <CopyButton text={message} label="Copy message" />
              <a href={whatsappShare(message)} target="_blank" rel="noreferrer"><Button size="sm" variant="outline"><MessageCircle className="h-3 w-3" /> Share on WhatsApp</Button></a>
              <a href={emailShare("Your WASync download", message)}><Button size="sm" variant="outline"><Mail className="h-3 w-3" /> Email</Button></a>
            </div>
          </div>
        )}
      </CardContent>
    </Card>
  );
}

export function DownloadsPage() {
  const { data, error, reload } = useLoad(listVersions);
  const { msg, busy, run } = useAction(reload);
  const [f, setF] = useState({ platform: "windows" as Platform, version: "", channel: "stable", url: "", notes: "" });
  const [file, setFile] = useState<File | null>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const [uploading, setUploading] = useState(false);

  async function publish(e: React.FormEvent) {
    e.preventDefault();
    const ok = await run(async () => {
      if (!file && !f.url.trim()) throw new Error("Choose the installer file or paste a download link.");
      let storagePath = "";
      if (file) {
        setUploading(true);
        try {
          storagePath = `${f.platform}/${f.version.trim()}/${file.name.replace(/[^\w.\-]+/g, "_")}`;
          const { error } = await supabase.storage.from("downloads").upload(storagePath, file, { upsert: true, contentType: file.type || "application/octet-stream" });
          if (error) throw new Error(`Upload failed: ${error.message}`);
        } finally {
          setUploading(false);
        }
      }
      await call("save_version", {
        version: f.version.trim(), platform: f.platform, channel: f.channel, notes: f.notes,
        storagePath, downloadUrl: storagePath ? supabase.storage.from("downloads").getPublicUrl(storagePath).data.publicUrl : f.url.trim(), fileName: file?.name ?? "", sizeBytes: file?.size ?? null,
      });
    }, `Published ${platformLabel(f.platform)} v${f.version}.`);
    if (ok) {
      setF({ ...f, version: "", url: "", notes: "" });
      setFile(null);
      if (fileRef.current) fileRef.current.value = "";
    }
  }

  return (
    <div className="flex flex-col gap-6">
      <PageHeader title="Downloads" desc="Publish WASync builds and share download links with customers and team members." />
      <ShareCard latest={latestByPlatform(data ?? [])} />
      <Card>
        <CardHeader>
          <CardTitle>Publish a build</CardTitle>
          <CardDescription>Upload the installer (stored in Supabase Storage, public link) or paste a link hosted elsewhere, such as a GitHub release.</CardDescription>
        </CardHeader>
        <CardContent>
          <form className="grid gap-3" onSubmit={publish}>
            <div className="grid gap-3 sm:grid-cols-3">
              <div className="grid gap-1.5">
                <Label htmlFor="d-p">Platform</Label>
                <Select id="d-p" value={f.platform} onChange={(e) => setF({ ...f, platform: e.target.value as Platform })}>
                  {PLATFORMS.map((p) => <option key={p.id} value={p.id}>{p.label}</option>)}
                </Select>
              </div>
              <div className="grid gap-1.5"><Label htmlFor="d-v">Version</Label><Input id="d-v" placeholder="0.1.0" value={f.version} onChange={(e) => setF({ ...f, version: e.target.value })} required /></div>
              <div className="grid gap-1.5">
                <Label htmlFor="d-c">Channel</Label>
                <Select id="d-c" value={f.channel} onChange={(e) => setF({ ...f, channel: e.target.value })}>
                  <option value="stable">Stable</option><option value="beta">Beta</option>
                </Select>
              </div>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="grid gap-1.5">
                <span className="text-sm font-medium">Installer file</span>
                <input ref={fileRef} type="file" hidden accept=".exe,.zip,.dmg,.pkg,.msi,.AppImage,.tar.gz" onChange={(e) => setFile(e.target.files?.[0] ?? null)} aria-label="Installer file" />
                <Button type="button" variant="outline" onClick={() => fileRef.current?.click()}>
                  <Upload className="h-4 w-4" /> {file ? `${file.name} (${fmtSize(file.size)})` : "Choose file (.exe, .zip, .dmg)"}
                </Button>
              </div>
              <div className="grid gap-1.5"><Label htmlFor="d-u">…or download link</Label><Input id="d-u" placeholder="https://github.com/…/WASync-Setup.exe" value={f.url} disabled={!!file} onChange={(e) => setF({ ...f, url: e.target.value })} /></div>
            </div>
            <div className="grid gap-1.5"><Label htmlFor="d-n">Notes (optional)</Label><Input id="d-n" placeholder="What changed" value={f.notes} onChange={(e) => setF({ ...f, notes: e.target.value })} /></div>
            <div><Button type="submit" disabled={busy}>{uploading ? "Uploading…" : "Publish"}</Button></div>
          </form>
        </CardContent>
      </Card>
      <Notice msg={msg} />
      <ErrorText error={error} />
      <Card>
        <CardHeader><CardTitle>All builds</CardTitle></CardHeader>
        <CardContent>
          <Table>
            <thead><tr><Th>Platform</Th><Th>Version</Th><Th>File</Th><Th>Published</Th><Th /></tr></thead>
            <tbody>
              {(data ?? []).map((v) => (
                <tr key={`${v.version}-${v.platform}`}>
                  <Td>{platformLabel(v.platform)}</Td>
                  <Td>v{v.version} {v.channel !== "stable" && <Badge tone="warning">{v.channel}</Badge>}</Td>
                  <Td className="max-w-64 truncate text-xs"><a className="text-primary underline" href={v.downloadUrl} target="_blank" rel="noreferrer">{v.fileName ?? v.downloadUrl}</a> {fmtSize(v.sizeBytes)}</Td>
                  <Td>{fmtDate(v.releasedAt)}</Td>
                  <Td className="text-right">
                    <div className="flex justify-end gap-1">
                      <CopyButton text={v.downloadUrl} />
                      <Button size="sm" variant="ghost" aria-label="Delete build" onClick={() => confirm(`Delete ${platformLabel(v.platform)} v${v.version}?${v.storagePath ? " The uploaded file is removed too." : ""}`) && run(() => call("delete_version", { version: v.version, platform: v.platform }), "Deleted.")}><Trash2 className="h-3 w-3" /></Button>
                    </div>
                  </Td>
                </tr>
              ))}
              {data && !data.length && <tr><Td colSpan={5} className="text-muted-foreground">No builds yet.</Td></tr>}
            </tbody>
          </Table>
        </CardContent>
      </Card>
    </div>
  );
}
