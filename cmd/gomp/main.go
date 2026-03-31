package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/sallim/gomp/player"
	"github.com/sallim/gomp/player/mpv"
	"github.com/sallim/gomp/tui"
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
	title := flag.String("title", "", "override media title in the TUI and mpv")
	videoOutput := flag.String("vo", "", "mpv video output, for example gpu, tct or kitty")
	audioOutput := flag.String("ao", "", "mpv audio output")
	useUserConfig := flag.Bool("user-config", false, "allow mpv to read the local user config")
	startAt := flag.Duration("start", 0, "start playback at a given offset, for example 90s")
	noAltScreen := flag.Bool("no-alt-screen", false, "disable the alternate terminal screen")
	flag.Var(&extraArgs, "mpv-arg", "additional argument passed directly to mpv; repeatable")
	flag.Parse()

	if flag.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "usage: gomp [flags] <media-path-or-url>")
		flag.PrintDefaults()
		os.Exit(2)
	}

	media := player.Media{
		Source:  flag.Arg(0),
		Title:   *title,
		StartAt: *startAt,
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
		AlternateScreen: !*noAltScreen,
		RefreshInterval: 200 * time.Millisecond,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "run tui: %v\n", err)
		os.Exit(1)
	}
}
