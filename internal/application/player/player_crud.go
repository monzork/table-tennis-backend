package player

import (
	"context"
	"log/slog"
	"table-tennis-backend/internal/domain/player"
	"time"
)

type GetPlayerByIDUseCase struct {
	repo player.Repository
}

func NewGetPlayerByIDUseCase(repo player.Repository) *GetPlayerByIDUseCase {
	return &GetPlayerByIDUseCase{repo: repo}
}

func (uc *GetPlayerByIDUseCase) Execute(ctx context.Context, idStr string) (*player.Player, error) {
	return uc.repo.GetById(ctx, idStr)
}

// removePhoto deletes a no-longer-referenced ID photo. The database change has
// already happened, so a failure is logged rather than returned.
func removePhoto(ctx context.Context, photos player.PhotoRemover, path string) {
	if photos == nil || path == "" {
		return
	}
	if err := photos.Delete(ctx, path); err != nil {
		slog.Error("orphaned ID photo: delete failed", "path", path, "err", err)
	}
}

type UpdatePlayerUseCase struct {
	repo   player.Repository
	photos player.PhotoRemover // nil when storage isn't configured
}

func (uc *UpdatePlayerUseCase) WithPhotoRemover(r player.PhotoRemover) *UpdatePlayerUseCase {
	uc.photos = r
	return uc
}

func NewUpdatePlayerUseCase(repo player.Repository) *UpdatePlayerUseCase {
	return &UpdatePlayerUseCase{repo: repo}
}

func (uc *UpdatePlayerUseCase) Execute(ctx context.Context, idStr, firstName, secondName, lastName, secondLastName, birthdate, gender, country, department, whatsAppNumber, nationalID, idFrontURL, idBackURL string, singlesElo, doublesElo int16) (*player.Player, error) {
	p, err := uc.repo.GetById(ctx, idStr)
	if err != nil {
		return nil, err
	}

	if firstName != "" {
		p.FirstName = firstName
	}
	if secondName != "" {
		p.SecondName = secondName
	}
	if lastName != "" {
		p.LastName = lastName
	}
	if secondLastName != "" {
		p.SecondLastName = secondLastName
	}
	if birthdate != "" {
		if bd, err := time.Parse("2006-01-02", birthdate); err == nil {
			p.Birthdate = bd
		}
	}
	if gender != "" {
		p.Gender = gender
	}
	if country != "" {
		p.Country = country
	}
	if department != "" {
		p.Department = department
	}
	if whatsAppNumber != "" {
		p.WhatsAppNumber = whatsAppNumber
	}
	if nationalID != "" {
		p.NationalID = nationalID
	}
	oldFront, oldBack := p.IDFrontPath, p.IDBackPath
	if idFrontURL != "" {
		p.IDFrontPath = idFrontURL
	}
	if idBackURL != "" {
		p.IDBackPath = idBackURL
	}

	p.UpdateSinglesElo(singlesElo)
	p.UpdateDoublesElo(doublesElo)

	if err := uc.repo.Save(ctx, p); err != nil {
		return p, err
	}
	if p.IDFrontPath != oldFront {
		removePhoto(ctx, uc.photos, oldFront)
	}
	if p.IDBackPath != oldBack {
		removePhoto(ctx, uc.photos, oldBack)
	}
	return p, nil
}

// SetPlayerInactiveUseCase lets an admin manually flip a player's Inactive
// flag from the edit-player form -- the same flag the tournament-inactivity-
// decay pass (application/tournament.ApplyInactivityDecayUseCase) sets
// automatically, so a manual deactivation here is undone the moment the
// player is next enrolled into any event, just like an automatic one.
type SetPlayerInactiveUseCase struct {
	repo player.Repository
}

func NewSetPlayerInactiveUseCase(repo player.Repository) *SetPlayerInactiveUseCase {
	return &SetPlayerInactiveUseCase{repo: repo}
}

func (uc *SetPlayerInactiveUseCase) Execute(ctx context.Context, idStr string, inactive bool) (*player.Player, error) {
	p, err := uc.repo.GetById(ctx, idStr)
	if err != nil {
		return nil, err
	}
	p.Inactive = inactive
	if err := uc.repo.Save(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

type DeletePlayerUseCase struct {
	repo   player.Repository
	photos player.PhotoRemover // nil when storage isn't configured
}

func (uc *DeletePlayerUseCase) WithPhotoRemover(r player.PhotoRemover) *DeletePlayerUseCase {
	uc.photos = r
	return uc
}

func NewDeletePlayerUseCase(repo player.Repository) *DeletePlayerUseCase {
	return &DeletePlayerUseCase{repo: repo}
}

func (uc *DeletePlayerUseCase) Execute(ctx context.Context, idStr string) error {
	var front, back string
	if uc.photos != nil {
		p, err := uc.repo.GetById(ctx, idStr)
		if err != nil {
			return err
		}
		front, back = p.IDFrontPath, p.IDBackPath
	}
	if err := uc.repo.Delete(ctx, idStr); err != nil {
		return err
	}
	removePhoto(ctx, uc.photos, front)
	removePhoto(ctx, uc.photos, back)
	return nil
}

type SearchPlayersUseCase struct {
	repo player.Repository
}

func NewSearchPlayersUseCase(repo player.Repository) *SearchPlayersUseCase {
	return &SearchPlayersUseCase{repo: repo}
}

func (uc *SearchPlayersUseCase) Execute(ctx context.Context, query string) ([]*player.Player, error) {
	return uc.repo.Search(ctx, query)
}

type SearchPlayersForSelectionUseCase struct {
	repo player.Repository
}

func NewSearchPlayersForSelectionUseCase(repo player.Repository) *SearchPlayersForSelectionUseCase {
	return &SearchPlayersForSelectionUseCase{repo: repo}
}

func (uc *SearchPlayersForSelectionUseCase) Execute(ctx context.Context, query, gender string) ([]*player.Player, error) {
	return uc.repo.SearchForSelection(ctx, query, gender)
}
