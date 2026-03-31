package tui

import (
	"context"
	"testing"
	"time"

	"github.com/KellerHalm/gomp"
	"github.com/KellerHalm/gomp/player"
)

type fakeController struct {
	loaded   []player.Media
	snapshot player.State
}

func (f *fakeController) Load(_ context.Context, media player.Media) error {
	f.loaded = append(f.loaded, media)
	f.snapshot.Media = media
	return nil
}

func (f *fakeController) Play(context.Context) error                  { return nil }
func (f *fakeController) Pause(context.Context) error                 { return nil }
func (f *fakeController) TogglePause(context.Context) error           { return nil }
func (f *fakeController) ToggleMute(context.Context) error            { return nil }
func (f *fakeController) Stop(context.Context) error                  { return nil }
func (f *fakeController) Seek(context.Context, time.Duration) error   { return nil }
func (f *fakeController) SeekTo(context.Context, time.Duration) error { return nil }
func (f *fakeController) SetVolume(context.Context, int) error        { return nil }
func (f *fakeController) AdjustVolume(context.Context, int) error     { return nil }
func (f *fakeController) Snapshot() player.State                      { return f.snapshot }
func (f *fakeController) Subscribe(int) (<-chan player.Event, func()) {
	ch := make(chan player.Event)
	return ch, func() { close(ch) }
}
func (f *fakeController) Close() error { return nil }

func TestProgressBar(t *testing.T) {
	got := progressBar(20, 0.5)
	want := "[======------]  50%"

	if got != want {
		t.Fatalf("progressBar = %q, want %q", got, want)
	}
}

func TestTrimLine(t *testing.T) {
	got := trimLine("1234567890", 8)
	want := "12345..."

	if got != want {
		t.Fatalf("trimLine = %q, want %q", got, want)
	}
}

func TestLoadInitialPlaylist(t *testing.T) {
	controller := &fakeController{}
	app := New(Options{
		Player: controller,
		Playlist: gomp.Playlist{
			StartIndex: 1,
			Tracks: []gomp.Track{
				{Location: "ep1.mkv", Title: "Episode 1"},
				{Location: "ep2.mkv", Title: "Episode 2"},
			},
		},
	})

	if err := app.loadInitial(context.Background()); err != nil {
		t.Fatalf("loadInitial returned error: %v", err)
	}
	if len(controller.loaded) != 1 {
		t.Fatalf("loaded count = %d, want 1", len(controller.loaded))
	}
	if got, want := controller.loaded[0].Source, "ep2.mkv"; got != want {
		t.Fatalf("loaded source = %q, want %q", got, want)
	}
}

func TestNextTrack(t *testing.T) {
	controller := &fakeController{}
	app := New(Options{
		Player: controller,
		Playlist: gomp.Playlist{
			Tracks: []gomp.Track{
				{Location: "ep1.mkv", Title: "Episode 1"},
				{Location: "ep2.mkv", Title: "Episode 2"},
			},
		},
	})

	if err := app.loadInitial(context.Background()); err != nil {
		t.Fatalf("loadInitial returned error: %v", err)
	}

	advanced, err := app.nextTrack(context.Background())
	if err != nil {
		t.Fatalf("nextTrack returned error: %v", err)
	}
	if !advanced {
		t.Fatalf("nextTrack advanced = false, want true")
	}
	if got, want := controller.loaded[len(controller.loaded)-1].Source, "ep2.mkv"; got != want {
		t.Fatalf("loaded source after nextTrack = %q, want %q", got, want)
	}
}
