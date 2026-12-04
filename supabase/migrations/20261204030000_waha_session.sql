-- One WhatsApp number per workspace, connected by the customer.
--
-- The operator sets only the WAHA server (URL + API key) for a workspace. The
-- workspace gets its own WAHA session, named after the workspace (or the
-- owner's email), which the customer creates and links by scanning a QR code
-- in the desktop or web app. An operator can still pin a session name; the
-- shared 'default' session is never used for this.

create or replace function public.waha_slug(t text) returns text
language sql immutable as $$
  select trim(both '-' from regexp_replace(lower(coalesce(t, '')), '[^a-z0-9]+', '-', 'g'))
$$;

create or replace function public.workspace_waha_session(p_workspace uuid) returns text
language sql stable security definer set search_path = public as $$
  select case
    when ww.session is not null and ww.session not in ('', 'default') then ww.session
    else 'wasync-' || left(coalesce(nullif(waha_slug(w.name), ''), nullif(waha_slug(split_part(u.email, '@', 1)), ''), 'workspace'), 30)
         || '-' || left(replace(w.id::text, '-', ''), 6)
  end
  from workspaces w
  left join workspace_waha ww on ww.workspace_id = w.id
  left join auth.users u on u.id = w.owner_id
  where w.id = p_workspace
$$;

revoke execute on function public.workspace_waha_session from public, anon, authenticated;
