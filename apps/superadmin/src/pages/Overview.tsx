import { Card, CardContent, CardHeader, CardTitle } from "@wasync/ui/card";
import { call, type Overview } from "@/lib/api";
import { fmtNum } from "@/lib/format";
import { ErrorText, PageHeader, useLoad } from "@/components/kit";

export function OverviewPage() {
  const { data, error } = useLoad(() => call<Overview>("overview"));
  const tiles: [string, number | undefined][] = [
    ["Users", data?.users],
    ["Workspaces", data?.workspaces],
    ["Active licenses", data?.activeLicenses],
    ["Active devices", data?.activeDevices],
    ["Messages sent this month", data?.sentThisMonth],
  ];
  return (
    <div className="flex flex-col gap-6">
      <PageHeader title="Overview" desc="Control plane for every WASync customer." />
      <ErrorText error={error} />
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-5">
        {tiles.map(([k, v]) => (
          <Card key={k}>
            <CardHeader className="pb-1"><CardTitle className="text-sm font-medium text-muted-foreground">{k}</CardTitle></CardHeader>
            <CardContent><p className="text-3xl font-semibold tabular-nums">{v === undefined ? "–" : fmtNum(v)}</p></CardContent>
          </Card>
        ))}
      </div>
      <Card>
        <CardHeader><CardTitle>Typical flow</CardTitle></CardHeader>
        <CardContent>
          <ol className="list-decimal space-y-1 pl-5 text-sm text-muted-foreground">
            <li>Create the customer's user in <b>Users</b>.</li>
            <li>Create a workspace owned by that user in <b>Workspaces &amp; licenses</b>.</li>
            <li>Assign a license (plan, period, expiry, optional quota override).</li>
            <li>Set the workspace's WAHA connection (URL, session, API key).</li>
            <li>Generate a license key and give it to the customer.</li>
            <li>WASync asks for the key on start; it then shows the plan and uses your WAHA settings.</li>
          </ol>
        </CardContent>
      </Card>
    </div>
  );
}
