-- NOTE (already applied in production, left as is): these are plain CREATE INDEX,
-- which block writes to the table while building. Future index migrations must
-- use CREATE INDEX CONCURRENTLY via migrate.ApplyConcurrently (see
-- cmd/internal/migrate and CLAUDE.md).
-- Indexes for the hot read paths. All IF NOT EXISTS, additive only: old code
-- keeps working and a re-run is a no-op.
--
-- Find-or-create of a match is made race-safe in code (a per-pair advisory
-- lock), not with a unique index: doubles and team rows legitimately repeat the
-- same first players, and existing data may hold repeats that would make a
-- unique index fail and block the deploy.

-- Event views filter an event's matches by status and stage.
CREATE INDEX IF NOT EXISTS idx_matches_event_status_stage ON matches (event_id, status, stage);

-- "What is being played right now" only ever looks at the few live matches.
CREATE INDEX IF NOT EXISTS idx_matches_in_progress ON matches (status) WHERE status = 'in_progress';

-- Claim review and guardian lookups only care about claimed players.
CREATE INDEX IF NOT EXISTS idx_players_claimed_not_null ON players (claimed_by_account_id) WHERE claimed_by_account_id IS NOT NULL;
