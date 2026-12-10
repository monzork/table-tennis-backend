-- Drop match indexes made redundant by 084's idx_matches_event_status_stage
-- (event_id, status, stage): any lookup by event_id alone uses its leading
-- column. idx_matches_event_id (027) and idx_matches_tourn_id (035, misnamed
-- duplicate of the same column) are both plain (event_id) btrees.
-- Expand/contract safe: queries keep working via the composite index.
-- idx_matches_status is deliberately kept (queries for non-in_progress
-- statuses are not covered by the partial idx_matches_in_progress).
-- Plain DROP INDEX takes a brief ACCESS EXCLUSIVE lock; migrate.Apply's
-- lock_timeout makes it fail fast rather than queue.
DROP INDEX IF EXISTS idx_matches_event_id;
DROP INDEX IF EXISTS idx_matches_tourn_id;
