package bun

import (
	"context"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/player"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"golang.org/x/sync/errgroup"
)

// hydrateEvents batch-loads all relations (participants, teams, groups,
// matches, sets) for the given event base models in a small, fixed number
// of parallel queries, regardless of how many events are being loaded.
func (r *EventRepository) hydrateEvents(ctx context.Context, models []EventModel, deep bool) ([]*event.Event, error) {
	if len(models) == 0 {
		return nil, nil
	}

	// Collect all event IDs
	tournamentIDs := make([]uuid.UUID, len(models))
	for i, m := range models {
		tournamentIDs[i] = m.ID
	}

	// Use errgroup for concurrent loading
	eg, egCtx := errgroup.WithContext(ctx)

	var allPartModels []EventParticipantModel
	var allTeamModels []TeamModel
	var allTPModels []TeamPlayerModel

	var allGroupModels []GroupModel
	var allGPModels []GroupParticipantModel

	var matchModels []MatchModel
	var allSetModels []MatchSetModel

	eg.Go(func() error {
		return ExtractDB(ctx, r.db).NewSelect().Model(&allPartModels).Where("event_id IN (?)", bun.List(tournamentIDs)).Scan(egCtx)
	})

	eg.Go(func() error {
		err := ExtractDB(ctx, r.db).NewSelect().Model(&allTeamModels).Where("event_id IN (?)", bun.List(tournamentIDs)).Order("name ASC").Scan(egCtx)
		if err != nil {
			return err
		}
		if len(allTeamModels) > 0 {
			teamIDs := make([]uuid.UUID, len(allTeamModels))
			for i, tm := range allTeamModels {
				teamIDs[i] = tm.ID
			}
			return ExtractDB(ctx, r.db).NewSelect().Model(&allTPModels).Where("team_id IN (?)", bun.List(teamIDs)).Scan(egCtx)
		}
		return nil
	})

	eg.Go(func() error {
		err := ExtractDB(ctx, r.db).NewSelect().Model(&allGroupModels).Where("event_id IN (?)", bun.List(tournamentIDs)).Order("name ASC").Scan(egCtx)
		if err != nil {
			return err
		}
		if len(allGroupModels) > 0 {
			groupIDs := make([]uuid.UUID, len(allGroupModels))
			for i, gm := range allGroupModels {
				groupIDs[i] = gm.ID
			}
			return ExtractDB(ctx, r.db).NewSelect().Model(&allGPModels).Where("group_id IN (?)", bun.List(groupIDs)).Relation("Player").OrderExpr("position ASC").Scan(egCtx)
		}
		return nil
	})

	if deep {
		eg.Go(func() error {
			if len(tournamentIDs) > 0 {
				if err := ExtractDB(ctx, r.db).NewSelect().Model(&matchModels).Where("event_id IN (?)", bun.List(tournamentIDs)).Scan(egCtx); err != nil {
					return err
				}
				matchIDs := make([]uuid.UUID, len(matchModels))
				for i, mm := range matchModels {
					matchIDs[i] = mm.ID
				}
				if len(matchIDs) > 0 {
					return ExtractDB(ctx, r.db).NewSelect().Model(&allSetModels).Where("match_id IN (?)", bun.List(matchIDs)).Order("match_id", "set_number ASC").Scan(egCtx)
				}
			}
			return nil
		})
	}

	if err := eg.Wait(); err != nil {
		return nil, err
	}

	// Collect all player IDs needed
	playerIDSet := make(map[uuid.UUID]bool)
	for _, pt := range allPartModels {
		playerIDSet[pt.PlayerID] = true
	}
	for _, tp := range allTPModels {
		playerIDSet[tp.PlayerID] = true
	}

	// Batch-load all players
	playerIDs := make([]uuid.UUID, 0, len(playerIDSet))
	for pid := range playerIDSet {
		playerIDs = append(playerIDs, pid)
	}
	playerCache := make(map[uuid.UUID]*PlayerModel)
	if len(playerIDs) > 0 {
		var allPlayers []PlayerModel
		if err := ExtractDB(ctx, r.db).NewSelect().Model(&allPlayers).Where("id IN (?)", bun.List(playerIDs)).Scan(ctx); err != nil {
			return nil, err
		}
		for i := range allPlayers {
			playerCache[allPlayers[i].ID] = &allPlayers[i]
		}
	}

	toPlayer := modelToPlayer

	// Index participants by event
	partsByTournament := make(map[uuid.UUID][]EventParticipantModel)
	for _, pt := range allPartModels {
		partsByTournament[pt.EventID] = append(partsByTournament[pt.EventID], pt)
	}

	// Index teams by event and team players by team
	teamsByTournament := make(map[uuid.UUID][]TeamModel)
	for _, tm := range allTeamModels {
		teamsByTournament[tm.EventID] = append(teamsByTournament[tm.EventID], tm)
	}
	tpByTeam := make(map[uuid.UUID][]TeamPlayerModel)
	for _, tp := range allTPModels {
		tpByTeam[tp.TeamID] = append(tpByTeam[tp.TeamID], tp)
	}

	// For doubles/teams, build a reverse map per event: player ID → team ID.
	// It must be keyed by event: the same player is often on a team in
	// several events of one tournament (e.g. Women's Doubles and Mixed
	// Teams), and a single tournament-wide map let the last event loaded
	// win -- tagging the player's matches with another event's team, so the
	// board couldn't match them and kept showing played pairings as pending.
	playerToTeam := make(map[uuid.UUID]map[uuid.UUID]uuid.UUID)
	teamMap := make(map[uuid.UUID]*TeamModel)
	for _, tm := range allTeamModels {
		tmCopy := tm
		teamMap[tm.ID] = &tmCopy
		if playerToTeam[tm.EventID] == nil {
			playerToTeam[tm.EventID] = make(map[uuid.UUID]uuid.UUID)
		}
		for _, tp := range tpByTeam[tm.ID] {
			playerToTeam[tm.EventID][tp.PlayerID] = tm.ID
		}
	}

	matchesByTournament := make(map[uuid.UUID][]event.Match)
	if deep {
		setsByMatch := make(map[string][]MatchSetModel)
		for _, sm := range allSetModels {
			setsByMatch[sm.MatchID] = append(setsByMatch[sm.MatchID], sm)
		}

		for _, mm := range matchModels {
			wt := ""
			if mm.WinnerTeam != nil {
				wt = *mm.WinnerTeam
			}

			var sets []event.MatchSet
			for _, sm := range setsByMatch[mm.ID.String()] {
				sets = append(sets, event.MatchSet{
					Number: sm.SetNumber,
					ScoreA: sm.ScoreA,
					ScoreB: sm.ScoreB,
				})
			}

			teamAID := mm.TeamAPlayer1ID
			teamBID := mm.TeamBPlayer1ID
			// In tournaments, some events might be team type and some singles
			var tType string
			for _, tm := range models {
				if tm.ID == mm.EventID {
					tType = tm.Type
					break
				}
			}
			isTeamType := tType == "doubles" || tType == "mixed_doubles" || tType == "teams"

			if isTeamType && mm.TeamMatchID == nil {
				if tid, ok := playerToTeam[mm.EventID][mm.TeamAPlayer1ID]; ok {
					teamAID = tid
				}
				if tid, ok := playerToTeam[mm.EventID][mm.TeamBPlayer1ID]; ok {
					teamBID = tid
				}
			}

			teamAPlayer := &player.Player{ID: teamAID.String()}
			teamBPlayer := &player.Player{ID: teamBID.String()}
			if isTeamType {
				if tm, ok := teamMap[teamAID]; ok {
					teamAPlayer.FirstName = tm.Name
				} else if pm, ok := playerCache[teamAID]; ok {
					teamAPlayer.FirstName = pm.FirstName
					teamAPlayer.LastName = pm.LastName
					teamAPlayer.SinglesElo = pm.SinglesElo
					teamAPlayer.DoublesElo = pm.DoublesElo
				}
				if tm, ok := teamMap[teamBID]; ok {
					teamBPlayer.FirstName = tm.Name
				} else if pm, ok := playerCache[teamBID]; ok {
					teamBPlayer.FirstName = pm.FirstName
					teamBPlayer.LastName = pm.LastName
					teamBPlayer.SinglesElo = pm.SinglesElo
					teamBPlayer.DoublesElo = pm.DoublesElo
				}
			} else {
				if pm, ok := playerCache[teamAID]; ok {
					teamAPlayer.FirstName = pm.FirstName
					teamAPlayer.LastName = pm.LastName
					teamAPlayer.SinglesElo = pm.SinglesElo
					teamAPlayer.DoublesElo = pm.DoublesElo
				}
				if pm, ok := playerCache[teamBID]; ok {
					teamBPlayer.FirstName = pm.FirstName
					teamBPlayer.LastName = pm.LastName
					teamBPlayer.SinglesElo = pm.SinglesElo
					teamBPlayer.DoublesElo = pm.DoublesElo
				}
			}

			var teamMatchIDPtr *string
			if mm.TeamMatchID != nil {
				s := mm.TeamMatchID.String()
				teamMatchIDPtr = &s
			}

			var refereeIDPtr *string
			if mm.RefereeID != nil {
				s := mm.RefereeID.String()
				refereeIDPtr = &s
			}

			m := event.Match{
				ID:          mm.ID.String(),
				EventID:     mm.EventID.String(),
				MatchType:   mm.MatchType,
				Status:      mm.Status,
				IsForfeit:   mm.IsForfeit,
				WinnerTeam:  wt,
				TeamA:       []*player.Player{teamAPlayer},
				TeamB:       []*player.Player{teamBPlayer},
				Sets:        sets,
				TeamMatchID: teamMatchIDPtr,
				Stage:       mm.Stage,
				DivisionID:  mm.DivisionID,
				UpdatedAt:   mm.UpdatedAt,
				RefereeID:   refereeIDPtr,
				TableNumber: mm.TableNumber,
				Pin:         mm.Pin,
				RoundNumber: mm.RoundNumber,
				EloDeltaA:   mm.EloDeltaA,
				EloDeltaB:   mm.EloDeltaB,
			}

			// Doubles rubbers of a team match carry both partners per side.
			if mm.TeamMatchID != nil {
				if mm.TeamAPlayer2ID != nil {
					if p := partnerFromModel(playerCache[*mm.TeamAPlayer2ID]); p != nil {
						m.TeamA = append(m.TeamA, p)
					}
				}
				if mm.TeamBPlayer2ID != nil {
					if p := partnerFromModel(playerCache[*mm.TeamBPlayer2ID]); p != nil {
						m.TeamB = append(m.TeamB, p)
					}
				}
			}

			// Virtual set for parent team matches
			if mm.MatchType == "teams" && mm.TeamMatchID == nil {
				subWinsA, subWinsB := 0, 0
				for _, other := range matchModels {
					if other.TeamMatchID == nil || other.TeamMatchID.String() != mm.ID.String() {
						continue
					}
					if other.Status == "finished" && other.WinnerTeam != nil {
						if *other.WinnerTeam == "A" {
							subWinsA++
						} else if *other.WinnerTeam == "B" {
							subWinsB++
						}
					}
				}
				m.Sets = []event.MatchSet{{Number: 1, ScoreA: subWinsA, ScoreB: subWinsB}}
			}
			matchesByTournament[mm.EventID] = append(matchesByTournament[mm.EventID], m)
		}
	}

	// Index groups by event and group participants by group
	groupsByTournament := make(map[uuid.UUID][]GroupModel)
	for _, gm := range allGroupModels {
		groupsByTournament[gm.EventID] = append(groupsByTournament[gm.EventID], gm)
	}
	gpByGroup := make(map[uuid.UUID][]GroupParticipantModel)
	for _, gp := range allGPModels {
		gpByGroup[gp.GroupID] = append(gpByGroup[gp.GroupID], gp)
	}

	snapshotSinglesElo := make(map[uuid.UUID]map[uuid.UUID]int16)
	snapshotDoublesElo := make(map[uuid.UUID]map[uuid.UUID]int16)
	for _, pt := range allPartModels {
		if _, ok := snapshotSinglesElo[pt.EventID]; !ok {
			snapshotSinglesElo[pt.EventID] = make(map[uuid.UUID]int16)
			snapshotDoublesElo[pt.EventID] = make(map[uuid.UUID]int16)
		}
		if pt.EloBeforeSingles != nil {
			snapshotSinglesElo[pt.EventID][pt.PlayerID] = *pt.EloBeforeSingles
		} else if pm, ok := playerCache[pt.PlayerID]; ok {
			snapshotSinglesElo[pt.EventID][pt.PlayerID] = pm.SinglesElo
		}
		if pt.EloBeforeDoubles != nil {
			snapshotDoublesElo[pt.EventID][pt.PlayerID] = *pt.EloBeforeDoubles
		} else if pm, ok := playerCache[pt.PlayerID]; ok {
			snapshotDoublesElo[pt.EventID][pt.PlayerID] = pm.DoublesElo
		}
	}

	// Assemble events
	events := make([]*event.Event, len(models))
	for i, m := range models {
		var participantPlayers []*player.Player
		for _, pt := range partsByTournament[m.ID] {
			if pm, ok := playerCache[pt.PlayerID]; ok {
				p := toPlayer(pm)
				p.ApplyEntryHold(pt.DivisionFloor)
				if snapMap, ok := snapshotSinglesElo[m.ID]; ok {
					if snap, ok := snapMap[pt.PlayerID]; ok {
						p.SinglesElo = snap
					}
				}
				if snapMap, ok := snapshotDoublesElo[m.ID]; ok {
					if snap, ok := snapMap[pt.PlayerID]; ok {
						p.DoublesElo = snap
					}
				}
				participantPlayers = append(participantPlayers, p)
			}
		}

		var teams []*event.Team
		for _, tm := range teamsByTournament[m.ID] {
			var teamPlayers []*player.Player
			for _, tp := range tpByTeam[tm.ID] {
				if pm, ok := playerCache[tp.PlayerID]; ok {
					p := toPlayer(pm)
					if snapMap, ok := snapshotSinglesElo[m.ID]; ok {
						if snap, ok := snapMap[tp.PlayerID]; ok {
							p.SinglesElo = snap
						}
					}
					if snapMap, ok := snapshotDoublesElo[m.ID]; ok {
						if snap, ok := snapMap[tp.PlayerID]; ok {
							p.DoublesElo = snap
						}
					}
					teamPlayers = append(teamPlayers, p)
				}
			}
			teams = append(teams, &event.Team{
				ID:      tm.ID.String(),
				EventID: tm.EventID.String(),
				Name:    tm.Name,
				Players: teamPlayers,
			})
		}

		// Index teams by ID for doubles/teams group participants
		teamMapDomain := make(map[uuid.UUID]*event.Team)
		for _, tm := range teams {
			uid, _ := uuid.Parse(tm.ID)
			teamMapDomain[uid] = tm
		}

		var groups []event.Group
		isTeamType := m.Type == "doubles" || m.Type == "mixed_doubles" || m.Type == "teams"
		for _, gm := range groupsByTournament[m.ID] {
			var groupPlayers []*player.Player
			for _, gp := range gpByGroup[gm.ID] {
				if gp.Player != nil {
					p := toPlayer(gp.Player)
					if snapMap, ok := snapshotSinglesElo[m.ID]; ok {
						if snap, ok := snapMap[gp.PlayerID]; ok {
							p.SinglesElo = snap
						}
					}
					if snapMap, ok := snapshotDoublesElo[m.ID]; ok {
						if snap, ok := snapMap[gp.PlayerID]; ok {
							p.DoublesElo = snap
						}
					}
					groupPlayers = append(groupPlayers, p)
				} else if isTeamType {
					if tm, ok := teamMapDomain[gp.PlayerID]; ok {
						avgElo := int16(1000)
						tps := tm.Players
						if len(tps) > 0 {
							sum := int32(0)
							for _, tp := range tps {
								tpUID := uuid.MustParse(tp.ID)
								if m.Type == "doubles" || m.Type == "mixed_doubles" {
									if snapMap, ok := snapshotDoublesElo[m.ID]; ok {
										if e, ok := snapMap[tpUID]; ok {
											sum += int32(e)
										} else {
											sum += int32(tp.DoublesElo)
										}
									} else {
										sum += int32(tp.DoublesElo)
									}
								} else {
									if snapMap, ok := snapshotSinglesElo[m.ID]; ok {
										if e, ok := snapMap[tpUID]; ok {
											sum += int32(e)
										} else {
											sum += int32(tp.SinglesElo)
										}
									} else {
										sum += int32(tp.SinglesElo)
									}
								}
							}
							avgElo = int16(sum / int32(len(tps)))
						}
						groupPlayers = append(groupPlayers, &player.Player{
							ID:         tm.ID,
							FirstName:  tm.Name,
							LastName:   "",
							SinglesElo: avgElo,
							DoublesElo: avgElo,
						})
					}
				}
			}
			groups = append(groups, event.Group{
				ID:      gm.ID.String(),
				Name:    gm.Name,
				Players: groupPlayers,
			})
		}

		var tournamentIDPtr *string
		if m.TournamentID != nil {
			s := m.TournamentID.String()
			tournamentIDPtr = &s
		}

		matches := matchesByTournament[m.ID]
		if matches == nil {
			matches = []event.Match{}
		}

		sRules := make([]event.StageRule, len(m.StageRules))
		for idx, srm := range m.StageRules {
			sRules[idx] = stageRuleToDomain(srm)
		}

		events[i] = &event.Event{
			ID:     m.ID.String(),
			Name:   m.Name,
			Type:   m.Type,
			Format: m.Format,

			Status:               m.Status,
			EventCategory:        m.EventCategory,
			AgeCategory:          m.AgeCategory,
			StartDate:            m.StartDate,
			EndDate:              m.EndDate,
			GroupCount:           m.GroupCount,
			GroupPassCount:       m.GroupPassCount,
			LosersGroupPassCount: m.LosersGroupPassCount,
			BestExtraQualifiers:  m.BestExtraQualifiers,
			KnockoutFillSize:     m.KnockoutFillSize,
			RegistrationOpen:     m.RegistrationOpen,
			TournamentID:         tournamentIDPtr,
			SkipElo:              m.SkipElo,
			WinnerName:           m.WinnerName,
			Participants:         participantPlayers,
			Groups:               groups,
			Rules:                []event.Rule{},
			StageRules:           sRules,
			Matches:              matches,
			Teams:                teams,
			TeamFormat:           m.TeamFormat,
			NumTables:            m.NumTables,
			HasThirdPlaceMatch:   m.HasThirdPlaceMatch,
			Metrics:              m.Metrics,
			ManualSeedingLocked:  m.ManualSeedingLocked,
			SkipDivisionSplit:    m.SkipDivisionSplit,
			UseGenderDivisions:   m.UseGenderDivisions,
		}
	}
	return events, nil
}

// partnerFromModel converts a doubles partner row to a domain player; nil when absent.
func partnerFromModel(pm *PlayerModel) *player.Player {
	if pm == nil {
		return nil
	}
	return &player.Player{ID: pm.ID.String(), FirstName: pm.FirstName, LastName: pm.LastName, SinglesElo: pm.SinglesElo, DoublesElo: pm.DoublesElo}
}
