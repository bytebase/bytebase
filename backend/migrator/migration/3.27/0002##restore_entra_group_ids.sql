-- Until 3.13, a group synced from Entra without an email kept its object ID in email. 3.13.1
-- should have moved it to id, but the column default had already filled id with a random value,
-- so sync and role bindings, which name the group by object ID, cannot find it.
--
-- Match the UUID shape of an object ID. Since 3.13, email holds whatever the identity provider
-- sends, so a value without "@" can belong to a group whose id is correct.

-- Sync may have created the group again since. Keep that row: it has the object ID, so it is
-- the one sync updates.
DELETE FROM user_group AS stale
USING user_group AS synced
WHERE stale.email ~ '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$'
  AND synced.workspace = stale.workspace
  AND synced.id = stale.email
  AND synced.id <> stale.id;

UPDATE user_group
SET id = email, email = NULL
WHERE email ~ '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$';
