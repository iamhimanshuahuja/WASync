// Step-by-step "New campaign" flow: recipients -> message -> review & send.
// Everything is saved through the local API; nothing about the campaign lives
// in the browser once it is created.
import { useMemo, useRef, useState } from "react";
import { ArrowLeft, ArrowRight, Check, ClipboardList, FileSpreadsheet, ImagePlus, Rocket, Save, Send, Upload, X } from "lucide-react";
import { backend } from "@/lib/api";
import type { Attachment, ImportContact, ParsedSheet } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input, Label, Textarea } from "@/components/ui/input";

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
    const i = (rows[0] ?? []).findIndex((c) => (c.match(/\d/g)?.length ?? 0) >= 7);
    if (i >= 0) return i;
  }
  return NONE;
}

// Pasted numbers: separated by commas, semicolons, tabs or new lines.
// Spaces inside a number ("+91 98765 43210") are kept and cleaned up by the app.
export function splitNumbers(text: string) {
  return text.split(/[,;\t\r\n]+/).map((s) => s.trim()).filter((s) => /\d/.test(s));
}

// Same substitution as the Go worker (campaigns.Render), for the preview only.
export function renderPreview(body: string, name: string, attrs: Record<string, string> = {}) {
  return body.replace(/\{\{\s*([a-zA-Z0-9_.]+)\s*\}\}/g, (_, key: string) =>
    key === "name" ? name : key.startsWith("attr.") ? attrs[key.slice(5)] ?? "" : "");
}

const SPEEDS = [
  { id: "careful", label: "Careful", hint: "20–45 s apart, safest for new numbers", min: 20, max: 45 },
  { id: "normal", label: "Normal", hint: "8–20 s apart", min: 8, max: 20 },
  { id: "fast", label: "Fast", hint: "3–8 s apart, only for numbers with a long history", min: 3, max: 8 },
] as const;

function duration(n: number, minS: number, maxS: number) {
  const s = Math.round((n * (minS + maxS)) / 2);
  if (s < 90) return `about ${s} seconds`;
  if (s < 5400) return `about ${Math.round(s / 60)} minutes`;
  return `about ${(s / 3600).toFixed(1)} hours`;
}

const STEPS = ["Recipients", "Message", "Review & send"];
type Source = "file" | "paste";
type Note = { text: string; error?: boolean } | null;
const selectCls = "h-9 w-full rounded-md border border-border bg-card px-2 text-sm";

function Stepper({ step, onJump }: { step: number; onJump: (i: number) => void }) {
  return (
    <ol className="flex flex-wrap items-center gap-2 text-sm">
      {STEPS.map((s, i) => (
        <li key={s} className="flex items-center gap-2">
          <button type="button" disabled={i > step} onClick={() => onJump(i)} aria-current={i === step ? "step" : undefined}
            className={`flex items-center gap-2 rounded-full px-3 py-1 ${i === step ? "bg-primary text-primary-foreground" : i < step ? "bg-primary/15 text-primary" : "bg-muted text-muted-foreground"}`}>
            <span className="grid h-5 w-5 place-items-center rounded-full bg-card/30 text-xs">{i < step ? <Check className="h-3 w-3" /> : i + 1}</span>
            {s}
          </button>
          {i < STEPS.length - 1 && <span className="h-px w-6 bg-border" />}
        </li>
      ))}
    </ol>
  );
}

function Seg({ value, onChange }: { value: Source; onChange: (s: Source) => void }) {
  const item = (v: Source, label: string, Icon: typeof Upload) => (
    <button type="button" role="tab" aria-selected={value === v} onClick={() => onChange(v)}
      className={`flex items-center gap-1.5 rounded-md px-3 py-1.5 text-sm ${value === v ? "bg-card font-medium shadow-sm" : "text-muted-foreground"}`}>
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

// WhatsApp-like bubble so people see what recipients will get.
function Bubble({ text, image }: { text: string; image: Attachment | null }) {
  return (
    <div className="rounded-lg bg-[#efeae2] p-4 dark:bg-[#0b141a]">
      <div className="ml-auto w-fit max-w-[85%] overflow-hidden rounded-lg bg-[#d9fdd3] text-sm text-[#111b21] shadow-sm dark:bg-[#005c4b] dark:text-[#e9edef]">
        {image && <img src={backend.attachmentUrl(image.id)} alt="" className="max-h-56 w-full object-cover" />}
        {text.trim() ? <p className="whitespace-pre-wrap px-3 py-2">{text}</p> : !image && <p className="px-3 py-2 italic opacity-60">Empty message</p>}
      </div>
    </div>
  );
}

export function NewCampaign({ onCreated, onCancel }: { onCreated: (id: number, started: boolean) => void; onCancel: () => void }) {
  const [step, setStep] = useState(0);
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState<Note>(null);

  // step 1
  const [name, setName] = useState("");
  const [cc, setCc] = useState("91");
  const [consent, setConsent] = useState("");
  const [source, setSource] = useState<Source>("file");
  const [pasted, setPasted] = useState("");
  const [sheet, setSheet] = useState<ParsedSheet | null>(null);
  const [fileName, setFileName] = useState("");
  const [phoneCol, setPhoneCol] = useState(NONE);
  const [nameCol, setNameCol] = useState(NONE);
  const [skipCols, setSkipCols] = useState<Set<number>>(new Set());
  const fileRef = useRef<HTMLInputElement>(null);

  // step 2
  const [body, setBody] = useState("Hi {{name}}, ");
  const [image, setImage] = useState<Attachment | null>(null);
  const [speed, setSpeed] = useState<(typeof SPEEDS)[number]["id"]>("normal");
  const imgRef = useRef<HTMLInputElement>(null);
  const bodyRef = useRef<HTMLTextAreaElement>(null);

  // step 3
  const [testPhone, setTestPhone] = useState("");
  const [testNote, setTestNote] = useState<Note>(null);

  const attrCols = useMemo(
    () => (sheet ? sheet.headers.map((h, i) => ({ i, h, key: attrKey(h) })).filter((c) => c.i !== phoneCol && c.i !== nameCol) : []),
    [sheet, phoneCol, nameCol],
  );

  const contacts: ImportContact[] = useMemo(() => {
    if (source === "paste") return splitNumbers(pasted).map((phone) => ({ phone, name: "" }));
    if (!sheet || phoneCol === NONE) return [];
    return sheet.rows.filter((r) => (r[phoneCol] ?? "").trim()).map((r) => {
      const attributes: Record<string, string> = {};
      for (const c of attrCols) if (!skipCols.has(c.i) && (r[c.i] ?? "") !== "") attributes[c.key] = r[c.i];
      return { phone: r[phoneCol].trim(), name: nameCol === NONE ? "" : (r[nameCol] ?? "").trim(), attributes };
    });
  }, [source, pasted, sheet, phoneCol, nameCol, attrCols, skipCols]);

  const sample = contacts[0];
  const sampleName = sample?.name || "Customer";
  const variables = ["name", ...(source === "file" ? attrCols.filter((c) => !skipCols.has(c.i)).map((c) => "attr." + c.key) : [])];
  const sp = SPEEDS.find((s) => s.id === speed)!;

  function insertVar(v: string) {
    const el = bodyRef.current;
    const tag = `{{${v}}}`;
    if (!el) return setBody((b) => b + tag);
    // Insert at the cursor; if the box was never focused, add to the end.
    const focused = document.activeElement === el || el.selectionStart !== 0 || el.selectionEnd !== 0;
    const a = focused ? el.selectionStart : body.length;
    const b = focused ? el.selectionEnd : body.length;
    setBody(body.slice(0, a) + tag + body.slice(b));
    requestAnimationFrame(() => { el.focus(); el.setSelectionRange(a + tag.length, a + tag.length); });
  }

  // ---- validation per step ----
  const step1Error =
    !name.trim() ? "Give the campaign a name." :
    source === "file" && !sheet ? "Upload a CSV or Excel file, or switch to Paste numbers." :
    source === "file" && phoneCol === NONE ? "Choose which column has the phone numbers." :
    !contacts.length ? "Add at least one phone number." :
    !consent.trim() ? "Say how these contacts agreed to hear from you." : null;
  const step2Error = !body.trim() && !image ? "Write a message or add an image." : null;
  const errorFor = (s: number) => (s === 0 ? step1Error : s === 1 ? step2Error : null);

  function next() {
    const e = errorFor(step);
    if (e) return setNote({ text: e, error: true });
    setNote(null);
    setStep(step + 1);
  }

  async function chooseFile(f: File | undefined) {
    if (!f) return;
    setNote(null);
    setBusy(true);
    try {
      const s = await backend.parseImport(f);
      setSheet(s);
      setFileName(f.name);
      setPhoneCol(guessColumn(s.headers, s.rows, /phone|mobile|whats ?app|number|contact|cell|msisdn/i, true));
      setNameCol(guessColumn(s.headers, s.rows, /name/i));
      setSkipCols(new Set());
      if (!name.trim()) setName(f.name.replace(/\.[^.]+$/, "").replace(/[_-]+/g, " "));
    } catch (e) {
      setSheet(null);
      setNote({ text: (e as Error).message, error: true });
    } finally {
      setBusy(false);
      if (fileRef.current) fileRef.current.value = "";
    }
  }

  async function chooseImage(f: File | undefined) {
    if (!f) return;
    setNote(null);
    if (f.size > 5 << 20) return setNote({ text: "The image is larger than 5 MB.", error: true });
    setBusy(true);
    try {
      setImage(await backend.uploadImage(f));
    } catch (e) {
      setNote({ text: (e as Error).message, error: true });
    } finally {
      setBusy(false);
      if (imgRef.current) imgRef.current.value = "";
    }
  }

  async function sendTest() {
    setTestNote(null);
    if (!testPhone.trim()) return setTestNote({ text: "Enter the number to send the test to.", error: true });
    setBusy(true);
    try {
      const r = await backend.sendTest({
        phone: testPhone, defaultCountryCode: cc, body, name: sampleName, attributes: sample?.attributes ?? {}, attachmentId: image?.id,
      });
      setTestNote({ text: `Sent to ${r.to}. Check WhatsApp on that phone.` });
    } catch (e) {
      setTestNote({ text: (e as Error).message, error: true });
    } finally {
      setBusy(false);
    }
  }

  async function create(start: boolean) {
    setNote(null);
    setBusy(true);
    try {
      const list = await backend.createList(`${name} recipients`);
      let imported = 0;
      const errors: string[] = [];
      for (let i = 0; i < contacts.length; i += IMPORT_CHUNK) {
        setNote({ text: `Saving recipients… ${Math.min(i + IMPORT_CHUNK, contacts.length)} / ${contacts.length}` });
        const res = await backend.importContacts(list.id, consent, contacts.slice(i, i + IMPORT_CHUNK), cc);
        imported += res.imported;
        errors.push(...res.errors.map((e) => `row ${i + e.index + 1}: ${e.error}`));
      }
      if (!imported) throw new Error(`None of the numbers are valid. ${errors.slice(0, 3).join("; ")}`);
      const tpl = await backend.createTemplate(name, body);
      const c = await backend.createCampaign({
        name, listId: list.id, templateId: tpl.id, mode: "local", attachmentId: image?.id,
        minDelayMs: sp.min * 1000, maxDelayMs: sp.max * 1000,
      });
      if (start) await backend.campaignAction(c.id, "start");
      onCreated(c.id, start);
      if (errors.length) {
        setNote({ text: `${imported} recipients saved, ${errors.length} skipped: ${errors.slice(0, 3).join("; ")}${errors.length > 3 ? "; …" : ""}` });
      }
    } catch (e) {
      setNote({ text: (e as Error).message, error: true });
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card>
      <CardHeader className="gap-3">
        <div className="flex items-start justify-between gap-3">
          <div>
            <CardTitle>New campaign</CardTitle>
            <CardDescription>Only message people who agreed to hear from you. Opted-out numbers are skipped automatically.</CardDescription>
          </div>
          <Button size="sm" variant="ghost" onClick={onCancel} aria-label="Close"><X className="h-4 w-4" /></Button>
        </div>
        <Stepper step={step} onJump={(i) => { setNote(null); setStep(i); }} />
      </CardHeader>
      <CardContent className="grid gap-5">
        {step === 0 && (
          <>
            <div className="grid gap-1.5"><Label htmlFor="n">Campaign name</Label><Input id="n" placeholder="e.g. Diwali offer" value={name} onChange={(e) => setName(e.target.value)} /></div>
            <section className="grid gap-3">
              <div className="flex flex-wrap items-end justify-between gap-3">
                <div className="grid gap-1.5"><span className="text-sm font-medium">Who should get it?</span><Seg value={source} onChange={setSource} /></div>
                <div className="grid w-44 gap-1.5">
                  <Label htmlFor="cc">Default country code</Label>
                  <Input id="cc" inputMode="numeric" value={cc} onChange={(e) => setCc(e.target.value.replace(/[^\d]/g, ""))} />
                </div>
              </div>
              <p className="text-xs text-muted-foreground">Numbers without a country code get +{cc || "…"}. A leading 0 is dropped.</p>
              {source === "file" ? (
                <div className="grid gap-3">
                  <input ref={fileRef} type="file" hidden accept=".csv,.txt,.tsv,.xlsx,.xlsm" onChange={(e) => chooseFile(e.target.files?.[0])} aria-label="Contacts file" />
                  <button type="button" disabled={busy} onClick={() => fileRef.current?.click()}
                    onDragOver={(e) => e.preventDefault()} onDrop={(e) => { e.preventDefault(); chooseFile(e.dataTransfer.files?.[0]); }}
                    className="flex flex-col items-center gap-1 rounded-lg border-2 border-dashed border-border px-4 py-6 text-sm hover:bg-muted/50">
                    <Upload className="h-5 w-5 text-muted-foreground" />
                    {sheet
                      ? <><span className="font-medium">{fileName}</span><span className="text-muted-foreground">{sheet.total} rows · click or drop to replace</span></>
                      : <><span className="font-medium">Drop a CSV or Excel file here, or click to choose</span><span className="text-muted-foreground">.csv, .tsv, .txt or .xlsx. The first row can be column names.</span></>}
                  </button>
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
                          <span className="text-sm font-medium">Other details you can use in the message</span>
                          <div className="flex flex-wrap gap-x-4 gap-y-1.5">
                            {attrCols.map((c) => (
                              <label key={c.i} className="flex items-center gap-1.5 text-sm">
                                <input type="checkbox" checked={!skipCols.has(c.i)} onChange={(e) => {
                                  const s = new Set(skipCols);
                                  if (e.target.checked) s.delete(c.i); else s.add(c.i);
                                  setSkipCols(s);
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
                              <th key={i} className="px-2 py-1.5 font-medium">{h}{i === phoneCol ? " (phone)" : i === nameCol ? " (name)" : skipCols.has(i) ? " (not used)" : ""}</th>
                            ))}</tr>
                          </thead>
                          <tbody>
                            {sheet.rows.slice(0, 5).map((r, ri) => (
                              <tr key={ri} className="border-t border-border">{sheet.headers.map((_, i) => <td key={i} className="px-2 py-1">{r[i]}</td>)}</tr>
                            ))}
                          </tbody>
                        </table>
                      </div>
                    </>
                  )}
                </div>
              ) : (
                <div className="grid gap-1.5">
                  <Label htmlFor="pn">Phone numbers, separated by commas or new lines</Label>
                  <Textarea id="pn" className="font-mono" placeholder="+919876543210, 9876500000, 00447700900123" value={pasted} onChange={(e) => setPasted(e.target.value)} />
                </div>
              )}
              {contacts.length > 0 && <p className="text-sm font-medium text-primary">{contacts.length} recipients</p>}
            </section>
            <div className="grid gap-1.5">
              <Label htmlFor="s">How did these contacts agree to hear from you?</Label>
              <Input id="s" placeholder="e.g. signed up at the shop counter" value={consent} onChange={(e) => setConsent(e.target.value)} />
            </div>
          </>
        )}

        {step === 1 && (
          <div className="grid gap-5 lg:grid-cols-2">
            <div className="grid content-start gap-5">
              <div className="grid gap-1.5">
                <Label htmlFor="b">Message</Label>
                <Textarea id="b" ref={bodyRef} className="min-h-36" value={body} onChange={(e) => setBody(e.target.value)} />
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
                    <img src={backend.attachmentUrl(image.id)} alt="" className="h-16 w-16 rounded-md border border-border object-cover" />
                    <div className="min-w-0 flex-1 text-sm">
                      <div className="truncate font-medium">{image.fileName}</div>
                      <div className="text-muted-foreground">{Math.ceil(image.size / 1024)} KB · the message becomes the caption</div>
                    </div>
                    <Button size="sm" variant="ghost" onClick={() => setImage(null)}><X className="h-3 w-3" /> Remove</Button>
                  </div>
                ) : (
                  <div className="flex items-center gap-3">
                    <Button variant="outline" disabled={busy} onClick={() => imgRef.current?.click()}><ImagePlus className="h-4 w-4" /> Add image</Button>
                    <span className="text-xs text-muted-foreground">JPEG, PNG or WebP, up to 5 MB.</span>
                  </div>
                )}
              </div>
              <div className="grid gap-1.5">
                <span className="text-sm font-medium">Sending speed</span>
                <div className="grid gap-2 sm:grid-cols-3">
                  {SPEEDS.map((s) => (
                    <label key={s.id} className={`cursor-pointer rounded-md border p-2 text-sm ${speed === s.id ? "border-primary bg-primary/5" : "border-border"}`}>
                      <input type="radio" name="speed" className="sr-only" checked={speed === s.id} onChange={() => setSpeed(s.id)} />
                      <div className="font-medium">{s.label}</div>
                      <div className="text-xs text-muted-foreground">{s.hint}</div>
                    </label>
                  ))}
                </div>
              </div>
            </div>
            <div className="grid content-start gap-1.5">
              <span className="text-sm font-medium">Preview for {sample?.name || "the first recipient"}</span>
              <Bubble text={renderPreview(body, sampleName, sample?.attributes)} image={image} />
            </div>
          </div>
        )}

        {step === 2 && (
          <div className="grid gap-5 lg:grid-cols-2">
            <div className="grid content-start gap-4">
              <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
                <dt className="text-muted-foreground">Campaign</dt><dd className="font-medium">{name}</dd>
                <dt className="text-muted-foreground">Recipients</dt><dd>{contacts.length}{source === "file" ? ` from ${fileName}` : " pasted numbers"}</dd>
                <dt className="text-muted-foreground">Image</dt><dd>{image ? image.fileName : "None"}</dd>
                <dt className="text-muted-foreground">Speed</dt><dd>{sp.label} ({sp.min}–{sp.max} s apart)</dd>
                <dt className="text-muted-foreground">Takes</dt><dd>{duration(contacts.length, sp.min, sp.max)}, while this computer is on</dd>
              </dl>
              <div className="grid gap-1.5 rounded-md border border-border p-3">
                <Label htmlFor="tp">Send yourself a test first</Label>
                <div className="flex flex-wrap gap-2">
                  <Input id="tp" className="max-w-xs" placeholder="Your WhatsApp number" value={testPhone} onChange={(e) => setTestPhone(e.target.value)} />
                  <Button variant="outline" disabled={busy} onClick={sendTest}><Send className="h-4 w-4" /> Send test</Button>
                </div>
                <p className={`text-xs ${testNote?.error ? "text-destructive" : "text-muted-foreground"}`}>
                  {testNote?.text ?? `Uses ${sample?.name ? `${sample.name}'s` : "the first recipient's"} details. Counts towards your quota.`}
                </p>
              </div>
            </div>
            <div className="grid content-start gap-1.5">
              <span className="text-sm font-medium">What {sample?.name || "recipients"} will get</span>
              <Bubble text={renderPreview(body, sampleName, sample?.attributes)} image={image} />
            </div>
          </div>
        )}

        {note && <p className={`text-sm ${note.error ? "text-destructive" : "text-muted-foreground"}`}>{note.text}</p>}

        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border pt-4">
          {step > 0 ? <Button variant="ghost" disabled={busy} onClick={() => { setNote(null); setStep(step - 1); }}><ArrowLeft className="h-4 w-4" /> Back</Button> : <span />}
          {step < 2 ? (
            <Button disabled={busy} onClick={next}>Next: {STEPS[step + 1]} <ArrowRight className="h-4 w-4" /></Button>
          ) : (
            <div className="flex flex-wrap gap-2">
              <Button variant="outline" disabled={busy} onClick={() => create(false)}><Save className="h-4 w-4" /> Save as draft</Button>
              <Button disabled={busy} onClick={() => create(true)}><Rocket className="h-4 w-4" /> Start sending to {contacts.length}</Button>
            </div>
          )}
        </div>
      </CardContent>
    </Card>
  );
}
