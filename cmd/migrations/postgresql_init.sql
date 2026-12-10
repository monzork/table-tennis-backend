-- Combined PostgreSQL Initialization Script
-- The whole schema, for a new database only: existing ones are migrated one file
-- at a time. TestInitScriptHasEveryColumn fails when a model gains a column that
-- is not here.
-- Enable UUID extension if needed
-- CREATE EXTENSION IF NOT EXISTS "uuid-ossp";
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE EXTENSION IF NOT EXISTS unaccent;
-- 1. Table: players
CREATE TABLE IF NOT EXISTS players (
    division_floor SMALLINT NOT NULL DEFAULT 0,
    division_protection SMALLINT NOT NULL DEFAULT 0,
    division_buffer SMALLINT NOT NULL DEFAULT 0,
    id UUID PRIMARY KEY,
    first_name TEXT NOT NULL,
    second_name TEXT,
    last_name TEXT NOT NULL,
    second_last_name TEXT,
    birthdate TIMESTAMP NOT NULL,
    gender TEXT NOT NULL DEFAULT 'M',
    singles_elo INTEGER NOT NULL DEFAULT 1000,
    doubles_elo INTEGER NOT NULL DEFAULT 1000,
    singles_elo_u11 SMALLINT NOT NULL DEFAULT 1000,
    doubles_elo_u11 SMALLINT NOT NULL DEFAULT 1000,
    singles_elo_u13 SMALLINT NOT NULL DEFAULT 1000,
    doubles_elo_u13 SMALLINT NOT NULL DEFAULT 1000,
    singles_elo_u15 SMALLINT NOT NULL DEFAULT 1000,
    doubles_elo_u15 SMALLINT NOT NULL DEFAULT 1000,
    singles_elo_u17 SMALLINT NOT NULL DEFAULT 1000,
    doubles_elo_u17 SMALLINT NOT NULL DEFAULT 1000,
    country TEXT NOT NULL,
    department TEXT,
    whatsapp_number TEXT,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP
);
-- 2. Table: events
CREATE TABLE IF NOT EXISTS events (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL,
    type TEXT NOT NULL DEFAULT 'singles',
    format TEXT NOT NULL DEFAULT 'elimination',
    status TEXT NOT NULL DEFAULT 'in_progress',
    event_category TEXT NOT NULL DEFAULT 'open',
    age_category TEXT NOT NULL DEFAULT 'open',
    start_date TIMESTAMP NOT NULL,
    end_date TIMESTAMP NOT NULL,
    group_count INTEGER NOT NULL DEFAULT 0,
    group_pass_count INTEGER NOT NULL DEFAULT 2,
    registration_open BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP
);
-- 3. Table: rules (general rules)
CREATE TABLE IF NOT EXISTS rules (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL,
    description TEXT,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP
);
-- 4. Table: groups
CREATE TABLE IF NOT EXISTS groups (
    id UUID PRIMARY KEY,
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    name TEXT NOT NULL
);
-- 5. Table: group_participants
CREATE TABLE IF NOT EXISTS group_participants (
    group_id UUID NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    player_id UUID NOT NULL, -- a team's id in doubles and team events
    PRIMARY KEY (group_id, player_id)
);
-- 6. Table: matches
CREATE TABLE IF NOT EXISTS matches (
    id UUID PRIMARY KEY,
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    match_type TEXT NOT NULL DEFAULT 'singles',
    -- 'singles' or 'doubles'
    team_a_player_1_id UUID NOT NULL REFERENCES players(id),
    team_a_player_2_id UUID REFERENCES players(id),
    team_b_player_1_id UUID NOT NULL REFERENCES players(id),
    team_b_player_2_id UUID REFERENCES players(id),
    status TEXT NOT NULL DEFAULT 'scheduled',
    is_forfeit BOOLEAN NOT NULL DEFAULT FALSE,
    winner_team TEXT,
    -- 'A', 'B', or NULL
    stage TEXT NOT NULL DEFAULT 'final',
    group_id UUID REFERENCES groups(id),
    next_match_id UUID REFERENCES matches(id),
    next_match_slot TEXT DEFAULT 'A',
    -- 'A' or 'B'
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP
);
-- 7. Table: match_sets
CREATE TABLE IF NOT EXISTS match_sets (
    id UUID PRIMARY KEY,
    match_id UUID NOT NULL REFERENCES matches(id) ON DELETE CASCADE,
    set_number INTEGER NOT NULL,
    score_a INTEGER NOT NULL DEFAULT 0,
    score_b INTEGER NOT NULL DEFAULT 0,
    UNIQUE(match_id, set_number)
);
-- 8. Table: event_participants (Registration record)
CREATE TABLE IF NOT EXISTS event_participants (
    division_floor SMALLINT NOT NULL DEFAULT 0,
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    player_id UUID NOT NULL REFERENCES players(id) ON DELETE CASCADE,
    elo_before_singles INTEGER,
    elo_before_doubles INTEGER,
    elo_after_singles INTEGER,
    elo_after_doubles INTEGER,
    PRIMARY KEY (event_id, player_id)
);
-- 9. Table: event_stage_rules
CREATE TABLE IF NOT EXISTS event_stage_rules (
    id UUID PRIMARY KEY,
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    stage TEXT NOT NULL,
    best_of INTEGER NOT NULL DEFAULT 5,
    points_to_win INTEGER NOT NULL DEFAULT 11,
    points_margin INTEGER NOT NULL DEFAULT 2
);
-- 9b. Table: event_officials (keyed by the parent tournament's ID, or the
-- event's own ID when it has no parent, so officials are shared across all
-- sibling events/categories of the same tournament)
CREATE TABLE IF NOT EXISTS event_officials (
    tournament_id UUID NOT NULL,
    player_id UUID NOT NULL REFERENCES players(id) ON DELETE CASCADE,
    pin TEXT NOT NULL,
    PRIMARY KEY (tournament_id, player_id)
);
-- 10. Table: admins
CREATE TABLE IF NOT EXISTS admins (
    id UUID PRIMARY KEY,
    username TEXT UNIQUE NOT NULL,
    password_hash TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP
);
-- 11. Table: divisions
CREATE TABLE IF NOT EXISTS divisions (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    display_order INTEGER NOT NULL DEFAULT 0,
    min_elo INTEGER NOT NULL,
    max_elo INTEGER,
    category TEXT NOT NULL DEFAULT 'both', -- 'singles', 'doubles', 'both'
    gender TEXT NOT NULL DEFAULT 'both', -- 'M', 'F', 'both'
    color TEXT,
    -- Multiplier of match.DefaultKFactor for the champion's flat placement
    -- Elo bonus in this division (runner-up gets half, 3rd place half of
    -- that, rounded up) -- see event.PlacementEloBonus. 2 reproduces the
    -- original flat 2x/1x/0.5x bonus every division used before this column.
    placement_elo_multiplier NUMERIC NOT NULL DEFAULT 2,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP
);

-- Seed default divisions
INSERT INTO divisions (id, name, display_order, min_elo, max_elo, category, color) VALUES
    ('div-champion', 'Champion', 1, 2000, NULL, 'both', '#FFD700'),
    ('div-first', 'First Division', 2, 1600, 1999, 'both', '#C0C0C0'),
    ('div-second', 'Second Division', 3, 1300, 1599, 'both', '#CD7F32'),
    ('div-third', 'Third Division', 4, 1000, 1299, 'both', '#4A90D9'),
    ('div-fourth', 'Fourth Division', 5, 0, 999, 'both', '#7B8794'),
    ('none', 'No Division', 99, 0, 9999, 'both', '#7B8794')
ON CONFLICT (id) DO NOTHING;

-- Gender-specific division bands, additive to the gender-agnostic set above.
-- Only used by events with use_gender_divisions = true (see below). The
-- elite division earns the smallest champion placement bonus since its
-- players are already top-rated, the lowest division the largest to reward
-- climbing.
INSERT INTO divisions (id, name, display_order, min_elo, max_elo, category, gender, color, placement_elo_multiplier) VALUES
    ('div-first-male',    '1st Division (Men)',   10, 2000, NULL, 'both', 'M', '#C0C0C0', 0.5),
    ('div-second-male',   '2nd Division (Men)',   11, 1300, 2000, 'both', 'M', '#7B8794', 1),
    ('div-third-male',    '3rd Division (Men)',   12, 0,    1300, 'both', 'M', '#4A90D9', 2),
    ('div-first-female',  '1st Division (Women)', 13, 1300, NULL, 'both', 'F', '#C0C0C0', 0.5),
    ('div-second-female', '2nd Division (Women)', 14, 0,    1300, 'both', 'F', '#7B8794', 1)
ON CONFLICT (id) DO NOTHING;

-- 12. Table: tournaments
CREATE TABLE IF NOT EXISTS tournaments (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL,
    division_ids VARCHAR[],
    skip_elo BOOLEAN NOT NULL DEFAULT FALSE,
    start_date TIMESTAMP NOT NULL,
    end_date TIMESTAMP NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP
);

-- Alter table events to add tournament_id and skip_elo
ALTER TABLE events ADD COLUMN IF NOT EXISTS tournament_id UUID REFERENCES tournaments(id) ON DELETE SET NULL;
ALTER TABLE events ADD COLUMN IF NOT EXISTS skip_elo BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE events ADD COLUMN IF NOT EXISTS knockout_stage_started BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE events ADD COLUMN IF NOT EXISTS manual_seeding_locked BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE events ADD COLUMN IF NOT EXISTS skip_division_split BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE events ADD COLUMN IF NOT EXISTS use_gender_divisions BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE events ADD COLUMN IF NOT EXISTS group_count INTEGER NOT NULL DEFAULT 0;

-- Alter table tournaments to add new features
ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS num_tables INT NOT NULL DEFAULT 4;
ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS table_priorities JSONB;
ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS federation_endorsed BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS include_id_photos_in_report BOOLEAN NOT NULL DEFAULT FALSE;

-- Guardian accounts (Google OAuth) + player self-service score confirmation
CREATE TABLE IF NOT EXISTS accounts (
    id UUID PRIMARY KEY,
    google_sub TEXT UNIQUE NOT NULL,
    email TEXT NOT NULL,
    name TEXT,
    picture_url TEXT,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP
);
ALTER TABLE players ADD COLUMN IF NOT EXISTS guardian_account_id UUID REFERENCES accounts(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_players_guardian_account_id ON players(guardian_account_id);
ALTER TABLE players ADD COLUMN IF NOT EXISTS claimed_by_account_id UUID REFERENCES accounts(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_players_claimed_by_account_id ON players(claimed_by_account_id);

ALTER TABLE matches ADD COLUMN IF NOT EXISTS proposed_sets JSONB;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS proposed_by_player_id UUID REFERENCES players(id) ON DELETE SET NULL;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS proposed_at TIMESTAMP;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS elo_delta_a DOUBLE PRECISION;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS elo_delta_b DOUBLE PRECISION;

-- Spindex data import mapping (cmd/import_spindex.go)
ALTER TABLE tournaments ADD COLUMN IF NOT EXISTS spindex_tournament_id TEXT UNIQUE;
ALTER TABLE events ADD COLUMN IF NOT EXISTS spindex_event_id TEXT UNIQUE;
ALTER TABLE players ADD COLUMN IF NOT EXISTS spindex_player_id TEXT UNIQUE;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS spindex_match_id TEXT UNIQUE;

-- Player ID card photos (Supabase Storage URLs)
ALTER TABLE players ADD COLUMN IF NOT EXISTS id_front_path TEXT;
ALTER TABLE players ADD COLUMN IF NOT EXISTS id_back_path TEXT;

-- Inactivity tracking (migration 073)
ALTER TABLE players ADD COLUMN IF NOT EXISTS missed_federated_tournaments SMALLINT NOT NULL DEFAULT 0;
ALTER TABLE players ADD COLUMN IF NOT EXISTS inactive BOOLEAN NOT NULL DEFAULT FALSE;
CREATE TABLE IF NOT EXISTS inactivity_settings (
    id                    TEXT PRIMARY KEY DEFAULT 'default',
    tournament_threshold  SMALLINT NOT NULL DEFAULT 4,
    elo_penalty           SMALLINT NOT NULL DEFAULT 50
);
INSERT INTO inactivity_settings (id) VALUES ('default') ON CONFLICT (id) DO NOTHING;

-- Inactivity decay floors per rating band (migration 074)
ALTER TABLE players ADD COLUMN IF NOT EXISTS inactivity_floor_singles SMALLINT;
ALTER TABLE players ADD COLUMN IF NOT EXISTS inactivity_floor_doubles SMALLINT;

-- Durable placement-bonus history (migration 075)
ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS placement TEXT;
ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS placement_bonus_elo DOUBLE PRECISION;

-- Cumulative Elo lost to inactivity decay this streak (migration 076)
ALTER TABLE players ADD COLUMN IF NOT EXISTS lost_to_inactivity_singles SMALLINT NOT NULL DEFAULT 0;
ALTER TABLE players ADD COLUMN IF NOT EXISTS lost_to_inactivity_doubles SMALLINT NOT NULL DEFAULT 0;
-- Best next-placed knockout qualifiers (migration 078)
ALTER TABLE events ADD COLUMN IF NOT EXISTS best_extra_qualifiers INT NOT NULL DEFAULT 0;
ALTER TABLE events ADD COLUMN IF NOT EXISTS knockout_fill_size INT NOT NULL DEFAULT 0;

-- Division relegation protection (single global row, see migration 079)
CREATE TABLE IF NOT EXISTS division_hold_settings (
    id TEXT PRIMARY KEY,
    protection_tournaments SMALLINT NOT NULL DEFAULT 2,
    relegation_buffer SMALLINT NOT NULL DEFAULT 40
);
INSERT INTO division_hold_settings (id) VALUES ('default') ON CONFLICT (id) DO NOTHING;

-- ID photo access log (migration 081)
CREATE TABLE IF NOT EXISTS id_access_log (
    id             TEXT PRIMARY KEY,
    admin_username TEXT NOT NULL,
    player_id      TEXT NOT NULL,
    action         TEXT NOT NULL,
    tournament_id  TEXT,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS id_access_log_player_idx ON id_access_log (player_id, created_at);

-- Login sessions (created by the server at startup if missing)
CREATE TABLE IF NOT EXISTS sessions (
    key        VARCHAR PRIMARY KEY,
    value      BYTEA NOT NULL,
    expires_at BIGINT NOT NULL
);

-- Teams, for team and doubles events
CREATE TABLE IF NOT EXISTS teams (
    id UUID PRIMARY KEY,
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    name TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS team_players (
    team_id UUID NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
    player_id UUID NOT NULL REFERENCES players(id) ON DELETE CASCADE,
    PRIMARY KEY (team_id, player_id)
);

-- Browser push notifications
CREATE TABLE IF NOT EXISTS push_subscriptions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    endpoint TEXT NOT NULL UNIQUE,
    p256dh TEXT NOT NULL,
    auth TEXT NOT NULL,
    user_agent TEXT,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

-- Columns added by migrations that this script had missed
ALTER TABLE players ADD COLUMN IF NOT EXISTS national_id TEXT DEFAULT '';
ALTER TABLE events ADD COLUMN IF NOT EXISTS losers_group_pass_count INT NOT NULL DEFAULT 0;
ALTER TABLE events ADD COLUMN IF NOT EXISTS team_format TEXT;
ALTER TABLE events ADD COLUMN IF NOT EXISTS winner_name TEXT DEFAULT '';
ALTER TABLE events ADD COLUMN IF NOT EXISTS num_tables INT NOT NULL DEFAULT 0;
ALTER TABLE events ADD COLUMN IF NOT EXISTS has_third_place_match BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE events ADD COLUMN IF NOT EXISTS knockout_brackets_count INT NOT NULL DEFAULT 1;
ALTER TABLE events ADD COLUMN IF NOT EXISTS metrics JSONB;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS division_id TEXT;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS round_number INT NOT NULL DEFAULT 1;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS team_match_id UUID REFERENCES matches(id) ON DELETE SET NULL;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS referee_id UUID REFERENCES players(id) ON DELETE SET NULL;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS table_number INT;
ALTER TABLE matches ADD COLUMN IF NOT EXISTS pin TEXT;
ALTER TABLE event_participants ADD COLUMN IF NOT EXISTS pin TEXT NOT NULL DEFAULT '0000';
ALTER TABLE group_participants ADD COLUMN IF NOT EXISTS position INT NOT NULL DEFAULT 0;
CREATE INDEX IF NOT EXISTS idx_matches_division_id ON matches(division_id);
CREATE INDEX IF NOT EXISTS idx_matches_team_match_id ON matches(team_match_id);

-- Indexes the migrations create
CREATE INDEX IF NOT EXISTS idx_event_participants_event_id ON event_participants (event_id);
CREATE INDEX IF NOT EXISTS idx_event_participants_player_id ON event_participants (player_id);
CREATE INDEX IF NOT EXISTS idx_events_tournament_id ON events (tournament_id);
CREATE INDEX IF NOT EXISTS idx_group_participants_group_id ON group_participants (group_id);
CREATE INDEX IF NOT EXISTS idx_group_participants_player_id ON group_participants (player_id);
CREATE INDEX IF NOT EXISTS idx_groups_event_id ON groups (event_id);
CREATE INDEX IF NOT EXISTS idx_match_sets_match_id ON match_sets (match_id);
CREATE INDEX IF NOT EXISTS idx_matches_pin ON matches (pin);
CREATE INDEX IF NOT EXISTS idx_matches_referee_id ON matches (referee_id);
CREATE INDEX IF NOT EXISTS idx_matches_status ON matches (status);
CREATE INDEX IF NOT EXISTS idx_matches_team_a_1 ON matches (team_a_player_1_id);
CREATE INDEX IF NOT EXISTS idx_matches_team_b_1 ON matches (team_b_player_1_id);
CREATE INDEX IF NOT EXISTS idx_matches_tourney_table_status ON matches (event_id, table_number);
CREATE INDEX IF NOT EXISTS idx_player_fname_trgm ON players USING gin (LOWER(first_name) gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_player_lname_trgm ON players USING gin (LOWER(last_name) gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_player_slname_trgm ON players USING gin (LOWER(second_last_name) gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_player_sname_trgm ON players USING gin (LOWER(second_name) gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_players_doubles_elo ON players (doubles_elo DESC);
CREATE INDEX IF NOT EXISTS idx_players_first_name ON players (first_name);
CREATE INDEX IF NOT EXISTS idx_players_last_name ON players (last_name);
CREATE INDEX IF NOT EXISTS idx_players_singles_elo ON players (singles_elo DESC);
CREATE INDEX IF NOT EXISTS idx_team_players_team_id ON team_players (team_id);
CREATE INDEX IF NOT EXISTS idx_teams_event_id ON teams (event_id);

-- 083: reject typos in matches.status / winner_team (NOT VALID: existing rows are not checked)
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

-- 084: perf indexes (see 084_perf_indexes.sql)
CREATE INDEX IF NOT EXISTS idx_matches_event_status_stage ON matches (event_id, status, stage);
CREATE INDEX IF NOT EXISTS idx_matches_in_progress ON matches (status) WHERE status = 'in_progress';
CREATE INDEX IF NOT EXISTS idx_players_claimed_not_null ON players (claimed_by_account_id) WHERE claimed_by_account_id IS NOT NULL;

-- 086: validate the 083 constraints (a fresh install has no rows, so this is trivially true)
ALTER TABLE matches VALIDATE CONSTRAINT matches_status_check;
ALTER TABLE matches VALIDATE CONSTRAINT matches_winner_team_check;

-- 089: idx_matches_event_id / idx_matches_tourn_id dropped (covered by idx_matches_event_status_stage)
DROP INDEX IF EXISTS idx_matches_event_id;
DROP INDEX IF EXISTS idx_matches_tourn_id;

-- Applied-migration ledger used by cmd/internal/migrate (086 and later).
-- A fresh install is at the latest schema, so record what this file includes.
CREATE TABLE IF NOT EXISTS schema_migrations (
    name       text PRIMARY KEY,
    applied_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO schema_migrations (name) VALUES
    ('086_validate_match_checks'),
    ('089_drop_redundant_match_indexes')
ON CONFLICT DO NOTHING;
