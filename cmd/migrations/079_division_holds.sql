-- Division holds: promoted players aren't relegated by the next bad result.
-- division_floor is the minimum Elo of the held division (0 = none).
ALTER TABLE players ADD COLUMN IF NOT EXISTS division_floor SMALLINT NOT NULL DEFAULT 0;
ALTER TABLE players ADD COLUMN IF NOT EXISTS division_protection SMALLINT NOT NULL DEFAULT 0;
ALTER TABLE players ADD COLUMN IF NOT EXISTS division_buffer SMALLINT NOT NULL DEFAULT 0;
-- One global setting for every division, editable on the divisions page.
CREATE TABLE IF NOT EXISTS division_hold_settings (
    id TEXT PRIMARY KEY,
    protection_tournaments SMALLINT NOT NULL DEFAULT 2,
    relegation_buffer SMALLINT NOT NULL DEFAULT 40
);
INSERT INTO division_hold_settings (id) VALUES ('default') ON CONFLICT (id) DO NOTHING;
-- The hold each entry was made with, so past events never get re-split.
ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS division_floor SMALLINT NOT NULL DEFAULT 0;

-- Players promoted in the latest finished tournament start protected.
UPDATE players p
SET division_floor = n.min_elo, division_protection = 2
FROM (
    SELECT ep.player_id, MIN(ep.elo_before_singles) AS elo_before
    FROM event_participants ep
    JOIN events e ON e.id = ep.event_id
    WHERE e.tournament_id = (
            SELECT tournament_id FROM events
            WHERE status = 'finished' AND tournament_id IS NOT NULL
            ORDER BY start_date DESC LIMIT 1)
      AND e.type = 'singles' AND e.age_category = 'open' AND NOT e.skip_elo AND e.status = 'finished'
    GROUP BY ep.player_id
) b, divisions n, divisions o
WHERE p.id = b.player_id
  AND n.gender = p.gender AND p.singles_elo >= n.min_elo AND (n.max_elo IS NULL OR p.singles_elo < n.max_elo)
  AND o.gender = p.gender AND b.elo_before >= o.min_elo AND (o.max_elo IS NULL OR b.elo_before < o.max_elo)
  AND n.min_elo > o.min_elo;

-- Two more start protected: Everth Maltez (moved up in II Ranking Nacional por
-- Divisiones) and Francisco Hernandez (entered 2nd Division in the I Grand Prix).
-- (Orlando Jose in Memoriam moved nobody up.)
UPDATE players SET division_floor = 1300, division_protection = 2
WHERE id IN ('9a12ba50-b839-47a1-af86-2de2389d94af', 'b56c51dc-4754-40b0-8eee-8230ccd8279e') AND division_floor = 0;

UPDATE players SET division_buffer = 40 WHERE division_floor > 0;
