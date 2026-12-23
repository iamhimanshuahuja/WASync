import { useState } from "react";
import { UserPlus } from "lucide-react";
import { Card, CardContent, CardHeader, CardTitle } from "@wasync/ui/card";
import { Input, Label } from "@wasync/ui/input";
import { Button } from "@wasync/ui/button";
import { Badge } from "@wasync/ui/badge";
import { call, type User } from "@/admin/api";
import { navigate } from "@/lib/router";
import { fmtDate, fmtDateTime } from "@/admin/format";
import { ErrorText, Notice, PageHeader, Table, Td, Th, useAction, useLoad } from "@/admin/kit";

export function UsersPage() {
  const { data, error, reload } = useLoad(() => call<User[]>("list_users"));
  const { msg, busy, run } = useAction(reload);
  const [showNew, setShowNew] = useState(false);
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [superadmin, setSuperadmin] = useState(false);
  const [q, setQ] = useState("");

  const create = async (e: React.FormEvent) => {
    e.preventDefault();
    if (await run(() => call("create_user", { email, password, superadmin }), `Created ${email}.`)) {
      setEmail(""); setPassword(""); setSuperadmin(false); setShowNew(false);
    }
  };
  const resetPassword = (u: User) => {
    const pw = prompt(`New password for ${u.email} (at least 8 characters):`);
    if (pw) run(() => call("set_password", { userId: u.id, password: pw }), `Password changed for ${u.email}.`);
  };

  const rows = (data ?? []).filter((u) => !q || u.email?.toLowerCase().includes(q.toLowerCase()));

  return (
    <div className="flex flex-col gap-6">
      <PageHeader title="Users" desc="Customer accounts and operators.">
        <Button onClick={() => setShowNew((v) => !v)}><UserPlus className="h-4 w-4" /> New user</Button>
      </PageHeader>
      {showNew && (
        <Card>
          <CardHeader><CardTitle>New user</CardTitle></CardHeader>
          <CardContent>
            <form className="grid items-end gap-3 sm:grid-cols-[1fr_1fr_auto_auto]" onSubmit={create}>
              <div className="grid gap-1.5"><Label htmlFor="nu-email">Email</Label><Input id="nu-email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} required /></div>
              <div className="grid gap-1.5"><Label htmlFor="nu-pw">Initial password</Label><Input id="nu-pw" type="text" minLength={8} value={password} onChange={(e) => setPassword(e.target.value)} required autoComplete="off" /></div>
              <label className="flex h-9 items-center gap-2 text-sm"><input type="checkbox" checked={superadmin} onChange={(e) => setSuperadmin(e.target.checked)} /> Superadmin</label>
              <Button type="submit" disabled={busy}>Create</Button>
            </form>
          </CardContent>
        </Card>
      )}
      <Notice msg={msg} />
      <ErrorText error={error} />
      <Card>
        <CardContent className="pt-5">
          <Input className="mb-3 max-w-xs" placeholder="Search by email" value={q} onChange={(e) => setQ(e.target.value)} />
          <Table>
            <thead><tr><Th>Email</Th><Th>Workspaces</Th><Th>Created</Th><Th>Last sign-in</Th><Th>Status</Th><Th className="text-right">Actions</Th></tr></thead>
            <tbody>
              {rows.map((u) => (
                <tr key={u.id}>
                  <Td className="font-medium">{u.email}{u.superadmin && <Badge tone="warning" className="ml-2">superadmin</Badge>}</Td>
                  <Td>
                    <div className="flex flex-wrap gap-1">
                      {u.workspaces.length === 0 && <span className="text-muted-foreground">–</span>}
                      {u.workspaces.map((w) => (
                        <a key={w.id} href={`/admin/workspaces/${w.id}`} onClick={(e) => { e.preventDefault(); navigate(`/admin/workspaces/${w.id}`); }}>
                          <Badge className="hover:bg-border">{w.name} · {w.role}</Badge>
                        </a>
                      ))}
                    </div>
                  </Td>
                  <Td>{fmtDate(u.createdAt)}</Td>
                  <Td>{fmtDateTime(u.lastSignInAt)}</Td>
                  <Td>{u.banned ? <Badge tone="danger">blocked</Badge> : <Badge tone="success">active</Badge>}</Td>
                  <Td>
                    <div className="flex justify-end gap-1">
                      <Button size="sm" variant="ghost" onClick={() => resetPassword(u)}>Password</Button>
                      <Button size="sm" variant="ghost" onClick={() => run(() => call("set_superadmin", { userId: u.id, value: !u.superadmin }), u.superadmin ? "Superadmin removed." : "Superadmin granted.")}>
                        {u.superadmin ? "Remove admin" : "Make admin"}
                      </Button>
                      <Button size="sm" variant="ghost" className={u.banned ? "" : "text-destructive"}
                        onClick={() => (u.banned || confirm(`Block ${u.email}? They will not be able to sign in, and their API tokens are revoked for good.`)) && run(() => call("set_banned", { userId: u.id, banned: !u.banned }), u.banned ? "Unblocked." : "Blocked.")}>
                        {u.banned ? "Unblock" : "Block"}
                      </Button>
                    </div>
                  </Td>
                </tr>
              ))}
              {data && rows.length === 0 && <tr><Td colSpan={6} className="text-center text-muted-foreground">No users.</Td></tr>}
            </tbody>
          </Table>
        </CardContent>
      </Card>
    </div>
  );
}
