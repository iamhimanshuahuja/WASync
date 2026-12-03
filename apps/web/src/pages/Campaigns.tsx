import { useEffect, useState } from "react";
import { Play, Pause, X } from "lucide-react";
import { backend, ApiError } from "@/lib/api";
import type { Campaign, ContactList, Template } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input, Label, Textarea } from "@/components/ui/input";

export function CampaignTable({ campaigns, onChange }: { campaigns: Campaign[]; onChange: () => void }) {
  const [err, setErr] = useState<string | null>(null);
  const act = (id: number, a: "start" | "pause" | "resume" | "cancel") =>
    backend.campaignAction(id, a).then(onChange).catch((e: ApiError) => setErr(e.message));
  if (!campaigns.length) return <p className="text-sm text-muted-foreground">No campaigns yet.</p>;
  return (
    <div className="overflow-x-auto">
      {err && <p className="mb-2 text-sm text-destructive">{err}</p>}
      <table className="w-full text-sm">
        <thead className="text-left text-muted-foreground">
          <tr><th className="py-2">Name</th><th>Mode</th><th>Status</th><th>Sent</th><th>Waiting</th><th>Failed</th><th>Unknown</th><th /></tr>
        </thead>
        <tbody>
          {campaigns.map((c) => (
            <tr key={c.id} className="border-t border-border">
              <td className="py-2 font-medium">{c.name}</td>
              <td><Badge>{c.mode === "local" ? "This computer" : "Cloud"}</Badge></td>
              <td><Badge tone={c.status === "running" ? "success" : c.status === "paused" ? "warning" : "default"}>{c.status}</Badge></td>
              <td>{c.counts.sent}</td><td>{c.counts.pending}</td><td>{c.counts.failed}</td>
              <td title="Delivery outcome unknown (e.g. app closed mid-send). Not resent automatically.">{c.counts.unknown}</td>
              <td className="flex justify-end gap-1 py-1">
                {c.status === "draft" && <Button size="sm" onClick={() => act(c.id, "start")}><Play className="h-3 w-3" /> Start</Button>}
                {c.status === "running" && <Button size="sm" variant="outline" onClick={() => act(c.id, "pause")}><Pause className="h-3 w-3" /> Pause</Button>}
                {c.status === "paused" && <Button size="sm" onClick={() => act(c.id, "resume")}><Play className="h-3 w-3" /> Resume</Button>}
                {["draft", "running", "paused"].includes(c.status) && (
                  <Button size="sm" variant="ghost" onClick={() => act(c.id, "cancel")} aria-label="Cancel"><X className="h-3 w-3" /></Button>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

// Accepts "phone,name" per line, phone in E.164 (+919876543210).
function parseContacts(text: string) {
  return text.split(/\r?\n/).map((l) => l.trim()).filter(Boolean).map((l) => {
    const [phone, ...rest] = l.split(",");
    return { phone: phone.trim(), name: rest.join(",").trim() };
  });
}

export function CampaignsPage() {
  const [campaigns, setCampaigns] = useState<Campaign[]>([]);
  const [lists, setLists] = useState<ContactList[]>([]);
  const [templates, setTemplates] = useState<Template[]>([]);
  const [msg, setMsg] = useState<string | null>(null);
  const [form, setForm] = useState({ name: "", body: "Hi {{name}}, ", contacts: "", consent: "", minDelay: 8, maxDelay: 20 });

  const reload = () => {
    backend.campaigns().then(setCampaigns).catch(() => {});
    backend.lists().then(setLists).catch(() => {});
    backend.templates().then(setTemplates).catch(() => {});
  };
  useEffect(reload, []);

  async function create() {
    setMsg(null);
    try {
      const contacts = parseContacts(form.contacts);
      if (!form.name || !contacts.length || !form.consent) throw new Error("Name, contacts and consent source are required.");
      const list = await backend.createList(`${form.name} recipients`);
      const res = await backend.importContacts(list.id, form.consent, contacts);
      const tpl = await backend.createTemplate(form.name, form.body);
      await backend.createCampaign({ name: form.name, listId: list.id, templateId: tpl.id, mode: "local", minDelayMs: form.minDelay * 1000, maxDelayMs: form.maxDelay * 1000 });
      setMsg(`Draft created with ${res.imported} contacts${res.errors.length ? `, ${res.errors.length} rows rejected (check phone format)` : ""}. Press Start when ready.`);
      setForm({ ...form, name: "", contacts: "" });
      reload();
    } catch (e) {
      setMsg((e as Error).message);
    }
  }

  return (
    <div className="flex flex-col gap-6">
      <h1 className="text-2xl font-semibold">Campaigns</h1>
      <Card>
        <CardHeader><CardTitle>All campaigns</CardTitle><CardDescription>{lists.length} lists · {templates.length} templates</CardDescription></CardHeader>
        <CardContent><CampaignTable campaigns={campaigns} onChange={reload} /></CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>New campaign</CardTitle>
          <CardDescription>Only message people who agreed to hear from you. Opted-out and suppressed numbers are skipped automatically.</CardDescription>
        </CardHeader>
        <CardContent className="grid gap-4">
          <div className="grid gap-1.5"><Label htmlFor="n">Name</Label><Input id="n" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} /></div>
          <div className="grid gap-1.5">
            <Label htmlFor="b">Message</Label>
            <Textarea id="b" value={form.body} onChange={(e) => setForm({ ...form, body: e.target.value })} />
            <p className="text-xs text-muted-foreground">Variables: {"{{name}}"}, {"{{attr.key}}"}</p>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="c">Recipients (one per line: +919876543210, Name)</Label>
            <Textarea id="c" className="font-mono" value={form.contacts} onChange={(e) => setForm({ ...form, contacts: e.target.value })} />
          </div>
          <div className="grid gap-1.5"><Label htmlFor="s">How did these contacts opt in?</Label><Input id="s" placeholder="e.g. website signup form" value={form.consent} onChange={(e) => setForm({ ...form, consent: e.target.value })} /></div>
          <div className="grid grid-cols-2 gap-4">
            <div className="grid gap-1.5"><Label>Min delay (s)</Label><Input type="number" min={0} value={form.minDelay} onChange={(e) => setForm({ ...form, minDelay: +e.target.value })} /></div>
            <div className="grid gap-1.5"><Label>Max delay (s)</Label><Input type="number" min={0} value={form.maxDelay} onChange={(e) => setForm({ ...form, maxDelay: +e.target.value })} /></div>
          </div>
          {msg && <p className="text-sm">{msg}</p>}
          <div><Button onClick={create}>Create draft</Button></div>
        </CardContent>
      </Card>
    </div>
  );
}
