ALTER TABLE oauth2_refresh_token
    ADD COLUMN family_id text NOT NULL DEFAULT gen_random_uuid()::text,
    ADD COLUMN parent_hash text,
    ADD COLUMN rotated_at timestamptz,
    ADD COLUMN token_encrypted text;

CREATE INDEX idx_oauth2_refresh_token_family_id ON oauth2_refresh_token(family_id);
CREATE UNIQUE INDEX idx_oauth2_refresh_token_active_family
    ON oauth2_refresh_token(family_id)
    WHERE rotated_at IS NULL;
