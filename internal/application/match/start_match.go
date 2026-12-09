package match

import (
	"context"

	"table-tennis-backend/internal/domain/errs"

	"table-tennis-backend/internal/domain/event"
	"table-tennis-backend/internal/domain/tournament"
)

type StartMatchUseCase struct {
	matchRepo      event.MatchRepository
	eventRepo      event.Repository
	tournamentRepo tournament.Repository
	createUC       *CreateMatchUseCase
}

func NewStartMatchUseCase(matchRepo event.MatchRepository, eventRepo event.Repository, tournamentRepo tournament.Repository, createUC *CreateMatchUseCase) *StartMatchUseCase {
	return &StartMatchUseCase{
		matchRepo:      matchRepo,
		eventRepo:      eventRepo,
		tournamentRepo: tournamentRepo,
		createUC:       createUC,
	}
}

// StartMatch assigns a table (if not provided) and starts the match.
func (uc *StartMatchUseCase) Execute(ctx context.Context, cmd event.StartMatchCommand) (*event.StartMatchResult, error) {
	m, err := uc.matchRepo.GetByID(ctx, cmd.MatchID)
	if err != nil {
		return nil, errs.NotFound("Match not found")
	}
	// Restarting would reopen a recorded result; the admin resets it instead.
	if m.Status == event.StatusFinished {
		return nil, errs.Invalid("match is already finished")
	}

	t, err := uc.eventRepo.GetMeta(ctx, m.EventID)
	if err != nil {
		return nil, err
	}

	// Manual override
	if cmd.TableNumber != nil {
		isOccupied, _ := uc.matchRepo.IsTableOccupiedByOtherMatch(ctx, m.ID, *cmd.TableNumber)
		if isOccupied {
			return nil, event.ErrTableOccupied
		}
		m.TableNumber = cmd.TableNumber
	}

	// Auto-assign table logic if missing
	if m.TableNumber == nil {
		var tournamentNumTables int
		if t.TournamentID != nil {
			tournamentNumTables, _ = uc.eventRepo.GetTournamentNumTables(ctx, *t.TournamentID)
		}

		totalTables := 4
		if t.NumTables > 0 {
			totalTables = t.NumTables
		}
		if tournamentNumTables > 0 {
			totalTables = tournamentNumTables
		}

		occupiedList := OccupiedTables(ctx, uc.matchRepo, t)

		occupiedMap := make(map[int]bool)
		for _, num := range occupiedList {
			occupiedMap[num] = true
		}

		var availableTables []int
		for i := 1; i <= totalTables; i++ {
			if !occupiedMap[i] {
				availableTables = append(availableTables, i)
			}
		}

		if len(availableTables) == 0 {
			return nil, event.ErrTableOccupied
		}

		assignedTable := availableTables[0]

		priorityFound := false
		if m.DivisionID != "" && t.TournamentID != nil {
			// Fetch the parent grand tournament to get table priorities
			if grandTourney, err := uc.tournamentRepo.GetByIDDeep(ctx, *t.TournamentID); err == nil {
				for _, pTable := range grandTourney.TablePriorityFor(m.DivisionID) {
					if !occupiedMap[pTable] {
						assignedTable = pTable
						priorityFound = true
						break
					}
				}
			}
		}

		// Fallback to highest available if no priority match found
		if !priorityFound {
			if t.HighPriority(m.Stage) {
				if !occupiedMap[1] {
					assignedTable = 1
				} else if !occupiedMap[2] && totalTables >= 2 {
					assignedTable = 2
				} else {
					assignedTable = availableTables[0]
				}
			} else {
				found := false
				for _, tbl := range availableTables {
					if tbl >= 3 {
						if !found || tbl > assignedTable {
							assignedTable = tbl
							found = true
						}
					}
				}
				if !found {
					if !occupiedMap[2] && totalTables >= 2 {
						assignedTable = 2
					} else if !occupiedMap[1] {
						assignedTable = 1
					} else {
						assignedTable = availableTables[0]
					}
				}
			}
		}

		m.TableNumber = &assignedTable
	}

	m.Status = event.StatusInProgress
	err = uc.matchRepo.Save(ctx, m)
	if err != nil {
		return nil, err
	}

	pAName, pBName := "TBD", "TBD"
	if len(m.TeamA) > 0 {
		pAName = m.TeamA[0].FullName()
	}
	if len(m.TeamB) > 0 {
		pBName = m.TeamB[0].FullName()
	}
	tableNumber := 0
	if m.TableNumber != nil {
		tableNumber = *m.TableNumber
	}

	return &event.StartMatchResult{
		TableNumber: tableNumber,
		Pin:         m.Pin,
		PlayerAName: pAName,
		PlayerBName: pBName,
	}, nil
}

// MoveTable puts a match in progress on another table, refusing one that another
// match in progress already has.
func (uc *StartMatchUseCase) MoveTable(ctx context.Context, matchID string, table int) (eventID string, err error) {
	m, err := uc.matchRepo.GetByID(ctx, matchID)
	if err != nil {
		return "", errs.NotFound("Match not found")
	}
	if m.Status != event.StatusInProgress {
		return "", errs.Invalid("only a match in progress can change table")
	}
	if table < 1 {
		return "", errs.Invalid("table number must be at least 1")
	}
	if taken, _ := uc.matchRepo.IsTableOccupiedByOtherMatch(ctx, m.ID, table); taken {
		return "", event.ErrTableOccupied
	}
	return m.EventID, uc.matchRepo.UpdateMetadata(ctx, m.ID, m.RefereeID, &table)
}
