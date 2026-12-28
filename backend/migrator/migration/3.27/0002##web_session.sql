-- A web_refresh_token row is one browser session. session_id stays the same when
-- the refresh token is replaced, so access tokens can name the session. The
-- default lets a replica on the previous release keep inserting rows.
ALTER TABLE web_refresh_token
    ADD COLUMN session_id text NOT NULL DEFAULT gen_random_uuid()::text;

CREATE UNIQUE INDEX idx_web_refresh_token_unique_session_id ON web_refresh_token(session_id);
