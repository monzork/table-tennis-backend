-- One-time data fix: in the I Grand Prix, the LAST game of Yandel vs Durand was
-- recorded with its scores swapped, so the wrong player was credited with the
-- match. Swap that game's scores and flip the winner.
--
-- Guarded: it aborts (the whole migration rolls back) unless exactly one
-- finished, non-forfeit singles match matches, the swap really flips the
-- winner, and the winner's bracket slot can still be corrected.
--
-- NOT handled here: Elo. The event is finished, so ratings and per-match
-- deltas were already committed with the wrong winner. After this runs, press
-- "Recalculate Elo" on the event in the admin UI.
CREATE TABLE IF NOT EXISTS data_fixes (
    name       text PRIMARY KEY,
    applied_at timestamptz NOT NULL DEFAULT now()
);

DO $$
DECLARE
    v_match      matches%ROWTYPE;
    v_ids        uuid[];
    v_last_set   int;
    v_wins_a     int;
    v_wins_b     int;
    v_new_winner text;
    v_old_winner text;
    v_next       matches%ROWTYPE;
    v_new_player uuid;
    v_old_player uuid;
BEGIN
    -- A swap is its own inverse, so a rerun would silently undo the fix.
    IF EXISTS (SELECT 1 FROM data_fixes WHERE name = '080_fix_grand_prix_yandel_durand') THEN
        RAISE NOTICE 'already applied, skipping';
        RETURN;
    END IF;

    SELECT array_agg(m.id) INTO v_ids
    FROM matches m
    JOIN events e      ON e.id = m.event_id
    JOIN tournaments t ON t.id = e.tournament_id
    JOIN players pa    ON pa.id = m.team_a_player_1_id
    JOIN players pb    ON pb.id = m.team_b_player_1_id
    WHERE t.name ~* '^\s*I\s+Grand\s+Prix'
      AND m.match_type = 'singles'
      AND m.status = 'finished'
      AND NOT m.is_forfeit
      AND m.team_match_id IS NULL
      AND (
            (concat_ws(' ', pa.first_name, pa.second_name, pa.last_name, pa.second_last_name) ILIKE '%yandel%'
         AND concat_ws(' ', pb.first_name, pb.second_name, pb.last_name, pb.second_last_name) ILIKE '%durand%')
         OR (concat_ws(' ', pb.first_name, pb.second_name, pb.last_name, pb.second_last_name) ILIKE '%yandel%'
         AND concat_ws(' ', pa.first_name, pa.second_name, pa.last_name, pa.second_last_name) ILIKE '%durand%')
      );

    IF v_ids IS NULL OR array_length(v_ids, 1) <> 1 THEN
        RAISE EXCEPTION 'expected exactly 1 Yandel vs Durand match in the I Grand Prix, found % (ids: %)',
            COALESCE(array_length(v_ids, 1), 0), v_ids;
    END IF;

    SELECT * INTO v_match FROM matches WHERE id = v_ids[1] FOR UPDATE;
    v_old_winner := v_match.winner_team;

    SELECT max(set_number) INTO v_last_set FROM match_sets WHERE match_id = v_match.id;
    IF v_last_set IS NULL THEN
        RAISE EXCEPTION 'match % has no sets', v_match.id;
    END IF;

    -- The recorded winner must agree with the recorded sets before the fix...
    SELECT count(*) FILTER (WHERE score_a > score_b), count(*) FILTER (WHERE score_b > score_a)
      INTO v_wins_a, v_wins_b FROM match_sets WHERE match_id = v_match.id;
    IF (CASE WHEN v_wins_a > v_wins_b THEN 'A' ELSE 'B' END) IS DISTINCT FROM v_old_winner THEN
        RAISE EXCEPTION 'match % winner % does not match its sets (%-%); refusing to guess',
            v_match.id, v_old_winner, v_wins_a, v_wins_b;
    END IF;

    UPDATE match_sets SET score_a = score_b, score_b = score_a
    WHERE match_id = v_match.id AND set_number = v_last_set;

    -- ...and the swapped sets must give the other player the win.
    SELECT count(*) FILTER (WHERE score_a > score_b), count(*) FILTER (WHERE score_b > score_a)
      INTO v_wins_a, v_wins_b FROM match_sets WHERE match_id = v_match.id;
    v_new_winner := CASE WHEN v_wins_a > v_wins_b THEN 'A' WHEN v_wins_b > v_wins_a THEN 'B' END;
    IF v_new_winner IS NULL OR v_new_winner = v_old_winner THEN
        RAISE EXCEPTION 'swapping the last game of match % does not flip the winner (now %-%); aborting',
            v_match.id, v_wins_a, v_wins_b;
    END IF;

    UPDATE matches SET winner_team = v_new_winner, updated_at = now() WHERE id = v_match.id;

    -- Correct the winner's bracket slot if the next match hasn't started.
    IF v_match.next_match_id IS NOT NULL THEN
        SELECT * INTO v_next FROM matches WHERE id = v_match.next_match_id::uuid FOR UPDATE;
        v_old_player := CASE WHEN v_old_winner = 'A' THEN v_match.team_a_player_1_id ELSE v_match.team_b_player_1_id END;
        v_new_player := CASE WHEN v_new_winner = 'A' THEN v_match.team_a_player_1_id ELSE v_match.team_b_player_1_id END;

        IF v_next.status NOT IN ('scheduled') THEN
            RAISE EXCEPTION 'next match % is already % - fix the bracket by hand', v_next.id, v_next.status;
        END IF;

        IF v_match.next_match_slot = 'A' AND v_next.team_a_player_1_id = v_old_player THEN
            UPDATE matches SET team_a_player_1_id = v_new_player WHERE id = v_next.id;
        ELSIF v_match.next_match_slot <> 'A' AND v_next.team_b_player_1_id = v_old_player THEN
            UPDATE matches SET team_b_player_1_id = v_new_player WHERE id = v_next.id;
        END IF;
    END IF;

    INSERT INTO data_fixes (name) VALUES ('080_fix_grand_prix_yandel_durand');

    RAISE NOTICE 'fixed match %: winner % -> %, last game (set %) scores swapped',
        v_match.id, v_old_winner, v_new_winner, v_last_set;
END $$;
