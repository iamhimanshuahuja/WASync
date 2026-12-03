# Superadmin portal (commercial)

React + Supabase app for WASync operators: plans, licenses, device activations, quota overrides, application versions, audit log.
Reads/writes go through Supabase RLS (`is_superadmin()`) and service-role edge functions that write `audit_log`.

Status: not started. See `docs/ROADMAP.md`, phase 4.
