package tui

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/sallim/gomp/player"
)

// Options controls how the TUI behaves.
type Options struct {
	Player          player.Controller
	Media           player.Media
	Input           *os.File
	Output          *os.File
	AlternateScreen bool
	RefreshInterval time.Duration
	SeekStep        time.Duration
	VolumeStep      int
}

// App is the reusable terminal UI wrapper around a player.Controller.
type App struct {
	opts  Options
	state player.State
}

// New creates a TUI app instance that can be embedded by other projects.
func New(opts Options) *App {
	if opts.Input == nil {
		opts.Input = os.Stdin
	}
	if opts.Output == nil {
		opts.Output = os.Stdout
	}
	if opts.RefreshInterval <= 0 {
		opts.RefreshInterval = 200 * time.Millisecond
	}
	if opts.SeekStep <= 0 {
		opts.SeekStep = 10 * time.Second
	}
	if opts.VolumeStep <= 0 {
		opts.VolumeStep = 5
	}

	return &App{
		opts: opts,
	}
}

// Run is a convenience wrapper around New(opts).Run(ctx).
func Run(ctx context.Context, opts Options) error {
	return New(opts).Run(ctx)
}

// Run starts the terminal UI loop.
func (a *App) Run(ctx context.Context) error {
	if a.opts.Player == nil {
		return errors.New("tui player is required")
	}
	if !term.IsTerminal(int(a.opts.Input.Fd())) || !term.IsTerminal(int(a.opts.Output.Fd())) {
		return errors.New("tui requires stdin and stdout to be terminals")
	}

	restoreANSI, err := enableANSI()
	if err != nil {
		return fmt.Errorf("enable ansi mode: %w", err)
	}
	defer restoreANSI()

	oldState, err := term.MakeRaw(int(a.opts.Input.Fd()))
	if err != nil {
		return fmt.Errorf("enable raw mode: %w", err)
	}
	defer func() {
		_ = term.Restore(int(a.opts.Input.Fd()), oldState)
	}()

	if a.opts.AlternateScreen {
		fmt.Fprint(a.opts.Output, "\x1b[?1049h")
		defer fmt.Fprint(a.opts.Output, "\x1b[?1049l")
	}
	fmt.Fprint(a.opts.Output, "\x1b[?25l")
	defer fmt.Fprint(a.opts.Output, "\x1b[?25h")

	a.state = a.opts.Player.Snapshot()

	if a.opts.Media.Source != "" {
		if err := a.opts.Player.Load(ctx, a.opts.Media); err != nil {
			return err
		}
	}

	events, cancel := a.opts.Player.Subscribe(32)
	defer cancel()

	keys := make(chan string, 8)
	keyErrs := make(chan error, 1)
	go readKeys(a.opts.Input, keys, keyErrs)

	ticker := time.NewTicker(a.opts.RefreshInterval)
	defer ticker.Stop()

	a.render()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case event, ok := <-events:
			if !ok {
				return nil
			}
			a.state = event.State
			a.render()
		case key := <-keys:
			if shouldQuit, err := a.handleKey(ctx, key); err != nil {
				return err
			} else if shouldQuit {
				return nil
			}
			a.render()
		case err := <-keyErrs:
			if err != nil {
				return err
			}
		case <-ticker.C:
			a.state = a.opts.Player.Snapshot()
			a.render()
		}
	}
}

func (a *App) handleKey(ctx context.Context, key string) (bool, error) {
	switch key {
	case "q", "\u0003":
		return true, nil
	case " ":
		return false, a.opts.Player.TogglePause(ctx)
	case "m":
		return false, a.opts.Player.ToggleMute(ctx)
	case "s":
		return false, a.opts.Player.Stop(ctx)
	case "left":
		return false, a.opts.Player.Seek(ctx, -a.opts.SeekStep)
	case "right":
		return false, a.opts.Player.Seek(ctx, a.opts.SeekStep)
	case "up", "+":
		return false, a.opts.Player.AdjustVolume(ctx, a.opts.VolumeStep)
	case "down", "-":
		return false, a.opts.Player.AdjustVolume(ctx, -a.opts.VolumeStep)
	default:
		return false, nil
	}
}

func (a *App) render() {
	width, _, err := term.GetSize(int(a.opts.Output.Fd()))
	if err != nil || width < 40 {
		width = 80
	}

	state := a.state
	title := state.Media.DisplayTitle()
	if title == "" {
		title = "No media loaded"
	}

	var builder strings.Builder
	builder.WriteString("\x1b[H\x1b[2J")
	builder.WriteString(trimLine("Gomp TUI Player", width))
	builder.WriteString("\r\n")
	builder.WriteString(trimLine("Title: "+title, width))
	builder.WriteString("\r\n")
	builder.WriteString(trimLine("Source: "+state.Media.Source, width))
	builder.WriteString("\r\n")
	builder.WriteString(trimLine(fmt.Sprintf(
		"State: %s | Time: %s / %s | Volume: %d%% | Muted: %t | Speed: %.2fx",
		state.Status,
		formatDuration(state.Position),
		formatDuration(state.Duration),
		state.Volume,
		state.Muted,
		state.Speed,
	), width))
	builder.WriteString("\r\n")
	builder.WriteString(trimLine(progressBar(width-10, state.Progress()), width))
	builder.WriteString("\r\n")
	builder.WriteString(trimLine("Keys: space play/pause | left/right seek | up/down volume | m mute | s stop | q quit", width))
	builder.WriteString("\r\n")
	if state.LastError != "" {
		builder.WriteString(trimLine("Error: "+state.LastError, width))
		builder.WriteString("\r\n")
	}

	fmt.Fprint(a.opts.Output, builder.String())
}

func readKeys(input *os.File, keys chan<- string, errs chan<- error) {
	reader := bufio.NewReader(input)

	for {
		b, err := reader.ReadByte()
		if err != nil {
			errs <- err
			return
		}

		if b != 0x1b {
			keys <- string([]byte{b})
			continue
		}

		next, err := reader.ReadByte()
		if err != nil {
			errs <- err
			return
		}
		if next != '[' {
			continue
		}

		arrow, err := reader.ReadByte()
		if err != nil {
			errs <- err
			return
		}

		switch arrow {
		case 'A':
			keys <- "up"
		case 'B':
			keys <- "down"
		case 'C':
			keys <- "right"
		case 'D':
			keys <- "left"
		}
	}
}

func progressBar(width int, progress float64) string {
	if width < 10 {
		width = 10
	}

	total := width - 8
	if total < 10 {
		total = 10
	}

	filled := int(progress * float64(total))
	if filled > total {
		filled = total
	}
	if filled < 0 {
		filled = 0
	}

	return fmt.Sprintf(
		"[%s%s] %3.0f%%",
		strings.Repeat("=", filled),
		strings.Repeat("-", total-filled),
		progress*100,
	)
}

func trimLine(value string, width int) string {
	if width <= 0 {
		return value
	}
	if len(value) <= width {
		return value
	}
	if width <= 3 {
		return value[:width]
	}

	return value[:width-3] + "..."
}

func formatDuration(value time.Duration) string {
	if value <= 0 {
		return "00:00"
	}

	totalSeconds := int(value.Round(time.Second).Seconds())
	hours := totalSeconds / 3600
	minutes := (totalSeconds % 3600) / 60
	seconds := totalSeconds % 60

	if hours > 0 {
		return fmt.Sprintf("%02d:%02d:%02d", hours, minutes, seconds)
	}

	return fmt.Sprintf("%02d:%02d", minutes, seconds)
}
