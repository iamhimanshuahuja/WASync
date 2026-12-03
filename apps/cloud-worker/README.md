# Cloud worker (commercial)

Persistent worker that runs `mode = 'cloud'` campaigns so they continue when the customer's computer is off.
It must implement the same message-status contract as the local worker (`packages/api-contracts/schemas/message-status.md`)
and claim campaigns with a lease so a campaign is never executed by two workers.

Planned as a Go service reusing `apps/local-app/internal/{queue,waha,campaigns}` with a Postgres store. See `docs/ROADMAP.md`, phase 3.
