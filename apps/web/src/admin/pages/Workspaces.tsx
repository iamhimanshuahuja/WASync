import { useState } from "react";
import { Plus } from "lucide-react";
import { Card, CardContent, CardHeader, CardTitle } from "@wasync/ui/card";
import { Input, Label } from "@wasync/ui/input";
import { Button } from "@wasync/ui/button";
import { Badge } from "@wasync/ui/badge";
import { call, type User, type WorkspaceRow } from "@/admin/api";
import { navigate } from "@/lib/router";
import { fmtDate, fmtNum } from "@/admin/format";
import { ErrorText, Notice, PageHeader, Select, Table, Td, Th, useAction, useLoad } from "@/admin/kit";
import { licenseTone } from "@/admin/pages/Workspace";

export function WorkspacesPage() {
  const { data, error, reload } = useLoad(() => call<WorkspaceRow[]>("list_workspaces"));
  const users = useLoad(() => call<User[]>("list_users"));
  const { msg, busy, run } = useAction(reload);
  const [showNew, setShowNew] = useState(false);
  const [name, setName] = useState("");
  const [ownerId, setOwnerId] = useState("");

  const create = async (e: React.FormEvent) => {
    e.preventDefault();
    let id = "";
    if (await run(async () => { id = (await call<{ id: string }>("create_workspace", { name, ownerId })).id; })) {
      navigate(`/admin/workspaces/${id}`);
    }
  };

  return (
    <div className="flex flex-col gap-6">
      <PageHeader title="Workspaces & licenses" desc="Each customer workspace has one active license shared by its devices.">
        <Button onClick={() => setShowNew((v) => !v)}><Plus className="h-4 w-4" /> New workspace</Button>
      </PageHeader>
      {showNew && (
        <Card>
          <CardHeader><CardTitle>New workspace</CardTitle></CardHeader>
          <CardContent>
            <form className="grid items-end gap-3 sm:grid-cols-[1fr_1fr_auto]" onSubmit={create}>
              <div className="grid gap-1.5"><Label htmlFor="ws-name">Name</Label><Input id="ws-name" value={name} onChange={(e) => setName(e.target.value)} required /></div>
              <div className="grid gap-1.5">
                <Label htmlFor="ws-owner">Owner</Label>
                <Select id="ws-owner" value={ownerId} onChange={(e) => setOwnerId(e.target.value)} required>
                  <option value="">Choose a user…</option>
                  {(users.data ?? []).map((u) => <option key={u.id} value={u.id}>{u.email}</option>)}
                </Select>
              </div>
              <Button type="submit" disabled={busy}>Create</Button>
            </form>
          </CardContent>
        </Card>
      )}
      <Notice msg={msg} />
      <ErrorText error={error} />
      <Card>
        <CardContent className="pt-5">
          <Table>
            <thead><tr><Th>Workspace</Th><Th>Owner</Th><Th>Plan</Th><Th>License</Th><Th>Quota used</Th><Th>Devices</Th><Th>Expires</Th></tr></thead>
            <tbody>
              {(data ?? []).map((w) => (
                <tr key={w.id} className="cursor-pointer hover:bg-muted/60" onClick={() => navigate(`/admin/workspaces/${w.id}`)}>
                  <Td className="font-medium">{w.name}</Td>
                  <Td>{w.ownerEmail ?? "–"}</Td>
                  <Td>{w.license?.planName ?? "–"}</Td>
                  <Td>{w.license ? <Badge tone={licenseTone(w.license.status, w.license.expiresAt)}>{licenseLabel(w.license.status, w.license.expiresAt)}</Badge> : <Badge tone="danger">none</Badge>}</Td>
                  <Td className="tabular-nums">{w.license ? `${fmtNum(w.license.used)} / ${fmtNum(w.license.quota)}` : "–"}</Td>
                  <Td className="tabular-nums">{w.activeDevices}{w.license ? ` / ${w.license.maxDevices}` : ""}</Td>
                  <Td>{fmtDate(w.license?.expiresAt)}</Td>
                </tr>
              ))}
              {data && data.length === 0 && <tr><Td colSpan={7} className="text-center text-muted-foreground">No workspaces yet.</Td></tr>}
            </tbody>
          </Table>
        </CardContent>
      </Card>
    </div>
  );
}

export const licenseLabel = (status: string, expiresAt: string) =>
  status === "active" && new Date(expiresAt) < new Date() ? "expired" : status;
