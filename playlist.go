package gomp

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Track is a single playable item inside a playlist.
type Track struct {
	ID       string
	Title    string
	Subtitle string
	Location string
	Tags     []string
	Meta     map[string]string
	StartAt  time.Duration
	Options  map[string]string
}

// DisplayTitle returns a stable title for the track.
func (t Track) DisplayTitle() string {
	if strings.TrimSpace(t.Title) != "" {
		return strings.TrimSpace(t.Title)
	}

	base := filepath.Base(strings.TrimSpace(t.Location))
	if base != "" && base != "." && base != string(filepath.Separator) {
		return base
	}

	return "Untitled track"
}

// Playlist is an ordered list of tracks.
type Playlist struct {
	Title       string
	Description string
	StartIndex  int
	Tracks      []Track
}

// Validate checks whether the playlist can be played.
func (p Playlist) Validate() error {
	if len(p.Tracks) == 0 {
		return fmt.Errorf("playlist has no tracks")
	}

	for index, track := range p.Tracks {
		if strings.TrimSpace(track.Location) == "" {
			return fmt.Errorf("playlist track %d has empty location", index)
		}
	}

	return nil
}

// NormalizedStartIndex clamps StartIndex into the valid track range.
func (p Playlist) NormalizedStartIndex() int {
	if len(p.Tracks) == 0 {
		return 0
	}
	if p.StartIndex < 0 {
		return 0
	}
	if p.StartIndex >= len(p.Tracks) {
		return len(p.Tracks) - 1
	}

	return p.StartIndex
}
