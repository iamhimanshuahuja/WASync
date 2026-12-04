import { useEffect, useMemo, useRef, useState } from "react";
import { Play, Pause, X, Upload, ImagePlus, Send, FileSpreadsheet, ClipboardList } from "lucide-react";
import { backend, ApiError } from "@/lib/api";
import type { Attachment, Campaign, ContactList, ImportContact, ParsedSheet, Template } from "@/lib/types";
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
              <td className="py-2 font-medium">{c.name}{c.attachmentId ? <span title="Sends an image" className="ml-1 text-muted-foreground">🖼</span> : null}</td>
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

const IMPORT_CHUNK = 2000;
const NONE = -1;

// Spreadsheet header -> attribute key used as {{attr.key}}.
export function attrKey(header: string) {
  return header.trim().toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^_+|_+$/g, "") || "col";
}

function guessColumn(headers: string[], rows: string[][], words: RegExp, digits = false) {
  const byName = headers.findIndex((h) => words.test(h));
  if (byName >= 0) return byName;
  if (digits) {
    const row = rows[0] ?? [];
    const i = row.findIndex((c) => (c.match(/\d/g)?.length ?? 0) >= 7);
    if (i >= 0) return i;
  }
  return NONE;
}

// Pasted numbers: separated by commas, semicolons, tabs or new lines.
// Spaces inside a number ("+91 98765 43210") are kept and cleaned up by the app.
export function splitNumbers(text: string) {
  return text.split(/[,;\t\r\n]+/).map((s) => s.trim()).filter((s) => /\d/.test(s));
}

type Source = "file" | "paste";

function Seg({ value, onChange }: { value: Source; onChange: (s: Source) => void }) {
  const item = (v: Source, label: string, Icon: typeof Upload) => (
    <button type="button" role="tab" aria-selected={value === v} onClick={() => onChange(v)}
      className={`flex items-center gap-1.5 rounded-md px-3 py-1.5 text-sm ${value === v ? "bg-card shadow-sm font-medium" : "text-muted-foreground"}`}>
      <Icon className="h-4 w-4" /> {label}
    </button>
  );
  return (
    <div role="tablist" className="inline-flex w-fit gap-1 rounded-lg bg-muted p-1">
      {item("file", "CSV / Excel file", FileSpreadsheet)}
      {item("paste", "Paste numbers", ClipboardList)}
    </div>
  );
}

const selectCls = "h-9 w-full rounded-md border border-border bg-card px-2 text-sm";

export function CampaignsPage() {
  const [campaigns, setCampaigns] = useState<Campaign[]>([]);
  const [lists, setLists] = useState<ContactList[]>([]);
  const [templates, setTemplates] = useState<Template[]>([]);
  const [msg, setMsg] = useState<{ text: string; error?: boolean } | null>(null);
  const [busy, setBusy] = useState(false);
  const [form, setForm] = useState({ name: "", body: "Hi {{name}}, ", consent: "", minDelay: 8, maxDelay: 20, cc: "91" });

  // recipients
  const [source, setSource] = useState<Source>("file");
  const [pasted, setPasted] = useState("");
  const [sheet, setSheet] = useState<ParsedSheet | null>(null);
  const [fileName, setFileName] = useState("");
  const [phoneCol, setPhoneCol] = useState(NONE);
  const [nameCol, setNameCol] = useState(NONE);
  const [skipCols, setSkipCols] = useState<Set<number>>(new Set());
  const fileRef = useRef<HTMLInputElement>(null);

  // image + test
  const [image, setImage] = useState<Attachment | null>(null);
  const [preview, setPreview] = useState("");
  const imgRef = useRef<HTMLInputElement>(null);
  const [testPhone, setTestPhone] = useState("");
  const [testMsg, setTestMsg] = useState<{ text: string; error?: boolean } | null>(null);

  const reload = () => {
    backend.campaigns().then(setCampaigns).catch(() => {});
    backend.lists().then(setLists).catch(() => {});
    backend.templates().then(setTemplates).catch(() => {});
  };
  useEffect(reload, []);
  useEffect(() => () => { if (preview) URL.revokeObjectURL(preview); }, [preview]);

  async function chooseFile(f: File | undefined) {
    if (!f) return;
    setMsg(null);
    setBusy(true);
    try {
      const s = await backend.parseImport(f);
      setSheet(s);
      setFileName(f.name);
      setPhoneCol(guessColumn(s.headers, s.rows, /phone|mobile|whats ?app|number|contact|cell|msisdn/i, true));
      setNameCol(guessColumn(s.headers, s.rows, /name/i));
      setSkipCols(new Set());
    } catch (e) {
      setSheet(null);
      setMsg({ text: (e as Error).message, error: true });
    } finally {
      setBusy(false);
      if (fileRef.current) fileRef.current.value = "";
    }
  }

  const attrCols = useMemo(
    () => (sheet ? sheet.headers.map((h, i) => ({ i, h, key: attrKey(h) })).filter((c) => c.i !== phoneCol && c.i !== nameCol) : []),
    [sheet, phoneCol, nameCol],
  );

  const contacts: ImportContact[] = useMemo(() => {
    if (source === "paste") return splitNumbers(pasted).map((phone) => ({ phone, name: "" }));
    if (!sheet || phoneCol === NONE) return [];
    return sheet.rows
      .filter((r) => (r[phoneCol] ?? "").trim())
      .map((r) => {
        const attributes: Record<string, string> = {};
        for (const c of attrCols) if (!skipCols.has(c.i) && (r[c.i] ?? "") !== "") attributes[c.key] = r[c.i];
        return { phone: r[phoneCol].trim(), name: nameCol === NONE ? "" : (r[nameCol] ?? "").trim(), attributes };
      });
  }, [source, pasted, sheet, phoneCol, nameCol, attrCols, skipCols]);

  const variables = ["name", ...(source === "file" ? attrCols.filter((c) => !skipCols.has(c.i)).map((c) => "attr." + c.key) : [])];
  const insertVar = (v: string) => setForm((f) => ({ ...f, body: f.body + `{{${v}}}` }));

  async function chooseImage(f: File | undefined) {
    if (!f) return;
    setMsg(null);
    if (f.size > 5 << 20) {
      setMsg({ text: "The image is larger than 5 MB.", error: true });
      return;
    }
    setBusy(true);
    try {
      const a = await backend.uploadImage(f);
      setImage(a);
      setPreview(URL.createObjectURL(f));
    } catch (e) {
      setMsg({ text: (e as Error).message, error: true });
    } finally {
      setBusy(false);
      if (imgRef.current) imgRef.current.value = "";
    }
  }
  const removeImage = () => { setImage(null); setPreview(""); };

  async function sendTest() {
    setTestMsg(null);
    const sample = contacts[0];
    try {
      if (!testPhone.trim()) throw new Error("Enter the number to send the test to.");
      if (!form.body.trim() && !image) throw new Error("Write a message or add an image first.");
      setBusy(true);
      const r = await backend.sendTest({
        phone: testPhone, defaultCountryCode: form.cc, body: form.body,
        name: sample?.name ?? "", attributes: sample?.attributes ?? {}, attachmentId: image?.id,
      });
      setTestMsg({ text: `Test sent to ${r.to}${sample ? " using the first contact's details" : ""}.` });
    } catch (e) {
      setTestMsg({ text: (e as Error).message, error: true });
    } finally {
      setBusy(false);
    }
  }

  async function create() {
    setMsg(null);
    try {
      if (!form.name.trim()) throw new Error("Give the campaign a name.");
      if (source === "file" && sheet && phoneCol === NONE) throw new Error("Choose which column has the phone numbers.");
      if (!contacts.length) throw new Error("Add recipients: upload a CSV/Excel file or paste numbers.");
      if (!form.consent.trim()) throw new Error("Say how these contacts opted in.");
      if (!form.body.trim() && !image) throw new Error("Write a message or add an image.");
      setBusy(true);
      const list = await backend.createList(`${form.name} recipients`);
      let imported = 0;
      const errors: string[] = [];
      for (let i = 0; i < contacts.length; i += IMPORT_CHUNK) {
        const res = await backend.importContacts(list.id, form.consent, contacts.slice(i, i + IMPORT_CHUNK), form.cc);
        imported += res.imported;
        errors.push(...res.errors.map((e) => `row ${i + e.index + 1}: ${e.error}`));
        setMsg({ text: `Importing… ${Math.min(i + IMPORT_CHUNK, contacts.length)} / ${contacts.length}` });
      }
      if (!imported) throw new Error(`No valid numbers. ${errors.slice(0, 3).join("; ")}`);
      const tpl = await backend.createTemplate(form.name, form.body);
      await backend.createCampaign({
        name: form.name, listId: list.id, templateId: tpl.id, mode: "local", attachmentId: image?.id,
        minDelayMs: form.minDelay * 1000, maxDelayMs: form.maxDelay * 1000,
      });
      setMsg({
        text: `Draft created with ${imported} contacts${errors.length ? `. ${errors.length} ${errors.length === 1 ? "row" : "rows"} skipped (${errors.slice(0, 3).join("; ")}${errors.length > 3 ? "; …" : ""})` : ""}. Press Start when ready.`,
      });
      setForm({ ...form, name: "" });
      setSheet(null); setFileName(""); setPasted(""); removeImage();
      reload();
    } catch (e) {
      setMsg({ text: (e as Error).message, error: true });
    } finally {
      setBusy(false);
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
        <CardContent className="grid gap-5">
          <div className="grid gap-1.5"><Label htmlFor="n">Name</Label><Input id="n" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} /></div>

          <section className="grid gap-3">
            <div className="flex flex-wrap items-end justify-between gap-3">
              <div className="grid gap-1.5">
                <span className="text-sm font-medium">Recipients</span>
                <Seg value={source} onChange={setSource} />
              </div>
              <div className="grid w-40 gap-1.5">
                <Label htmlFor="cc">Default country code</Label>
                <Input id="cc" inputMode="numeric" placeholder="91" value={form.cc} onChange={(e) => setForm({ ...form, cc: e.target.value.replace(/[^\d]/g, "") })} />
              </div>
            </div>
            <p className="text-xs text-muted-foreground">Numbers without a country code get +{form.cc || "…"}. A leading 0 is dropped.</p>

            {source === "file" ? (
              <div className="grid gap-3">
                <input ref={fileRef} type="file" hidden accept=".csv,.txt,.tsv,.xlsx,.xlsm,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
                  onChange={(e) => chooseFile(e.target.files?.[0])} aria-label="Contacts file" />
                <div className="flex flex-wrap items-center gap-3">
                  <Button variant="outline" disabled={busy} onClick={() => fileRef.current?.click()}><Upload className="h-4 w-4" /> {sheet ? "Choose another file" : "Upload CSV or Excel"}</Button>
                  <span className="text-sm text-muted-foreground">
                    {sheet ? `${fileName}: ${sheet.total} rows, ${sheet.headers.length} columns` : "CSV, TSV, TXT or Excel (.xlsx). First row can be column names."}
                  </span>
                </div>
                {sheet && (
                  <>
                    <div className="grid gap-3 sm:grid-cols-2">
                      <div className="grid gap-1.5">
                        <Label htmlFor="pc">Phone number column</Label>
                        <select id="pc" className={selectCls} value={phoneCol} onChange={(e) => setPhoneCol(+e.target.value)}>
                          <option value={NONE}>Choose…</option>
                          {sheet.headers.map((h, i) => <option key={i} value={i}>{h}</option>)}
                        </select>
                      </div>
                      <div className="grid gap-1.5">
                        <Label htmlFor="nc">Name column</Label>
                        <select id="nc" className={selectCls} value={nameCol} onChange={(e) => setNameCol(+e.target.value)}>
                          <option value={NONE}>None</option>
                          {sheet.headers.map((h, i) => <option key={i} value={i}>{h}</option>)}
                        </select>
                      </div>
                    </div>
                    {attrCols.length > 0 && (
                      <div className="grid gap-1.5">
                        <span className="text-sm font-medium">Other details to keep (usable in the message)</span>
                        <div className="flex flex-wrap gap-x-4 gap-y-1.5">
                          {attrCols.map((c) => (
                            <label key={c.i} className="flex items-center gap-1.5 text-sm">
                              <input type="checkbox" checked={!skipCols.has(c.i)} onChange={(e) => {
                                const n = new Set(skipCols);
                                if (e.target.checked) n.delete(c.i); else n.add(c.i);
                                setSkipCols(n);
                              }} />
                              {c.h} <code className="text-xs text-muted-foreground">{`{{attr.${c.key}}}`}</code>
                            </label>
                          ))}
                        </div>
                      </div>
                    )}
                    <div className="overflow-x-auto rounded-md border border-border">
                      <table className="w-full text-xs">
                        <thead className="bg-muted text-left">
                          <tr>{sheet.headers.map((h, i) => (
                            <th key={i} className="px-2 py-1.5 font-medium">{h}{i === phoneCol ? " (phone)" : i === nameCol ? " (name)" : skipCols.has(i) ? " (skipped)" : ""}</th>
                          ))}</tr>
                        </thead>
                        <tbody>
                          {sheet.rows.slice(0, 5).map((r, ri) => (
                            <tr key={ri} className="border-t border-border">{sheet.headers.map((_, i) => <td key={i} className="px-2 py-1">{r[i]}</td>)}</tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                    <p className="text-xs text-muted-foreground">Preview of the first {Math.min(5, sheet.rows.length)} rows. {contacts.length} rows have a phone number.</p>
                  </>
                )}
              </div>
            ) : (
              <div className="grid gap-1.5">
                <Label htmlFor="pn">Phone numbers, separated by commas or new lines</Label>
                <Textarea id="pn" className="font-mono" placeholder="+919876543210, 9876500000, 00447700900123" value={pasted} onChange={(e) => setPasted(e.target.value)} />
                <p className="text-xs text-muted-foreground">{contacts.length} numbers</p>
              </div>
            )}
          </section>

          <div className="grid gap-1.5">
            <Label htmlFor="b">Message</Label>
            <Textarea id="b" value={form.body} onChange={(e) => setForm({ ...form, body: e.target.value })} />
            <div className="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
              Insert:
              {variables.map((v) => (
                <button key={v} type="button" onClick={() => insertVar(v)} className="rounded border border-border px-1.5 py-0.5 font-mono hover:bg-muted">{`{{${v}}}`}</button>
              ))}
            </div>
          </div>

          <div className="grid gap-1.5">
            <span className="text-sm font-medium">Image (optional)</span>
            <input ref={imgRef} type="file" hidden accept="image/jpeg,image/png,image/webp" onChange={(e) => chooseImage(e.target.files?.[0])} aria-label="Image file" />
            {image ? (
              <div className="flex items-center gap-3">
                <img src={preview || backend.attachmentUrl(image.id)} alt="" className="h-20 w-20 rounded-md border border-border object-cover" />
                <div className="text-sm">
                  <div className="font-medium">{image.fileName}</div>
                  <div className="text-muted-foreground">{Math.ceil(image.size / 1024)} KB · the message is sent as the caption</div>
                </div>
                <Button size="sm" variant="ghost" onClick={removeImage}><X className="h-3 w-3" /> Remove</Button>
              </div>
            ) : (
              <div className="flex items-center gap-3">
                <Button variant="outline" disabled={busy} onClick={() => imgRef.current?.click()}><ImagePlus className="h-4 w-4" /> Add image</Button>
                <span className="text-xs text-muted-foreground">JPEG, PNG or WebP, up to 5 MB.</span>
              </div>
            )}
          </div>

          <div className="grid gap-1.5 rounded-md border border-border p-3">
            <Label htmlFor="tp">Send a test message</Label>
            <div className="flex flex-wrap gap-2">
              <Input id="tp" className="max-w-xs" placeholder="Your WhatsApp number" value={testPhone} onChange={(e) => setTestPhone(e.target.value)} />
              <Button variant="outline" disabled={busy} onClick={sendTest}><Send className="h-4 w-4" /> Send test</Button>
            </div>
            <p className={`text-xs ${testMsg?.error ? "text-destructive" : "text-muted-foreground"}`}>
              {testMsg?.text ?? "Sends this message (and image) to one number now. Variables are filled from the first recipient. Counts towards your quota."}
            </p>
          </div>

          <div className="grid gap-1.5"><Label htmlFor="s">How did these contacts opt in?</Label><Input id="s" placeholder="e.g. website signup form" value={form.consent} onChange={(e) => setForm({ ...form, consent: e.target.value })} /></div>
          <div className="grid grid-cols-2 gap-4">
            <div className="grid gap-1.5"><Label htmlFor="mn">Min delay (s)</Label><Input id="mn" type="number" min={0} value={form.minDelay} onChange={(e) => setForm({ ...form, minDelay: +e.target.value })} /></div>
            <div className="grid gap-1.5"><Label htmlFor="mx">Max delay (s)</Label><Input id="mx" type="number" min={0} value={form.maxDelay} onChange={(e) => setForm({ ...form, maxDelay: +e.target.value })} /></div>
          </div>
          {msg && <p className={`text-sm ${msg.error ? "text-destructive" : ""}`}>{msg.text}</p>}
          <div><Button disabled={busy} onClick={create}>Create draft{contacts.length ? ` (${contacts.length})` : ""}</Button></div>
        </CardContent>
      </Card>
    </div>
  );
}
