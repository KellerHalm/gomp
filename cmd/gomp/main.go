package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/KellerHalm/gomp"
	"github.com/KellerHalm/gomp/player"
	"github.com/KellerHalm/gomp/player/mpv"
	"github.com/KellerHalm/gomp/tui"
)

type multiFlag []string

func (m *multiFlag) String() string {
	return fmt.Sprintf("%v", []string(*m))
}

func (m *multiFlag) Set(value string) error {
	*m = append(*m, value)
	return nil
}

func main() {
	var extraArgs multiFlag
	title := flag.String("title", "", "override media title in the TUI and mpv, or the playlist title when multiple inputs are provided")
	videoOutput := flag.String("vo", "", "mpv video output, for example gpu, tct or kitty")
	audioOutput := flag.String("ao", "", "mpv audio output")
	useUserConfig := flag.Bool("user-config", false, "allow mpv to read the local user config")
	startAt := flag.Duration("start", 0, "start playback at a given offset, for example 90s")
	startIndex := flag.Int("start-index", 0, "playlist start index when multiple media inputs are provided")
	noAltScreen := flag.Bool("no-alt-screen", false, "disable the alternate terminal screen")
	flag.Var(&extraArgs, "mpv-arg", "additional argument passed directly to mpv; repeatable")
	flag.Parse()

	if flag.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "usage: gomp [flags] <media-path-or-url> [more-media...]")
		flag.PrintDefaults()
		os.Exit(2)
	}

	sources := flag.Args()
	media := player.Media{}
	playlist := gomp.Playlist{}
	if len(sources) == 1 {
		media = player.Media{
			Source:  sources[0],
			Title:   *title,
			StartAt: *startAt,
		}
	} else {
		playlist = gomp.Playlist{
			Title:      strings.TrimSpace(*title),
			StartIndex: *startIndex,
			Tracks:     make([]gomp.Track, 0, len(sources)),
		}
		if playlist.Title == "" {
			playlist.Title = "CLI Playlist"
		}
		for _, source := range sources {
			playlist.Tracks = append(playlist.Tracks, gomp.Track{
				Location: source,
				Title:    filepath.Base(source),
			})
		}
	}

	controller, err := mpv.New(context.Background(), mpv.Config{
		VideoOutput:   *videoOutput,
		AudioOutput:   *audioOutput,
		UseUserConfig: *useUserConfig,
		ExtraArgs:     []string(extraArgs),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "create mpv backend: %v\n", err)
		os.Exit(1)
	}
	defer controller.Close()

	if err := tui.Run(context.Background(), tui.Options{
		Player:          controller,
		Media:           media,
		Playlist:        playlist,
		AlternateScreen: !*noAltScreen,
		RefreshInterval: 200 * time.Millisecond,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "run tui: %v\n", err)
		os.Exit(1)
	}
}
