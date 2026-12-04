# Open-source plan (undecided)

WASync is private and all rights reserved until a license is chosen. The code is already arranged as **open core**:

| Open core (candidate for OSS) | Commercial |
|---|---|
| `apps/local-app` | `apps/web` cloud adapter + hosting |
| `apps/web` (desktop target) | `apps/cloud-worker` |
| `packages/*` | `apps/web/src/admin` (admin area) |
| | `supabase/` |

Rule: commercial code may import open-core code, never the reverse. The local app runs fully without a cloud account (Community edition).

## License options to decide between

| Option | Effect |
|---|---|
| **AGPL-3.0** for open core | Anyone hosting a modified version must publish changes; protects against a competitor running it as SaaS. Common for open-core businesses. |
| **Apache-2.0 / MIT** for open core | Maximum adoption; anyone can fork and sell. Patent grant with Apache. |
| **Source-available** (e.g. BSL/FSL) | Visible code, commercial use restricted for N years. Not "open source" by OSI definition. |

Commercial directories stay proprietary in every option (or move to a separate private repo before publishing).

## Before publishing

- Decide how licensing is enforced (see ARCHITECTURE §9: local checks can be compiled out in an open build).
- Add LICENSE, CONTRIBUTING.md, SECURITY.md, CODE_OF_CONDUCT.md.
- WhatsApp/WAHA terms: make clear WASync is unofficial and customers are responsible for consent and WhatsApp's policies.
