package event

import (
	"context"
	"errors"
	"testing"

	subEventDomain "table-tennis-backend/internal/domain/event"
	playerDomain "table-tennis-backend/internal/domain/player"
	singleTournamentDomain "table-tennis-backend/internal/domain/tournament"
)

type fakeAccessLog struct {
	entries []playerDomain.IDAccess
	err     error
}

func (f *fakeAccessLog) Record(_ context.Context, e []playerDomain.IDAccess) error {
	f.entries = append(f.entries, e...)
	return f.err
}

func TestExportEventPdfRecordsIDPhotoAccess(t *testing.T) {
	withPhoto := &playerDomain.Player{ID: "p1", IDFrontPath: "f"}
	repo := newMockSingleTournamentRepo()
	repo.tournaments["e1"] = &singleTournamentDomain.Tournament{ID: "e1", IncludeIDPhotosInReport: true, Events: []*subEventDomain.Event{
		{ID: "a", Participants: []*playerDomain.Player{withPhoto, {ID: "p2"}}},
		{ID: "b", Participants: []*playerDomain.Player{withPhoto}},
	}}
	log := &fakeAccessLog{}
	uc := NewExportEventPdfUseCase(repo, newMockRepo(), &mockDivisionRepo{}, &mockPdfGenerator{eventReportBytes: []byte("pdf")}).WithIDAccessLog(log)

	if _, err := uc.Execute(playerDomain.WithActor(context.Background(), "boss"), "e1", "es"); err != nil {
		t.Fatal(err)
	}
	want := playerDomain.IDAccess{AdminUsername: "boss", PlayerID: "p1", Action: playerDomain.IDAccessExport, TournamentID: "e1"}
	if len(log.entries) != 1 || log.entries[0] != want {
		t.Errorf("entries = %+v", log.entries)
	}

	log.err = errors.New("db down")
	if data, err := uc.Execute(context.Background(), "e1", "es"); err == nil || data != nil {
		t.Error("export must fail when it can't be logged")
	}
}
