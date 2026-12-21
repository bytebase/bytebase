-- Permission checks look up the caller's groups by member. Without fastupdate = off,
-- every lookup scans the entries added since the last vacuum, and this table is
-- too small and rarely written for autovacuum to reach it.
CREATE INDEX idx_user_group_payload ON user_group USING gin (payload jsonb_path_ops) WITH (fastupdate = off);
