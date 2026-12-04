import { useState } from "react";
import { Card, CardContent, CardHeader, CardTitle, CardDescription } from "@wasync/ui/card";
import { Input, Label } from "@wasync/ui/input";
import { Button } from "@wasync/ui/button";
import { call, type Plan } from "@/lib/api";
import { fmtNum } from "@/lib/format";
import { ErrorText, Notice, PageHeader, Select, Table, Td, Th, useAction, useLoad } from "@/components/kit";
import { Badge } from "@wasync/ui/badge";

const empty = { id: "", name: "", monthlyQuota: "", maxDevices: "1", access: "desktop" };

const accessLabel = (web?: boolean) => (web ? "Desktop + Web app" : "Desktop only");

export function PlansPage() {
  const { data, error, reload } = useLoad(() => call<Plan[]>("list_plans"));
  const { msg, busy, run } = useAction(reload);
  const [f, setF] = useState(empty);
  const [editing, setEditing] = useState(false);

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    if (await run(() => call("save_plan", { id: f.id, name: f.name, monthlyQuota: Number(f.monthlyQuota), maxDevices: Number(f.maxDevices), webApp: f.access === "web" }), `Saved plan ${f.id}.`)) {
      setF(empty);
      setEditing(false);
    }
  };

  return (
    <div className="flex flex-col gap-6">
      <PageHeader title="Plans" desc="Message quota, device limit and access. Desktop only: the desktop app. Desktop + Web app: also the web app, where campaigns send from the cloud with every computer off." />
      <Card>
        <CardHeader>
          <CardTitle>{editing ? `Edit plan ${f.id}` : "New plan"}</CardTitle>
          <CardDescription>Changes apply immediately to every license on the plan.</CardDescription>
        </CardHeader>
        <CardContent>
          <form className="grid items-end gap-3 sm:grid-cols-[0.8fr_1.2fr_1fr_0.8fr_minmax(11rem,1.4fr)_auto]" onSubmit={save}>
            <div className="grid gap-1.5"><Label htmlFor="p-id">Plan id</Label><Input id="p-id" value={f.id} disabled={editing} onChange={(e) => setF({ ...f, id: e.target.value })} placeholder="starter" required /></div>
            <div className="grid gap-1.5"><Label htmlFor="p-name">Name</Label><Input id="p-name" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} required /></div>
            <div className="grid gap-1.5"><Label htmlFor="p-q">Messages / period</Label><Input id="p-q" type="number" min={0} value={f.monthlyQuota} onChange={(e) => setF({ ...f, monthlyQuota: e.target.value })} required /></div>
            <div className="grid gap-1.5"><Label htmlFor="p-d">Max devices</Label><Input id="p-d" type="number" min={1} value={f.maxDevices} onChange={(e) => setF({ ...f, maxDevices: e.target.value })} required /></div>
            <div className="grid gap-1.5">
              <Label htmlFor="p-a">Access</Label>
              <Select id="p-a" value={f.access} onChange={(e) => setF({ ...f, access: e.target.value })}>
                <option value="desktop">Desktop only</option>
                <option value="web">Desktop + Web app</option>
              </Select>
            </div>
            <div className="flex gap-2">
              <Button type="submit" disabled={busy}>Save</Button>
              {editing && <Button type="button" variant="outline" onClick={() => { setF(empty); setEditing(false); }}>Cancel</Button>}
            </div>
          </form>
        </CardContent>
      </Card>
      <Notice msg={msg} />
      <ErrorText error={error} />
      <Card>
        <CardContent className="pt-5">
          <Table>
            <thead><tr><Th>Id</Th><Th>Name</Th><Th>Messages / period</Th><Th>Max devices</Th><Th>Access</Th><Th /></tr></thead>
            <tbody>
              {(data ?? []).map((p) => (
                <tr key={p.id}>
                  <Td><code>{p.id}</code></Td>
                  <Td className="font-medium">{p.name}</Td>
                  <Td className="tabular-nums">{fmtNum(p.monthly_quota)}</Td>
                  <Td className="tabular-nums">{p.max_devices}</Td>
                  <Td><Badge tone={p.features?.web_app ? "success" : undefined}>{accessLabel(p.features?.web_app)}</Badge></Td>
                  <Td className="text-right"><Button size="sm" variant="ghost" onClick={() => { setEditing(true); setF({ id: p.id, name: p.name, monthlyQuota: String(p.monthly_quota), maxDevices: String(p.max_devices), access: p.features?.web_app ? "web" : "desktop" }); }}>Edit</Button></Td>
                </tr>
              ))}
            </tbody>
          </Table>
        </CardContent>
      </Card>
    </div>
  );
}
