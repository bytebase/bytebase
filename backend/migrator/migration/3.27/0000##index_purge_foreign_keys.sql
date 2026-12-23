-- Index task before changelog: purges write them in that order, so the reverse
-- can deadlock with a purge still running on another replica.
CREATE INDEX idx_task_instance ON task(instance);
CREATE INDEX idx_changelog_sync_history ON changelog(sync_history) WHERE sync_history IS NOT NULL;
