-- Who viewed or exported which player's ID photos. No foreign key: entries outlive the player.
CREATE TABLE IF NOT EXISTS id_access_log (
    id             TEXT PRIMARY KEY,
    admin_username TEXT NOT NULL,
    player_id      TEXT NOT NULL,
    action         TEXT NOT NULL,
    tournament_id  TEXT,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS id_access_log_player_idx ON id_access_log (player_id, created_at);
