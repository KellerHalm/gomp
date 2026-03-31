package player

import "time"

// Media describes a single playback target.
type Media struct {
	Source  string
	Title   string
	StartAt time.Duration
	Options map[string]string
}

// DisplayTitle returns a stable title for the current media item.
func (m Media) DisplayTitle() string {
	if m.Title != "" {
		return m.Title
	}

	return m.Source
}
