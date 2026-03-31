package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/KellerHalm/gomp"
	"github.com/KellerHalm/gomp/gui"
	"github.com/KellerHalm/gomp/player"
	playermpv "github.com/KellerHalm/gomp/player/mpv"
)

func main() {
	title := flag.String("title", "", "window title or playlist title")
	videoOutput := flag.String("vo", "", "mpv video output")
	audioOutput := flag.String("ao", "", "mpv audio output")
	mpvBinary := flag.String("mpv", "", "path to mpv executable")
	useUserConfig := flag.Bool("user-config", false, "allow mpv to read user config")
	forceWindow := flag.Bool("force-window", true, "force native mpv video window")
	keepOpen := flag.Bool("keep-open", false, "keep video window open after playback ends")
	flag.Parse()

	if flag.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "usage: gomp-gui [flags] <media-path-or-url> [more-media...]")
		flag.PrintDefaults()
		os.Exit(2)
	}

	sources := flag.Args()
	playlist := gomp.Playlist{Title: strings.TrimSpace(*title)}
	if playlist.Title == "" {
		playlist.Title = "GUI Playlist"
	}
	for _, source := range sources {
		playlist.Tracks = append(playlist.Tracks, gomp.Track{
			Location: source,
			Title:    filepath.Base(source),
		})
	}
	if len(playlist.Tracks) == 1 && strings.TrimSpace(*title) != "" {
		playlist.Tracks[0].Title = strings.TrimSpace(*title)
	}

	media := player.Media{}
	if len(playlist.Tracks) == 1 {
		media = player.Media{
			Source: playlist.Tracks[0].Location,
			Title:  playlist.Tracks[0].DisplayTitle(),
		}
	}

	if err := gui.Run(context.Background(), gui.Options{
		Title:    firstNonEmpty(strings.TrimSpace(*title), "Gomp GUI"),
		Playlist: playlist,
		Media:    media,
		MPVConfig: playermpv.Config{
			Binary:        strings.TrimSpace(*mpvBinary),
			VideoOutput:   strings.TrimSpace(*videoOutput),
			AudioOutput:   strings.TrimSpace(*audioOutput),
			UseUserConfig: *useUserConfig,
			ForceWindow:   *forceWindow,
			KeepOpen:      *keepOpen,
		},
	}); err != nil {
		fmt.Fprintf(os.Stderr, "run gui: %v\n", err)
		os.Exit(1)
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
