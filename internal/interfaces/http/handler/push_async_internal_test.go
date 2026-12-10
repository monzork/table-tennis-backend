package handler

import (
	"context"
	"errors"
	"testing"
	"time"

	"table-tennis-backend/internal/application/notification"
	domain "table-tennis-backend/internal/domain/notification"
	webpushInfra "table-tennis-backend/internal/infrastructure/webpush"
)

type pushRepoStub struct {
	got  chan struct{}
	fail bool
}

func (r *pushRepoStub) Save(context.Context, *domain.PushSubscription) error { return nil }
func (r *pushRepoStub) GetAll(context.Context) ([]*domain.PushSubscription, error) {
	r.got <- struct{}{}
	if r.fail {
		return nil, errors.New("boom")
	}
	return nil, nil
}
func (r *pushRepoStub) DeleteByEndpoint(context.Context, string) error { return nil }

func TestSendPushAsync(t *testing.T) {
	for _, fail := range []bool{false, true} {
		repo := &pushRepoStub{got: make(chan struct{}, 1), fail: fail}
		uc := notification.NewBroadcastPushNotificationUseCase(repo, webpushInfra.NewSender("p", "k"))
		sendPushAsync(uc, notification.PushMessage{Title: "t"})
		select {
		case <-repo.got:
		case <-time.After(2 * time.Second):
			t.Fatal("the broadcast never ran")
		}
	}
}

func TestSendPushAsyncDropsWhenBusy(t *testing.T) {
	for range pushWorkers {
		pushSlots <- struct{}{}
	}
	defer func() {
		for range pushWorkers {
			<-pushSlots
		}
	}()
	repo := &pushRepoStub{got: make(chan struct{}, 1)}
	sendPushAsync(notification.NewBroadcastPushNotificationUseCase(repo, webpushInfra.NewSender("p", "k")), notification.PushMessage{})
	select {
	case <-repo.got:
		t.Fatal("a broadcast must be dropped when every slot is busy")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestCacheablePublicDetail(t *testing.T) {
	for _, tc := range []struct {
		status, search string
		want           bool
	}{
		{"all", "", true}, {"finished", "", true}, {"scheduled", "", true}, {"in_progress", "", true},
		{"all", "ana", false}, {"weird", "", false},
	} {
		if got := cacheablePublicDetail(tc.status, tc.search); got != tc.want {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
}
