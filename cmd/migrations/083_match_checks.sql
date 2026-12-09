-- Reject typos in matches.status and matches.winner_team. NOT VALID enforces
-- the rule for every new or updated row without scanning (or failing on) rows
-- written before it; run VALIDATE CONSTRAINT later once the data is known clean.
-- Old code keeps working: it only ever writes the values listed here.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'matches_status_check') THEN
        ALTER TABLE matches ADD CONSTRAINT matches_status_check
            CHECK (status IN ('scheduled', 'in_progress', 'finished', 'double_forfeit')) NOT VALID;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'matches_winner_team_check') THEN
        ALTER TABLE matches ADD CONSTRAINT matches_winner_team_check
            CHECK (winner_team IS NULL OR winner_team IN ('', 'A', 'B')) NOT VALID;
    END IF;
END $$;
