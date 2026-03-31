package player

import "time"

// Status describes the lifecycle of the player.
type Status string

const (
	StatusIdle    Status = "idle"
	StatusOpening Status = "opening"
	StatusPlaying Status = "playing"
	StatusPaused  Status = "paused"
	StatusStopped Status = "stopped"
	StatusEnded   Status = "ended"
	StatusClosed  Status = "closed"
)

// State is a point-in-time snapshot of the player.
type State struct {
	Media     Media
	Status    Status
	Position  time.Duration
	Duration  time.Duration
	Volume    int
	Muted     bool
	Speed     float64
	Ready     bool
	Closed    bool
	LastError string
}

// Progress returns a normalized playback progress in the [0, 1] range.
func (s State) Progress() float64 {
	if s.Duration <= 0 {
		return 0
	}

	progress := float64(s.Position) / float64(s.Duration)
	if progress < 0 {
		return 0
	}
	if progress > 1 {
		return 1
	}

	return progress
}

// Playing reports whether playback is currently active.
func (s State) Playing() bool {
	return s.Status == StatusPlaying
}

// Paused reports whether playback is currently paused.
func (s State) Paused() bool {
	return s.Status == StatusPaused
}
