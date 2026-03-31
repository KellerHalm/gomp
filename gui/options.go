package gui

import (
	"github.com/KellerHalm/gomp"
	"github.com/KellerHalm/gomp/player"
	playermpv "github.com/KellerHalm/gomp/player/mpv"
)

// Options configures the GUI app.
type Options struct {
	AppID     string
	Title     string
	Playlist  gomp.Playlist
	Media     player.Media
	MPVConfig playermpv.Config
	Settings  Settings
}
