package player

import (
	"context"
	"time"
)

// EventType identifies the type of event emitted by a controller.
type EventType string

const (
	EventState EventType = "state"
	EventError EventType = "error"
	EventClose EventType = "close"
)

// Event is emitted every time the controller state changes or errors.
type Event struct {
	Type  EventType
	State State
	Err   error
}

// Controller is the reusable playback API intended to be embedded by other apps.
type Controller interface {
	Load(context.Context, Media) error
	Play(context.Context) error
	Pause(context.Context) error
	TogglePause(context.Context) error
	ToggleMute(context.Context) error
	Stop(context.Context) error
	Seek(context.Context, time.Duration) error
	SeekTo(context.Context, time.Duration) error
	SetVolume(context.Context, int) error
	AdjustVolume(context.Context, int) error
	Snapshot() State
	Subscribe(buffer int) (<-chan Event, func())
	Close() error
}
