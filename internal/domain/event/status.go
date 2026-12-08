package event

// Status is where a match or an event stands. Events use only InProgress and
// Finished.
type Status string

const (
	StatusScheduled     Status = "scheduled"
	StatusInProgress    Status = "in_progress"
	StatusFinished      Status = "finished"
	StatusDoubleForfeit Status = "double_forfeit"
)
