package player

import (
	"testing"
	"time"
)

func TestStateProgress(t *testing.T) {
	state := State{
		Position: 30 * time.Second,
		Duration: 2 * time.Minute,
	}

	if got, want := state.Progress(), 0.25; got != want {
		t.Fatalf("progress = %v, want %v", got, want)
	}
}

func TestStateProgressBounds(t *testing.T) {
	tests := []struct {
		name  string
		state State
		want  float64
	}{
		{
			name:  "missing duration",
			state: State{Position: time.Second},
			want:  0,
		},
		{
			name: "clamped high",
			state: State{
				Position: 2 * time.Minute,
				Duration: 1 * time.Minute,
			},
			want: 1,
		},
		{
			name: "clamped low",
			state: State{
				Position: -1 * time.Second,
				Duration: 1 * time.Minute,
			},
			want: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.state.Progress(); got != tc.want {
				t.Fatalf("progress = %v, want %v", got, tc.want)
			}
		})
	}
}
