-- Up to 3.12, email held the external ID of a synced group, by default its Entra object ID.
-- 3.13.1 should have moved it to id, but the column default had already filled id with a random
-- value. Sync and role bindings name the group by object ID, so they cannot find it.
DO $$
DECLARE
    -- "No @" is not enough: since 3.13, email holds whatever the identity provider sends, so a
    -- value like "engineering" can belong to a group whose id is correct.
    object_id CONSTANT text := '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$';
BEGIN
    -- A server installed after 3.13.1 never recorded that version. It has nothing to repair, and
    -- a UUID in email there is what the identity provider sent.
    IF NOT EXISTS (SELECT 1 FROM instance_change_history WHERE version = '3.13.1') THEN
        RETURN;
    END IF;

    -- Sync may have created the group again since. Keep that row: it has the object ID, so it
    -- is the one sync updates.
    DELETE FROM user_group AS stale
    USING user_group AS synced
    WHERE stale.email ~ object_id
      AND synced.workspace = stale.workspace
      AND synced.id = stale.email
      AND synced.id <> stale.id;

    -- id is unique across workspaces, so skip a group whose ID another workspace already has.
    UPDATE user_group AS stale
    SET id = email, email = NULL
    WHERE email ~ object_id
      AND NOT EXISTS (
          SELECT 1 FROM user_group AS other
          WHERE other.id = stale.email AND other.workspace <> stale.workspace
      );
END $$;
