package tui

import "testing"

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
