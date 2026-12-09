package event

import (
	"context"
	"errors"
	"testing"

	eventdomain "table-tennis-backend/internal/domain/event"
)

type failingDeltas struct{ *mockMatchRepo }

func (failingDeltas) UpdateEloDeltas(context.Context, []eventdomain.EloDeltaUpdate) error {
	return errors.New("database down")
}

func TestRateEventReportsAFailedSave(t *testing.T) {
	changes, err := rateEvent(context.Background(), newMockRepo(), failingDeltas{&mockMatchRepo{}}, &mockDivisionRepo{}, &eventdomain.Event{ID: "e"}, nil)
	if err == nil || changes != nil {
		t.Fatalf("got changes %v, err %v: a failed save must stop the rating", changes, err)
	}
}
