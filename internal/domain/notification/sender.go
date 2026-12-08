package notification

// Sender delivers one push message. gone reports that the subscription no
// longer exists and should be forgotten.
type Sender interface {
	Send(sub PushSubscription, payload []byte) (gone bool, err error)
}
