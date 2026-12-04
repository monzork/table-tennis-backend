-- U-17 replaces U-19. Additive so the previous release keeps working during the
-- deploy; the unused *_u19 columns can be dropped later.
ALTER TABLE players ADD COLUMN IF NOT EXISTS singles_elo_u17 SMALLINT NOT NULL DEFAULT 1000;
ALTER TABLE players ADD COLUMN IF NOT EXISTS doubles_elo_u17 SMALLINT NOT NULL DEFAULT 1000;
UPDATE events SET age_category = 'u17' WHERE age_category = 'u19';
