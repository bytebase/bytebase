-- A role request that has a duration but whose condition does not mention
-- request.time would grant the role with no end. Limit it to the time it was
-- filed plus the duration, as new requests are. Canceled requests can be
-- reopened. The bounds keep any stored duration within RFC 3339, and the newline
-- ends a trailing comment.
UPDATE issue
SET payload = jsonb_set(
    payload,
    '{roleGrant,condition}',
    COALESCE(payload->'roleGrant'->'condition', '{}'::jsonb) || jsonb_build_object(
        'expression',
        CASE
            WHEN COALESCE(payload->'roleGrant'->'condition'->>'expression', '') = '' THEN ''
            ELSE '(' || (payload->'roleGrant'->'condition'->>'expression') || E'\n) && '
        END
        || 'request.time < timestamp("'
        || to_char(
            LEAST(created_at + GREATEST((payload->'roleGrant'->>'expiration')::interval, interval '0'), '9999-12-31 00:00:00+00'::timestamptz) AT TIME ZONE 'UTC',
            'YYYY-MM-DD"T"HH24:MI:SS"Z"'
        )
        || '")'
    )
)
WHERE type = 'ROLE_GRANT'
  AND status IN ('OPEN', 'CANCELED')
  AND payload->'roleGrant'->>'expiration' IS NOT NULL
  AND COALESCE(payload->'roleGrant'->'condition'->>'expression', '') NOT LIKE '%request.time%';
