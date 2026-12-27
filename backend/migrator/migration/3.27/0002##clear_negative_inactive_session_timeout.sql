-- The settings page saved "no limit" as -1 hour. Unset means the same.
UPDATE setting
SET value = value - 'inactiveSessionTimeout'
WHERE name = 'WORKSPACE_PROFILE'
  AND value->>'inactiveSessionTimeout' LIKE '-%';
