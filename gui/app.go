//go:build windows

package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"

	"github.com/KellerHalm/gomp"
	"github.com/KellerHalm/gomp/player"
	playermpv "github.com/KellerHalm/gomp/player/mpv"
)

type playlistModel struct {
	walk.ListModelBase
	items []string
}

func (m *playlistModel) ItemCount() int {
	return len(m.items)
}

func (m *playlistModel) Value(index int) interface{} {
	return m.items[index]
}

func (m *playlistModel) Reset(items []string) {
	m.items = append(m.items[:0], items...)
	m.PublishItemsReset()
}

// App is an importable Windows GUI shell around the mpv backend.
type App struct {
	ctx    context.Context
	cancel context.CancelFunc

	opts     Options
	settings Settings

	mw *walk.MainWindow

	playlistModel *playlistModel
	playlistBox   *walk.ListBox
	urlEdit       *walk.LineEdit
	titleLabel    *walk.Label
	subtitleLabel *walk.Label
	sourceLabel   *walk.Label
	stateLabel    *walk.Label
	positionLabel *walk.Label
	statusLabel   *walk.Label
	detailEdit    *walk.TextEdit
	logEdit       *walk.TextEdit
	seekSlider    *walk.Slider
	volumeSlider  *walk.Slider

	mpvBinaryEdit       *walk.LineEdit
	videoOutputEdit     *walk.LineEdit
	audioOutputEdit     *walk.LineEdit
	extraArgsEdit       *walk.LineEdit
	seekStepEdit        *walk.LineEdit
	volumeStepEdit      *walk.LineEdit
	refreshIntervalEdit *walk.LineEdit
	forceWindowCheck    *walk.CheckBox
	keepOpenCheck       *walk.CheckBox
	autoPlayNextCheck   *walk.CheckBox
	useUserConfigCheck  *walk.CheckBox
	rememberWindowCheck *walk.CheckBox

	controller player.Controller
	subCancel  func()

	playlist   gomp.Playlist
	trackIndex int
	lastStatus player.Status

	suppressSeek   bool
	suppressVolume bool
	closing        bool
	mu             sync.Mutex
}

// Run creates and starts the GUI app.
func Run(ctx context.Context, opts Options) error {
	app, err := New(ctx, opts)
	if err != nil {
		return err
	}
	app.ShowAndRun()
	return nil
}

// New creates a Windows GUI app instance.
func New(ctx context.Context, opts Options) (*App, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithCancel(ctx)

	if strings.TrimSpace(opts.AppID) == "" {
		opts.AppID = "github.com.kellerhalm.gomp.gui"
	}
	if strings.TrimSpace(opts.Title) == "" {
		opts.Title = "Gomp GUI"
	}

	settings := opts.Settings
	if settings == (Settings{}) {
		settings = LoadSettings(opts.AppID)
	}
	settings = settings.normalized()

	playlist := normalizePlaylist(opts)
	trackIndex := playlist.NormalizedStartIndex()
	model := &playlistModel{}

	app := &App{
		ctx:           ctx,
		cancel:        cancel,
		opts:          opts,
		settings:      settings,
		playlist:      playlist,
		trackIndex:    trackIndex,
		playlistModel: model,
	}

	if err := app.buildWindow(); err != nil {
		cancel()
		return nil, err
	}

	app.applyWindowSettings()
	app.populateSettingsWidgets()
	app.refreshPlaylist()
	app.updateState(player.State{})
	app.setStatus("Ready")

	if err := app.restartBackend(); err != nil {
		cancel()
		return nil, err
	}

	app.mw.Closing().Attach(func(canceled *bool, reason walk.CloseReason) {
		app.shutdown()
	})

	return app, nil
}

// ShowAndRun shows the GUI and starts the message loop.
func (a *App) ShowAndRun() {
	if a.mw != nil {
		a.mw.Run()
	}
}

// Close shuts down backend resources.
func (a *App) Close() error {
	a.shutdown()
	return nil
}

func (a *App) buildWindow() error {
	return MainWindow{
		AssignTo: &a.mw,
		Title:    a.opts.Title,
		Layout:   VBox{MarginsZero: true},
		MinSize:  Size{1080, 760},
		Children: []Widget{
			Composite{
				Layout: HBox{},
				Children: []Widget{
					PushButton{Text: "Open Files", OnClicked: a.openFiles},
					PushButton{Text: "Add URL", OnClicked: a.addURLTrack},
					PushButton{Text: "Load Playlist", OnClicked: a.loadPlaylistFile},
					PushButton{Text: "Save Playlist", OnClicked: a.savePlaylistFile},
					PushButton{Text: "Prev", OnClicked: func() { _, _ = a.prevTrack() }},
					PushButton{Text: "Play/Pause", OnClicked: a.togglePause},
					PushButton{Text: "Stop", OnClicked: a.stop},
					PushButton{Text: "Next", OnClicked: func() { _, _ = a.nextTrack() }},
					PushButton{Text: "Mute", OnClicked: a.toggleMute},
					PushButton{Text: "Restart Backend", OnClicked: func() { a.restartBackendWithError() }},
				},
			},
			Composite{
				Layout: HBox{},
				Children: []Widget{
					LineEdit{AssignTo: &a.urlEdit, StretchFactor: 1},
					PushButton{Text: "Queue URL", OnClicked: a.addURLTrack},
				},
			},
			HSplitter{
				Children: []Widget{
					Composite{
						Layout: VBox{},
						Children: []Widget{
							Label{Text: "Playlist"},
							ListBox{
								AssignTo:              &a.playlistBox,
								Model:                 a.playlistModel,
								OnCurrentIndexChanged: a.onPlaylistSelectionChanged,
							},
							Composite{
								Layout: HBox{},
								Children: []Widget{
									PushButton{Text: "Move Up", OnClicked: a.moveTrackUp},
									PushButton{Text: "Move Down", OnClicked: a.moveTrackDown},
									PushButton{Text: "Remove", OnClicked: a.removeCurrentTrack},
									PushButton{Text: "Clear", OnClicked: a.clearPlaylist},
								},
							},
						},
					},
					Composite{
						Layout: VBox{},
						Children: []Widget{
							Label{AssignTo: &a.titleLabel, Text: "No media loaded"},
							Label{AssignTo: &a.subtitleLabel, Text: "Detached mpv window renders the video stream"},
							Label{AssignTo: &a.sourceLabel, Text: "Source: -"},
							Label{AssignTo: &a.stateLabel, Text: "State: idle"},
							Label{AssignTo: &a.positionLabel, Text: "00:00 / 00:00"},
							Label{Text: "Seek"},
							Slider{AssignTo: &a.seekSlider, MinValue: 0, MaxValue: 100, OnValueChanged: a.onSeekSliderChanged},
							Label{Text: "Volume"},
							Slider{AssignTo: &a.volumeSlider, MinValue: 0, MaxValue: 100, OnValueChanged: a.onVolumeSliderChanged},
							Composite{
								Layout: HBox{},
								Children: []Widget{
									PushButton{Text: "- Seek", OnClicked: func() { a.seekRelative(-a.settings.SeekStep()) }},
									PushButton{Text: "+ Seek", OnClicked: func() { a.seekRelative(a.settings.SeekStep()) }},
									PushButton{Text: "- Vol", OnClicked: func() { a.adjustVolume(-a.settings.VolumeStep) }},
									PushButton{Text: "+ Vol", OnClicked: func() { a.adjustVolume(a.settings.VolumeStep) }},
								},
							},
							Label{AssignTo: &a.statusLabel, Text: "Ready"},
						},
					},
					TabWidget{
						Pages: []TabPage{
							{
								Title:  "Settings",
								Layout: VBox{},
								Children: []Widget{
									Label{Text: "MPV Binary"},
									LineEdit{AssignTo: &a.mpvBinaryEdit},
									Label{Text: "Video Output"},
									LineEdit{AssignTo: &a.videoOutputEdit},
									Label{Text: "Audio Output"},
									LineEdit{AssignTo: &a.audioOutputEdit},
									Label{Text: "Extra Args"},
									LineEdit{AssignTo: &a.extraArgsEdit},
									Label{Text: "Seek Step (seconds)"},
									LineEdit{AssignTo: &a.seekStepEdit},
									Label{Text: "Volume Step"},
									LineEdit{AssignTo: &a.volumeStepEdit},
									Label{Text: "Refresh Interval (ms)"},
									LineEdit{AssignTo: &a.refreshIntervalEdit},
									CheckBox{AssignTo: &a.forceWindowCheck, Text: "Force mpv video window"},
									CheckBox{AssignTo: &a.keepOpenCheck, Text: "Keep video window open"},
									CheckBox{AssignTo: &a.autoPlayNextCheck, Text: "Auto-play next track"},
									CheckBox{AssignTo: &a.useUserConfigCheck, Text: "Use local mpv.conf"},
									CheckBox{AssignTo: &a.rememberWindowCheck, Text: "Remember window size"},
									Composite{
										Layout: HBox{},
										Children: []Widget{
											PushButton{Text: "Save Settings", OnClicked: a.saveSettingsWithNotice},
											PushButton{Text: "Apply & Restart", OnClicked: func() { a.applySettingsAndRestart() }},
										},
									},
								},
							},
							{
								Title:  "Details",
								Layout: VBox{},
								Children: []Widget{
									TextEdit{AssignTo: &a.detailEdit, ReadOnly: true, VScroll: true},
								},
							},
							{
								Title:  "Log",
								Layout: VBox{},
								Children: []Widget{
									TextEdit{AssignTo: &a.logEdit, ReadOnly: true, VScroll: true},
								},
							},
						},
					},
				},
			},
		},
	}.Create()
}

func (a *App) applyWindowSettings() {
	a.mw.SetSize(walk.Size{Width: a.settings.WindowWidth, Height: a.settings.WindowHeight})
}

func (a *App) populateSettingsWidgets() {
	a.mpvBinaryEdit.SetText(a.settings.MPVBinary)
	a.videoOutputEdit.SetText(a.settings.VideoOutput)
	a.audioOutputEdit.SetText(a.settings.AudioOutput)
	a.extraArgsEdit.SetText(a.settings.ExtraArgs)
	a.seekStepEdit.SetText(fmt.Sprintf("%d", a.settings.SeekStepSeconds))
	a.volumeStepEdit.SetText(fmt.Sprintf("%d", a.settings.VolumeStep))
	a.refreshIntervalEdit.SetText(fmt.Sprintf("%d", a.settings.RefreshIntervalMillis))
	a.forceWindowCheck.SetChecked(a.settings.ForceWindow)
	a.keepOpenCheck.SetChecked(a.settings.KeepOpen)
	a.autoPlayNextCheck.SetChecked(a.settings.AutoPlayNext)
	a.useUserConfigCheck.SetChecked(a.settings.UseUserConfig)
	a.rememberWindowCheck.SetChecked(a.settings.RememberWindowSize)
}

func (a *App) collectSettings() Settings {
	settings := a.settings
	settings.MPVBinary = strings.TrimSpace(a.mpvBinaryEdit.Text())
	settings.VideoOutput = strings.TrimSpace(a.videoOutputEdit.Text())
	settings.AudioOutput = strings.TrimSpace(a.audioOutputEdit.Text())
	settings.ExtraArgs = strings.TrimSpace(a.extraArgsEdit.Text())
	settings.ForceWindow = a.forceWindowCheck.Checked()
	settings.KeepOpen = a.keepOpenCheck.Checked()
	settings.AutoPlayNext = a.autoPlayNextCheck.Checked()
	settings.UseUserConfig = a.useUserConfigCheck.Checked()
	settings.RememberWindowSize = a.rememberWindowCheck.Checked()
	settings.SeekStepSeconds = parsePositiveInt(a.seekStepEdit.Text(), a.settings.SeekStepSeconds)
	settings.VolumeStep = parsePositiveInt(a.volumeStepEdit.Text(), a.settings.VolumeStep)
	settings.RefreshIntervalMillis = parsePositiveInt(a.refreshIntervalEdit.Text(), a.settings.RefreshIntervalMillis)
	size := a.mw.Size()
	settings.WindowWidth = size.Width
	settings.WindowHeight = size.Height
	return settings.normalized()
}

func (a *App) restartBackend() error {
	settings := a.collectSettings()
	cfg := a.opts.MPVConfig
	cfg.Binary = firstNonEmpty(settings.MPVBinary, cfg.Binary)
	cfg.VideoOutput = firstNonEmpty(settings.VideoOutput, cfg.VideoOutput)
	cfg.AudioOutput = firstNonEmpty(settings.AudioOutput, cfg.AudioOutput)
	cfg.UseUserConfig = settings.UseUserConfig
	cfg.ForceWindow = settings.ForceWindow
	cfg.KeepOpen = settings.KeepOpen
	cfg.WindowTitle = firstNonEmpty(cfg.WindowTitle, a.opts.Title+" Video")
	if strings.TrimSpace(settings.ExtraArgs) != "" {
		cfg.ExtraArgs = strings.Fields(settings.ExtraArgs)
	}

	resumeAt := time.Duration(0)
	if a.controller != nil {
		resumeAt = a.controller.Snapshot().Position
		if a.subCancel != nil {
			a.subCancel()
			a.subCancel = nil
		}
		_ = a.controller.Close()
		a.controller = nil
	}

	controller, err := playermpv.New(a.ctx, cfg)
	if err != nil {
		return err
	}
	if a.closing {
		_ = controller.Close()
		return nil
	}

	a.settings = settings
	if err := SaveSettings(a.opts.AppID, a.settings); err != nil {
		a.log("warning: failed to save settings: " + err.Error())
	}
	a.controller = controller
	a.bindController()
	a.log("mpv backend started")
	a.setStatus("Backend ready")

	if len(a.playlist.Tracks) > 0 {
		if err := a.loadTrack(a.trackIndex, resumeAt); err != nil {
			return err
		}
	}

	return nil
}

func (a *App) bindController() {
	events, cancel := a.controller.Subscribe(64)
	a.subCancel = cancel
	go func() {
		for event := range events {
			if a.closing {
				return
			}
			ev := event
			a.mw.Synchronize(func() {
				a.handlePlayerEvent(ev)
			})
		}
	}()
}

func (a *App) handlePlayerEvent(event player.Event) {
	prevStatus := a.lastStatus
	a.lastStatus = event.State.Status
	if event.Err != nil {
		a.log("player error: " + event.Err.Error())
	}
	if event.Type == player.EventClose {
		a.setStatus("Backend closed")
		return
	}
	if event.Type == player.EventState {
		a.updateState(event.State)
		if event.State.Status == player.StatusEnded && prevStatus != player.StatusEnded && a.settings.AutoPlayNext {
			advanced, err := a.nextTrack()
			if err != nil {
				a.showError(err)
				return
			}
			if advanced {
				a.log("auto-played next track")
			}
		}
	}
}

func (a *App) updateState(state player.State) {
	title := state.Media.DisplayTitle()
	if title == "" {
		title = "No media loaded"
	}
	a.titleLabel.SetText(title)
	if track, ok := a.currentTrack(); ok {
		a.subtitleLabel.SetText(firstNonEmpty(track.Subtitle, "Detached mpv window renders the video stream"))
	} else {
		a.subtitleLabel.SetText("Detached mpv window renders the video stream")
	}
	a.sourceLabel.SetText("Source: " + firstNonEmpty(strings.TrimSpace(state.Media.Source), "-"))
	a.stateLabel.SetText(fmt.Sprintf("State: %s | Volume: %d%% | Muted: %t | Speed: %.2fx", state.Status, state.Volume, state.Muted, state.Speed))
	a.positionLabel.SetText(fmt.Sprintf("%s / %s", formatDuration(state.Position), formatDuration(state.Duration)))

	a.suppressSeek = true
	a.seekSlider.SetValue(int(state.Progress() * 100))
	a.suppressSeek = false

	a.suppressVolume = true
	a.volumeSlider.SetValue(state.Volume)
	a.suppressVolume = false

	a.detailEdit.SetText(a.detailText(state))
	if state.LastError != "" {
		a.setStatus(state.LastError)
	}
	if len(a.playlist.Tracks) > 0 {
		a.playlistBox.SetCurrentIndex(a.trackIndex)
	}
	a.refreshPlaylist()
}

func (a *App) detailText(state player.State) string {
	builder := strings.Builder{}
	builder.WriteString(fmt.Sprintf("Playlist: %s\r\n", firstNonEmpty(a.playlist.Title, "Untitled Playlist")))
	builder.WriteString(fmt.Sprintf("Track: %d / %d\r\n", a.trackIndex+1, len(a.playlist.Tracks)))
	builder.WriteString(fmt.Sprintf("Title: %s\r\n", state.Media.DisplayTitle()))
	builder.WriteString(fmt.Sprintf("Source: %s\r\n", state.Media.Source))
	builder.WriteString(fmt.Sprintf("Status: %s\r\n", state.Status))
	builder.WriteString(fmt.Sprintf("Position: %s\r\n", formatDuration(state.Position)))
	builder.WriteString(fmt.Sprintf("Duration: %s\r\n", formatDuration(state.Duration)))
	builder.WriteString(fmt.Sprintf("Volume: %d\r\n", state.Volume))
	if track, ok := a.currentTrack(); ok && len(track.Meta) > 0 {
		builder.WriteString("\r\nTrack Meta:\r\n")
		for key, value := range track.Meta {
			builder.WriteString(fmt.Sprintf("- %s: %s\r\n", key, value))
		}
	}
	return builder.String()
}

func (a *App) refreshPlaylist() {
	items := make([]string, 0, len(a.playlist.Tracks))
	for index, track := range a.playlist.Tracks {
		prefix := "  "
		if index == a.trackIndex {
			prefix = "? "
		}
		items = append(items, fmt.Sprintf("%s%02d | %s", prefix, index+1, track.DisplayTitle()))
	}
	a.playlistModel.Reset(items)
}

func (a *App) loadTrack(index int, startAt time.Duration) error {
	if a.controller == nil {
		return fmt.Errorf("backend is not ready")
	}
	if index < 0 || index >= len(a.playlist.Tracks) {
		return fmt.Errorf("playlist index %d is out of range", index)
	}

	track := a.playlist.Tracks[index]
	media := player.Media{
		Source:  track.Location,
		Title:   track.DisplayTitle(),
		StartAt: track.StartAt,
		Options: cloneMap(track.Options),
	}
	if startAt > 0 {
		media.StartAt = startAt
	}
	if err := a.controller.Load(a.ctx, media); err != nil {
		return err
	}

	a.trackIndex = index
	a.playlist.StartIndex = index
	a.refreshPlaylist()
	a.playlistBox.SetCurrentIndex(index)
	a.setStatus("Loading: " + media.DisplayTitle())
	a.log("load track: " + media.DisplayTitle())
	return nil
}

func (a *App) nextTrack() (bool, error) {
	if len(a.playlist.Tracks) == 0 || a.trackIndex >= len(a.playlist.Tracks)-1 {
		return false, nil
	}
	return true, a.loadTrack(a.trackIndex+1, 0)
}

func (a *App) prevTrack() (bool, error) {
	if len(a.playlist.Tracks) == 0 || a.trackIndex <= 0 {
		return false, nil
	}
	return true, a.loadTrack(a.trackIndex-1, 0)
}

func (a *App) togglePause() {
	if a.controller == nil {
		return
	}
	if err := a.controller.TogglePause(a.ctx); err != nil {
		a.showError(err)
	}
}

func (a *App) toggleMute() {
	if a.controller == nil {
		return
	}
	if err := a.controller.ToggleMute(a.ctx); err != nil {
		a.showError(err)
	}
}

func (a *App) stop() {
	if a.controller == nil {
		return
	}
	if err := a.controller.Stop(a.ctx); err != nil {
		a.showError(err)
	}
}

func (a *App) seekRelative(offset time.Duration) {
	if a.controller == nil {
		return
	}
	if err := a.controller.Seek(a.ctx, offset); err != nil {
		a.showError(err)
	}
}

func (a *App) adjustVolume(delta int) {
	if a.controller == nil {
		return
	}
	if err := a.controller.AdjustVolume(a.ctx, delta); err != nil {
		a.showError(err)
	}
}

func (a *App) onPlaylistSelectionChanged() {
	if a.playlistBox == nil {
		return
	}
	index := a.playlistBox.CurrentIndex()
	if index < 0 || index >= len(a.playlist.Tracks) || index == a.trackIndex {
		return
	}
	if err := a.loadTrack(index, 0); err != nil {
		a.showError(err)
	}
}

func (a *App) onSeekSliderChanged() {
	if a.suppressSeek || a.controller == nil {
		return
	}
	state := a.controller.Snapshot()
	if state.Duration <= 0 {
		return
	}
	position := time.Duration(float64(state.Duration) * float64(a.seekSlider.Value()) / 100)
	if err := a.controller.SeekTo(a.ctx, position); err != nil {
		a.showError(err)
	}
}

func (a *App) onVolumeSliderChanged() {
	if a.suppressVolume || a.controller == nil {
		return
	}
	if err := a.controller.SetVolume(a.ctx, a.volumeSlider.Value()); err != nil {
		a.showError(err)
	}
}

func (a *App) openFiles() {
	dlg := new(walk.FileDialog)
	dlg.Title = "Open media files"
	dlg.Filter = "Media Files|*.mkv;*.mp4;*.avi;*.mov;*.webm;*.mp3;*.flac;*.m3u8|All Files|*.*"
	accepted, err := dlg.ShowOpenMultiple(a.mw)
	if err != nil {
		a.showError(err)
		return
	}
	if !accepted {
		return
	}
	for i, path := range dlg.FilePaths {
		a.playlist.Tracks = append(a.playlist.Tracks, gomp.Track{Location: path, Title: filepath.Base(path)})
		if i == 0 && len(dlg.FilePaths) == 1 {
			a.trackIndex = len(a.playlist.Tracks) - 1
		}
	}
	if strings.TrimSpace(a.playlist.Title) == "" {
		a.playlist.Title = "GUI Playlist"
	}
	a.refreshPlaylist()
	if len(dlg.FilePaths) > 0 {
		if err := a.loadTrack(len(a.playlist.Tracks)-len(dlg.FilePaths), 0); err != nil {
			a.showError(err)
		}
	}
}

func (a *App) addURLTrack() {
	location := strings.TrimSpace(a.urlEdit.Text())
	if location == "" {
		walk.MsgBox(a.mw, "Add URL", "Enter a media URL first.", walk.MsgBoxOK|walk.MsgBoxIconInformation)
		return
	}
	track := gomp.Track{Location: location, Title: trackTitleFromLocation(location)}
	a.playlist.Tracks = append(a.playlist.Tracks, track)
	if strings.TrimSpace(a.playlist.Title) == "" {
		a.playlist.Title = "GUI Playlist"
	}
	a.urlEdit.SetText("")
	a.refreshPlaylist()
	if err := a.loadTrack(len(a.playlist.Tracks)-1, 0); err != nil {
		a.showError(err)
	}
}

func (a *App) loadPlaylistFile() {
	dlg := new(walk.FileDialog)
	dlg.Title = "Load playlist"
	dlg.Filter = "JSON Playlist|*.json"
	accepted, err := dlg.ShowOpen(a.mw)
	if err != nil {
		a.showError(err)
		return
	}
	if !accepted {
		return
	}
	data, err := os.ReadFile(dlg.FilePath)
	if err != nil {
		a.showError(err)
		return
	}
	var playlist gomp.Playlist
	if err := json.Unmarshal(data, &playlist); err != nil {
		a.showError(err)
		return
	}
	if err := playlist.Validate(); err != nil {
		a.showError(err)
		return
	}
	a.playlist = playlist
	a.trackIndex = playlist.NormalizedStartIndex()
	a.refreshPlaylist()
	if err := a.loadTrack(a.trackIndex, 0); err != nil {
		a.showError(err)
	}
}

func (a *App) savePlaylistFile() {
	dlg := new(walk.FileDialog)
	dlg.Title = "Save playlist"
	dlg.Filter = "JSON Playlist|*.json"
	dlg.FilePath = "playlist.json"
	accepted, err := dlg.ShowSave(a.mw)
	if err != nil {
		a.showError(err)
		return
	}
	if !accepted {
		return
	}
	playlist := a.playlist
	playlist.StartIndex = a.trackIndex
	data, err := json.MarshalIndent(playlist, "", "  ")
	if err != nil {
		a.showError(err)
		return
	}
	if err := os.WriteFile(dlg.FilePath, data, 0o644); err != nil {
		a.showError(err)
		return
	}
	a.log("playlist saved: " + dlg.FilePath)
	a.setStatus("Playlist saved")
}

func (a *App) moveTrackUp() {
	if len(a.playlist.Tracks) < 2 || a.trackIndex <= 0 {
		return
	}
	a.playlist.Tracks[a.trackIndex-1], a.playlist.Tracks[a.trackIndex] = a.playlist.Tracks[a.trackIndex], a.playlist.Tracks[a.trackIndex-1]
	a.trackIndex--
	a.refreshPlaylist()
	a.playlistBox.SetCurrentIndex(a.trackIndex)
}

func (a *App) moveTrackDown() {
	if len(a.playlist.Tracks) < 2 || a.trackIndex >= len(a.playlist.Tracks)-1 {
		return
	}
	a.playlist.Tracks[a.trackIndex+1], a.playlist.Tracks[a.trackIndex] = a.playlist.Tracks[a.trackIndex], a.playlist.Tracks[a.trackIndex+1]
	a.trackIndex++
	a.refreshPlaylist()
	a.playlistBox.SetCurrentIndex(a.trackIndex)
}

func (a *App) removeCurrentTrack() {
	if len(a.playlist.Tracks) == 0 || a.trackIndex < 0 || a.trackIndex >= len(a.playlist.Tracks) {
		return
	}
	removed := a.playlist.Tracks[a.trackIndex].DisplayTitle()
	a.playlist.Tracks = append(a.playlist.Tracks[:a.trackIndex], a.playlist.Tracks[a.trackIndex+1:]...)
	if len(a.playlist.Tracks) == 0 {
		a.trackIndex = 0
		a.refreshPlaylist()
		a.setStatus("Removed: " + removed)
		return
	}
	if a.trackIndex >= len(a.playlist.Tracks) {
		a.trackIndex = len(a.playlist.Tracks) - 1
	}
	a.refreshPlaylist()
	if err := a.loadTrack(a.trackIndex, 0); err != nil {
		a.showError(err)
	}
}

func (a *App) clearPlaylist() {
	a.playlist = gomp.Playlist{Title: "GUI Playlist"}
	a.trackIndex = 0
	a.refreshPlaylist()
	a.updateState(player.State{})
	if a.controller != nil {
		_ = a.controller.Stop(a.ctx)
	}
	a.setStatus("Playlist cleared")
}

func (a *App) saveSettingsWithNotice() {
	a.settings = a.collectSettings()
	if err := SaveSettings(a.opts.AppID, a.settings); err != nil {
		a.showError(err)
		return
	}
	a.log("settings saved")
	a.setStatus("Settings saved")
}

func (a *App) applySettingsAndRestart() {
	a.settings = a.collectSettings()
	if err := SaveSettings(a.opts.AppID, a.settings); err != nil {
		a.showError(err)
		return
	}
	if err := a.restartBackend(); err != nil {
		a.showError(err)
	}
}

func (a *App) restartBackendWithError() {
	if err := a.restartBackend(); err != nil {
		a.showError(err)
	}
}

func (a *App) shutdown() {
	a.mu.Lock()
	if a.closing {
		a.mu.Unlock()
		return
	}
	a.closing = true
	a.mu.Unlock()

	a.settings = a.collectSettings()
	_ = SaveSettings(a.opts.AppID, a.settings)
	if a.subCancel != nil {
		a.subCancel()
		a.subCancel = nil
	}
	if a.controller != nil {
		_ = a.controller.Close()
		a.controller = nil
	}
	a.cancel()
}

func (a *App) setStatus(message string) {
	a.statusLabel.SetText(message)
}

func (a *App) log(message string) {
	line := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), message)
	current := strings.TrimSpace(a.logEdit.Text())
	if current == "" {
		a.logEdit.SetText(line)
		return
	}
	a.logEdit.SetText(current + "\r\n" + line)
}

func (a *App) showError(err error) {
	if err == nil {
		return
	}
	a.log("error: " + err.Error())
	a.setStatus(err.Error())
	walk.MsgBox(a.mw, "Gomp GUI Error", err.Error(), walk.MsgBoxOK|walk.MsgBoxIconError)
}

func (a *App) currentTrack() (gomp.Track, bool) {
	if a.trackIndex < 0 || a.trackIndex >= len(a.playlist.Tracks) {
		return gomp.Track{}, false
	}
	return a.playlist.Tracks[a.trackIndex], true
}

func normalizePlaylist(opts Options) gomp.Playlist {
	if len(opts.Playlist.Tracks) > 0 {
		return opts.Playlist
	}
	if strings.TrimSpace(opts.Media.Source) == "" {
		return gomp.Playlist{Title: firstNonEmpty(opts.Title, "GUI Playlist")}
	}
	return gomp.Playlist{
		Title: firstNonEmpty(opts.Title, "GUI Playlist"),
		Tracks: []gomp.Track{{
			Location: opts.Media.Source,
			Title:    opts.Media.DisplayTitle(),
			StartAt:  opts.Media.StartAt,
			Options:  cloneMap(opts.Media.Options),
		}},
	}
}

func cloneMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return nil
	}
	cloned := make(map[string]string, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func parsePositiveInt(value string, fallback int) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func trackTitleFromLocation(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "Untitled track"
	}
	if strings.Contains(value, "://") {
		parts := strings.Split(strings.TrimRight(value, "/"), "/")
		return parts[len(parts)-1]
	}
	return filepath.Base(value)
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
