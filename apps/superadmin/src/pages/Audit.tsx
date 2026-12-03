import { Card, CardContent } from "@wasync/ui/card";
import { call, type AuditEntry } from "@/lib/api";
import { fmtDateTime } from "@/lib/format";
import { ErrorText, PageHeader, Table, Td, Th, useLoad } from "@/components/kit";

export function AuditPage() {
  const { data, error } = useLoad(() => call<AuditEntry[]>("audit_log", { limit: 300 }));
  return (
    <div className="flex flex-col gap-6">
      <PageHeader title="Audit log" desc="Every change made through this portal, and every device activation." />
      <ErrorText error={error} />
      <Card>
        <CardContent className="pt-5">
          <Table>
            <thead><tr><Th>When</Th><Th>Who</Th><Th>Action</Th><Th>Target</Th><Th>Details</Th></tr></thead>
            <tbody>
              {(data ?? []).map((a) => (
                <tr key={a.id}>
                  <Td className="whitespace-nowrap">{fmtDateTime(a.createdAt)}</Td>
                  <Td>{a.actor}</Td>
                  <Td><code>{a.action}</code></Td>
                  <Td className="max-w-48 truncate text-muted-foreground" title={a.target ?? ""}>{a.target}</Td>
                  <Td className="max-w-md truncate font-mono text-xs text-muted-foreground" title={JSON.stringify(a.details)}>{JSON.stringify(a.details)}</Td>
                </tr>
              ))}
              {data && data.length === 0 && <tr><Td colSpan={5} className="text-center text-muted-foreground">Nothing yet.</Td></tr>}
            </tbody>
          </Table>
        </CardContent>
      </Card>
    </div>
  );
}
