# Message status contract (all implementations)

| Status | Meaning | Auto-retried? | Quota |
|---|---|---|---|
| pending | waiting in queue | n/a | none |
| sending | request in flight; written before the WAHA call | n/a | reserved |
| sent | WAHA accepted | no | consumed |
| failed | WAHA rejected (4xx) or max attempts on provable non-delivery | no | released |
| unknown | may have been delivered (crash mid-send, timeout, 5xx) | **never** | consumed |
| skipped | suppressed or opted out | no | none |
| cancelled | campaign cancelled before send | no | none |

On start-up every implementation MUST move `sending` rows to `unknown`.
Only errors proving the request did not reach WAHA (connection refused, DNS
failure, HTTP 429) may return a row to `pending`.

The cloud worker (`apps/cloud-worker`) has no single "start-up": it holds a
lease per workspace while sending, and any `sending` row whose workspace lease
has expired (the worker died mid-send) is moved to `unknown` the same way.
