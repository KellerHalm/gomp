package mpv

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/KellerHalm/gomp/player"
)

var errControllerClosed = errors.New("mpv controller is closed")

const (
	observePause = iota + 1
	observeTimePos
	observeDuration
	observeVolume
	observeMute
	observeTitle
	observePath
	observeEOF
	observeIdle
	observeSpeed
)

type ipcCommand struct {
	Command   []any `json:"command"`
	RequestID int64 `json:"request_id"`
}

type ipcMessage struct {
	Event     string `json:"event,omitempty"`
	RequestID int64  `json:"request_id,omitempty"`
	Error     string `json:"error,omitempty"`
	Name      string `json:"name,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Data      any    `json:"data,omitempty"`
}

type ipcResponse struct {
	msg ipcMessage
	err error
}

type cappedBuffer struct {
	mu     sync.Mutex
	limit  int
	buffer bytes.Buffer
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if len(p) >= b.limit {
		b.buffer.Reset()
		_, _ = b.buffer.Write(p[len(p)-b.limit:])
		return len(p), nil
	}

	for b.buffer.Len()+len(p) > b.limit {
		_, _ = b.buffer.ReadByte()
	}

	_, _ = b.buffer.Write(p)
	return len(p), nil
}

func (b *cappedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buffer.String()
}

// Backend is a reusable mpv-powered player.Controller implementation.
type Backend struct {
	cfg Config

	cmd    *exec.Cmd
	conn   net.Conn
	enc    *json.Encoder
	closed chan struct{}

	writeMu sync.Mutex
	stateMu sync.RWMutex
	reqMu   sync.Mutex
	subMu   sync.RWMutex

	state        player.State
	pendingStart time.Duration
	nextReqID    int64
	nextSubID    uint64
	pending      map[int64]chan ipcResponse
	subscribers  map[uint64]chan player.Event
	closeOnce    sync.Once
	finalizeOnce sync.Once
	shuttingDown atomic.Bool
	stderr       *cappedBuffer
	ipcPath      string
}

// New starts mpv in idle mode and connects to its JSON IPC socket.
func New(ctx context.Context, cfg Config) (*Backend, error) {
	cfg = cfg.withDefaults()
	ipcPath := normalizeIPCPath(cfg.IPCPath)

	if err := cleanupIPCPath(ipcPath); err != nil {
		return nil, fmt.Errorf("cleanup ipc path: %w", err)
	}

	controller := &Backend{
		cfg:         cfg,
		closed:      make(chan struct{}),
		pending:     make(map[int64]chan ipcResponse),
		subscribers: make(map[uint64]chan player.Event),
		state: player.State{
			Status: player.StatusIdle,
			Volume: 100,
			Speed:  1,
		},
		stderr:  &cappedBuffer{limit: 32 * 1024},
		ipcPath: ipcPath,
	}

	cmd := exec.CommandContext(ctx, cfg.Binary, cfg.startupArgs(ipcPath)...)
	cmd.Stdout = controller.stderr
	cmd.Stderr = controller.stderr
	cmd.Dir = cfg.WorkingDir

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start mpv: %w", err)
	}
	controller.cmd = cmd

	conn, err := controller.waitForIPC(ctx)
	if err != nil {
		_ = controller.Close()
		return nil, err
	}

	controller.conn = conn
	controller.enc = json.NewEncoder(conn)
	go controller.readLoop()
	go controller.waitLoop()

	if err := controller.observeProperties(ctx); err != nil {
		_ = controller.Close()
		return nil, err
	}

	return controller, nil
}

func (b *Backend) waitForIPC(ctx context.Context) (net.Conn, error) {
	deadlineCtx, cancel := context.WithTimeout(ctx, b.cfg.ReadyTimeout)
	defer cancel()

	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		conn, err := dialIPC(deadlineCtx, b.ipcPath)
		if err == nil {
			return conn, nil
		}

		select {
		case <-deadlineCtx.Done():
			details := strings.TrimSpace(b.stderr.String())
			if details != "" {
				return nil, fmt.Errorf("connect to mpv ipc: %w (%s)", deadlineCtx.Err(), details)
			}
			return nil, fmt.Errorf("connect to mpv ipc: %w", deadlineCtx.Err())
		case <-ticker.C:
		}
	}
}

func (b *Backend) observeProperties(ctx context.Context) error {
	requests := []struct {
		id   int
		name string
	}{
		{observePause, "pause"},
		{observeTimePos, "time-pos"},
		{observeDuration, "duration"},
		{observeVolume, "volume"},
		{observeMute, "mute"},
		{observeTitle, "media-title"},
		{observePath, "path"},
		{observeEOF, "eof-reached"},
		{observeIdle, "idle-active"},
		{observeSpeed, "speed"},
	}

	for _, req := range requests {
		if err := b.command(ctx, "observe_property", req.id, req.name); err != nil {
			return fmt.Errorf("observe property %q: %w", req.name, err)
		}
	}

	return nil
}

// Load replaces the current playback target.
func (b *Backend) Load(ctx context.Context, media player.Media) error {
	if media.Source == "" {
		return errors.New("media source is required")
	}

	options := make(map[string]string, len(media.Options)+1)
	for key, value := range media.Options {
		options[key] = value
	}
	if media.Title != "" {
		options["force-media-title"] = media.Title
	}

	args := []any{"loadfile", media.Source, "replace"}
	if len(options) > 0 {
		args = append(args, -1, options)
	}

	b.stateMu.Lock()
	b.pendingStart = media.StartAt
	b.state.Media = media
	b.state.Status = player.StatusOpening
	b.state.Position = 0
	b.state.Duration = 0
	b.state.Ready = false
	b.state.LastError = ""
	state := b.state
	b.stateMu.Unlock()
	b.publishState(state)

	if err := b.command(ctx, args...); err != nil {
		b.recordError(err)
		return err
	}

	return nil
}

// Play resumes playback.
func (b *Backend) Play(ctx context.Context) error {
	return b.setProperty(ctx, "pause", false)
}

// Pause pauses playback.
func (b *Backend) Pause(ctx context.Context) error {
	return b.setProperty(ctx, "pause", true)
}

// TogglePause switches between paused and playing states.
func (b *Backend) TogglePause(ctx context.Context) error {
	if b.Snapshot().Paused() {
		return b.Play(ctx)
	}

	return b.Pause(ctx)
}

// ToggleMute switches the current mute flag.
func (b *Backend) ToggleMute(ctx context.Context) error {
	return b.command(ctx, "cycle", "mute")
}

// Stop unloads the current file and returns mpv to idle mode.
func (b *Backend) Stop(ctx context.Context) error {
	return b.command(ctx, "stop")
}

// Seek performs a relative seek.
func (b *Backend) Seek(ctx context.Context, offset time.Duration) error {
	seconds := offset.Seconds()
	return b.command(ctx, "seek", seconds, "relative")
}

// SeekTo performs an absolute seek.
func (b *Backend) SeekTo(ctx context.Context, position time.Duration) error {
	seconds := position.Seconds()
	return b.command(ctx, "seek", seconds, "absolute")
}

// SetVolume applies an absolute volume value.
func (b *Backend) SetVolume(ctx context.Context, volume int) error {
	if volume < 0 {
		volume = 0
	}
	if volume > 100 {
		volume = 100
	}

	return b.setProperty(ctx, "volume", volume)
}

// AdjustVolume changes the current volume relative to the last snapshot.
func (b *Backend) AdjustVolume(ctx context.Context, delta int) error {
	return b.SetVolume(ctx, b.Snapshot().Volume+delta)
}

// Snapshot returns the latest controller state.
func (b *Backend) Snapshot() player.State {
	b.stateMu.RLock()
	defer b.stateMu.RUnlock()

	return b.state
}

// Subscribe returns a dedicated event channel for the caller.
func (b *Backend) Subscribe(buffer int) (<-chan player.Event, func()) {
	if buffer < 1 {
		buffer = 1
	}

	id := atomic.AddUint64(&b.nextSubID, 1)
	ch := make(chan player.Event, buffer)

	b.subMu.Lock()
	b.subscribers[id] = ch
	b.subMu.Unlock()

	ch <- player.Event{
		Type:  player.EventState,
		State: b.Snapshot(),
	}

	cancel := func() {
		b.subMu.Lock()
		sub, ok := b.subscribers[id]
		if ok {
			delete(b.subscribers, id)
			close(sub)
		}
		b.subMu.Unlock()
	}

	return ch, cancel
}

// Close shuts down the mpv process and all subscriptions.
func (b *Backend) Close() error {
	var closeErr error

	b.closeOnce.Do(func() {
		b.shuttingDown.Store(true)
		closeErr = b.command(context.Background(), "quit")
		if closeErr != nil && !errors.Is(closeErr, errControllerClosed) {
			b.recordError(closeErr)
		}

		if b.conn != nil {
			_ = b.conn.Close()
		}
		if b.cmd != nil && b.cmd.Process != nil {
			select {
			case <-b.closed:
			case <-time.After(1 * time.Second):
				_ = b.cmd.Process.Kill()
			}
		}

		b.finish(nil)
	})

	if closeErr != nil && !errors.Is(closeErr, errControllerClosed) {
		return closeErr
	}

	return nil
}

func (b *Backend) waitLoop() {
	err := b.cmd.Wait()
	if err != nil && !errors.Is(err, exec.ErrNotFound) {
		if b.shuttingDown.Load() {
			b.finish(nil)
			return
		}

		details := strings.TrimSpace(b.stderr.String())
		if details != "" {
			err = fmt.Errorf("%w (%s)", err, details)
		}
		b.recordError(err)
		b.finish(err)
		return
	}

	b.finish(nil)
}

func (b *Backend) readLoop() {
	scanner := bufio.NewScanner(b.conn)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	for scanner.Scan() {
		var msg ipcMessage
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			b.recordError(fmt.Errorf("decode mpv event: %w", err))
			continue
		}

		if msg.RequestID != 0 {
			b.completeRequest(msg)
			continue
		}

		b.handleEvent(msg)
	}

	if err := scanner.Err(); err != nil && !errors.Is(err, io.EOF) {
		b.recordError(fmt.Errorf("read mpv events: %w", err))
		b.finish(err)
	}
}

func (b *Backend) handleEvent(msg ipcMessage) {
	switch msg.Event {
	case "property-change":
		b.applyProperty(msg.Name, msg.Data)
	case "file-loaded":
		b.onFileLoaded()
	case "end-file":
		b.onEndFile(msg.Reason)
	case "shutdown":
		b.finish(nil)
	}
}

func (b *Backend) applyProperty(name string, data any) {
	b.stateMu.Lock()
	defer b.stateMu.Unlock()

	switch name {
	case "pause":
		if value, ok := data.(bool); ok {
			if value {
				b.state.Status = player.StatusPaused
			} else if b.state.Ready {
				b.state.Status = player.StatusPlaying
			}
		}
	case "time-pos":
		b.state.Position = secondsToDuration(data)
	case "duration":
		b.state.Duration = secondsToDuration(data)
	case "volume":
		if value, ok := numberValue(data); ok {
			b.state.Volume = int(math.Round(value))
		}
	case "mute":
		if value, ok := data.(bool); ok {
			b.state.Muted = value
		}
	case "media-title":
		if value, ok := data.(string); ok && value != "" {
			b.state.Media.Title = value
		}
	case "path":
		if value, ok := data.(string); ok && value != "" {
			b.state.Media.Source = value
		}
	case "eof-reached":
		if value, ok := data.(bool); ok && value {
			b.state.Status = player.StatusEnded
		}
	case "idle-active":
		if value, ok := data.(bool); ok && value {
			b.state.Status = player.StatusIdle
			b.state.Ready = false
			b.state.Position = 0
			b.state.Duration = 0
		}
	case "speed":
		if value, ok := numberValue(data); ok && value > 0 {
			b.state.Speed = value
		}
	}

	b.publishState(b.state)
}

func (b *Backend) onFileLoaded() {
	b.stateMu.Lock()
	state := b.state
	state.Ready = true
	if state.Status != player.StatusPaused {
		state.Status = player.StatusPlaying
	}
	b.state = state
	pendingStart := b.pendingStart
	b.pendingStart = 0
	b.stateMu.Unlock()

	b.publishState(state)

	if pendingStart > 0 {
		if err := b.SeekTo(context.Background(), pendingStart); err != nil {
			b.recordError(err)
		}
	}
}

func (b *Backend) onEndFile(reason string) {
	b.stateMu.Lock()
	if reason == "eof" {
		b.state.Status = player.StatusEnded
	} else {
		b.state.Status = player.StatusStopped
	}
	b.state.Ready = false
	state := b.state
	b.stateMu.Unlock()

	b.publishState(state)
}

func (b *Backend) setProperty(ctx context.Context, name string, value any) error {
	if err := b.command(ctx, "set_property", name, value); err != nil {
		b.recordError(err)
		return err
	}

	return nil
}

func (b *Backend) command(ctx context.Context, args ...any) error {
	select {
	case <-b.closed:
		return errControllerClosed
	default:
	}

	requestID := atomic.AddInt64(&b.nextReqID, 1)
	reply := make(chan ipcResponse, 1)

	b.reqMu.Lock()
	b.pending[requestID] = reply
	b.reqMu.Unlock()

	b.writeMu.Lock()
	err := b.enc.Encode(ipcCommand{
		Command:   args,
		RequestID: requestID,
	})
	b.writeMu.Unlock()
	if err != nil {
		b.reqMu.Lock()
		delete(b.pending, requestID)
		b.reqMu.Unlock()
		return fmt.Errorf("send mpv command: %w", err)
	}

	select {
	case res := <-reply:
		if res.err != nil {
			return res.err
		}
		if res.msg.Error != "" && res.msg.Error != "success" {
			return errors.New(res.msg.Error)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-b.closed:
		return errControllerClosed
	}
}

func (b *Backend) completeRequest(msg ipcMessage) {
	b.reqMu.Lock()
	reply, ok := b.pending[msg.RequestID]
	if ok {
		delete(b.pending, msg.RequestID)
	}
	b.reqMu.Unlock()
	if ok {
		reply <- ipcResponse{msg: msg}
	}
}

func (b *Backend) recordError(err error) {
	if err == nil || errors.Is(err, errControllerClosed) {
		return
	}

	b.stateMu.Lock()
	b.state.LastError = err.Error()
	state := b.state
	b.stateMu.Unlock()

	b.publish(player.Event{
		Type:  player.EventError,
		State: state,
		Err:   err,
	})
}

func (b *Backend) publishState(state player.State) {
	b.publish(player.Event{
		Type:  player.EventState,
		State: state,
	})
}

func (b *Backend) publish(event player.Event) {
	b.subMu.RLock()
	defer b.subMu.RUnlock()

	for _, subscriber := range b.subscribers {
		select {
		case subscriber <- event:
		default:
		}
	}
}

func (b *Backend) finish(cause error) {
	b.finalizeOnce.Do(func() {
		close(b.closed)

		b.reqMu.Lock()
		for id, reply := range b.pending {
			delete(b.pending, id)
			reply <- ipcResponse{err: errControllerClosed}
		}
		b.reqMu.Unlock()

		_ = cleanupIPCPath(b.ipcPath)

		b.stateMu.Lock()
		b.state.Closed = true
		b.state.Status = player.StatusClosed
		state := b.state
		b.stateMu.Unlock()

		b.publish(player.Event{
			Type:  player.EventClose,
			State: state,
			Err:   cause,
		})

		b.subMu.Lock()
		for id, subscriber := range b.subscribers {
			delete(b.subscribers, id)
			close(subscriber)
		}
		b.subMu.Unlock()
	})
}

func numberValue(data any) (float64, bool) {
	switch value := data.(type) {
	case float64:
		return value, true
	case int:
		return float64(value), true
	case int64:
		return float64(value), true
	case json.Number:
		v, err := value.Float64()
		if err == nil {
			return v, true
		}
	}

	return 0, false
}

func secondsToDuration(data any) time.Duration {
	value, ok := numberValue(data)
	if !ok {
		return 0
	}

	return time.Duration(value * float64(time.Second))
}
