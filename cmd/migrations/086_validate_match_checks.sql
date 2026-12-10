-- Validate the NOT VALID constraints added by 083, so they cover pre-existing
-- rows too. VALIDATE CONSTRAINT takes only a SHARE UPDATE EXCLUSIVE lock (reads
-- and writes continue). It FAILS if any old row violates a rule, so
-- migrate_086.go runs the pre-check below first and aborts with the offending
-- rows listed; fix or correct that data, then re-run. Because the script is
-- transactional and recorded in schema_migrations, a failed run changes nothing.
--
-- Pre-check (run by the script, also usable by hand):
--   SELECT id, status, winner_team FROM matches
--   WHERE status NOT IN ('scheduled','in_progress','finished','double_forfeit')
--      OR status IS NULL
--      OR (winner_team IS NOT NULL AND winner_team NOT IN ('', 'A', 'B'));
ALTER TABLE matches VALIDATE CONSTRAINT matches_status_check;
ALTER TABLE matches VALIDATE CONSTRAINT matches_winner_team_check;
