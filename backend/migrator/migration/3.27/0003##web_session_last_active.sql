-- When the person last used the session, for the inactivity timeout. Existing sessions
-- count as used at the time of the upgrade.
ALTER TABLE web_refresh_token
    ADD COLUMN last_active_at timestamptz NOT NULL DEFAULT now();
