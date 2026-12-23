-- An open role request that has a duration but no time limit in its condition
-- would grant the role with no end. Limit it to the time it was filed plus the
-- duration, as new requests are. The cap keeps the year within RFC 3339.
UPDATE issue
SET payload = jsonb_set(
    payload,
    '{roleGrant,condition}',
    COALESCE(payload->'roleGrant'->'condition', '{}'::jsonb) || jsonb_build_object(
        'expression',
        CASE
            WHEN COALESCE(payload->'roleGrant'->'condition'->>'expression', '') = '' THEN ''
            ELSE '(' || (payload->'roleGrant'->'condition'->>'expression') || ') && '
        END
        || 'request.time < timestamp("'
        || to_char(
            LEAST(created_at + (payload->'roleGrant'->>'expiration')::interval, '9999-12-31 00:00:00+00'::timestamptz) AT TIME ZONE 'UTC',
            'YYYY-MM-DD"T"HH24:MI:SS"Z"'
        )
        || '")'
    )
)
WHERE type = 'ROLE_GRANT'
  AND status = 'OPEN'
  AND payload->'roleGrant'->>'expiration' IS NOT NULL
  AND COALESCE(payload->'roleGrant'->'condition'->>'expression', '') NOT LIKE '%request.time%';
