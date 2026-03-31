package gomp

import "testing"

func TestPlaylistNormalizedStartIndex(t *testing.T) {
	playlist := Playlist{
		StartIndex: 99,
		Tracks: []Track{
			{Location: "ep1.mkv"},
			{Location: "ep2.mkv"},
		},
	}

	if got, want := playlist.NormalizedStartIndex(), 1; got != want {
		t.Fatalf("normalized start index = %d, want %d", got, want)
	}
}

func TestTrackDisplayTitle(t *testing.T) {
	track := Track{Location: "C:/anime/episode-01.mkv"}

	if got, want := track.DisplayTitle(), "episode-01.mkv"; got != want {
		t.Fatalf("display title = %q, want %q", got, want)
	}
}
