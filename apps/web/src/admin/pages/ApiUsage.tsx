import { Card, CardContent } from "@wasync/ui/card";
import { Badge } from "@wasync/ui/badge";
import { Button } from "@wasync/ui/button";
import { navigate } from "@/lib/router";
import { call, type ApiAlert, type ApiUse } from "@/admin/api";
import { fmtDateTime, fmtNum } from "@/admin/format";
import { ErrorText, Notice, PageHeader, Table, Td, Th, useAction, useLoad } from "@/admin/kit";

const ALERT: Record<ApiAlert, (u: ApiUse) => string> = {
  spike: (u) => `Sudden spike: ${fmtNum(u.messages24h)} messages, usually ${fmtNum(u.usualPerDay)} a day`,
  near_limit: (u) => `A token is close to or at its daily limit of ${fmtNum(u.dailyLimit)}`,
  failing: (u) => `${fmtNum(u.failed24h)} of ${fmtNum(u.failed24h + u.sent24h)} messages failed`,
  opt_outs: (u) => `${fmtNum(u.stops7d)} people replied STOP in 7 days`,
  wrong_address: () => "A token was tried from an address that isn't allowed",
  errors: (u) => `${fmtNum(u.errorsToday)} of ${fmtNum(u.requestsToday)} requests failed today`,
};

export function ApiUsagePage() {
  const { data, error, reload } = useLoad(() => call<ApiUse[]>("api_usage"));
  const { msg, busy, run } = useAction(reload);
  const stop = (u: ApiUse) =>
    confirm(`Revoke all ${u.activeTokens} API tokens of ${u.name}? Their software stops working and waiting API messages are cancelled. This can't be undone; they would need new tokens.`) &&
    run(() => call("revoke_api_tokens", { workspaceId: u.workspaceId }), `Revoked the API tokens of ${u.name}.`);
  return (
    <div className="flex flex-col gap-6">
      <PageHeader title="API usage" desc="Customers who use the API, with those to look at first on top.">
        <Button size="sm" variant="outline" onClick={reload}>Refresh</Button>
      </PageHeader>
      <ErrorText error={error} />
      <Notice msg={msg} />
      <Card>
        <CardContent className="pt-5">
          <Table>
            <thead><tr><Th>Customer</Th><Th className="text-right">Messages, 24&nbsp;h</Th><Th className="text-right">Usual per day</Th><Th className="text-right">Failed, 24&nbsp;h</Th><Th className="text-right">STOP, 7&nbsp;days</Th><Th>Last used</Th><Th /></tr></thead>
            <tbody>
              {(data ?? []).map((u) => (
                <tr key={u.workspaceId}>
                  <Td>
                    <button className="font-medium hover:underline" onClick={() => navigate(`/admin/workspaces/${u.workspaceId}`)}>{u.name}</button>
                    <div className="text-xs text-muted-foreground">{u.activeTokens} active {u.activeTokens === 1 ? "token" : "tokens"}, limit {fmtNum(u.dailyLimit)} a day each</div>
                    {u.alerts.map((a) => <div key={a} className="mt-1"><Badge tone="warning">{ALERT[a]?.(u) ?? a}</Badge></div>)}
                  </Td>
                  <Td className="text-right tabular-nums">{fmtNum(u.messages24h)}</Td>
                  <Td className="text-right tabular-nums">{fmtNum(u.usualPerDay)}</Td>
                  <Td className="text-right tabular-nums">{fmtNum(u.failed24h)}</Td>
                  <Td className="text-right tabular-nums">{fmtNum(u.stops7d)}</Td>
                  <Td className="whitespace-nowrap">{u.lastUsedAt ? fmtDateTime(u.lastUsedAt) : "Never"}</Td>
                  <Td className="text-right">{u.activeTokens > 0 && <Button size="sm" variant="outline" className="text-destructive" disabled={busy} onClick={() => stop(u)}>Revoke tokens</Button>}</Td>
                </tr>
              ))}
              {data?.length === 0 && <tr><Td colSpan={7} className="text-center text-muted-foreground">No customer has created an API token yet.</Td></tr>}
            </tbody>
          </Table>
        </CardContent>
      </Card>
    </div>
  );
}
