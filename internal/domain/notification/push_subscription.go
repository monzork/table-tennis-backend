package notification

import (
	"context"
	"net/url"
	"strings"
	"time"
)

type PushSubscription struct {
	ID        string
	Endpoint  string
	P256dh    string
	Auth      string
	UserAgent string
	CreatedAt time.Time
}

type PushSubscriptionRepository interface {
	Save(ctx context.Context, sub *PushSubscription) error
	GetAll(ctx context.Context) ([]*PushSubscription, error)
	DeleteByEndpoint(ctx context.Context, endpoint string) error
}

// pushServiceHosts are the browsers' push services. The server POSTs to every
// stored endpoint, so an endpoint outside these hosts would let anyone make it
// call arbitrary (including internal) URLs.
var pushServiceHosts = []string{
	"fcm.googleapis.com",        // Chrome, Edge, Opera, Brave
	"push.services.mozilla.com", // Firefox (updates.push.services.mozilla.com)
	"push.apple.com",            // Safari (web.push.apple.com)
	"notify.windows.com",        // legacy Edge (*.notify.windows.com)
	"android.googleapis.com",    // legacy Chrome GCM
}

// ValidEndpoint reports whether endpoint is an https URL on a known push service.
func ValidEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Port() != "" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range pushServiceHosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}
