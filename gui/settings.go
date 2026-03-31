package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Settings controls persistent GUI and mpv behavior.
type Settings struct {
	MPVBinary             string `json:"mpv_binary"`
	VideoOutput           string `json:"video_output"`
	AudioOutput           string `json:"audio_output"`
	ExtraArgs             string `json:"extra_args"`
	UseUserConfig         bool   `json:"use_user_config"`
	ForceWindow           bool   `json:"force_window"`
	KeepOpen              bool   `json:"keep_open"`
	AutoPlayNext          bool   `json:"auto_play_next"`
	RememberWindowSize    bool   `json:"remember_window_size"`
	SeekStepSeconds       int    `json:"seek_step_seconds"`
	VolumeStep            int    `json:"volume_step"`
	RefreshIntervalMillis int    `json:"refresh_interval_millis"`
	WindowWidth           int    `json:"window_width"`
	WindowHeight          int    `json:"window_height"`
}

// DefaultSettings returns a pragmatic GUI configuration.
func DefaultSettings() Settings {
	return Settings{
		ForceWindow:           true,
		AutoPlayNext:          true,
		RememberWindowSize:    true,
		SeekStepSeconds:       10,
		VolumeStep:            5,
		RefreshIntervalMillis: 250,
		WindowWidth:           1280,
		WindowHeight:          820,
	}
}

// SeekStep returns the configured seek duration.
func (s Settings) SeekStep() time.Duration {
	return time.Duration(s.normalized().SeekStepSeconds) * time.Second
}

// RefreshInterval returns the configured refresh interval.
func (s Settings) RefreshInterval() time.Duration {
	return time.Duration(s.normalized().RefreshIntervalMillis) * time.Millisecond
}

// LoadSettings restores GUI settings from disk.
func LoadSettings(appID string) Settings {
	path, err := settingsPath(appID)
	if err != nil {
		return DefaultSettings()
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return DefaultSettings()
	}

	var settings Settings
	if err := json.Unmarshal(data, &settings); err != nil {
		return DefaultSettings()
	}
	return settings.normalized()
}

// SaveSettings persists GUI settings to disk.
func SaveSettings(appID string, settings Settings) error {
	path, err := settingsPath(appID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	settings = settings.normalized()
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func (s Settings) normalized() Settings {
	defaults := DefaultSettings()
	if s.SeekStepSeconds <= 0 {
		s.SeekStepSeconds = defaults.SeekStepSeconds
	}
	if s.VolumeStep <= 0 {
		s.VolumeStep = defaults.VolumeStep
	}
	if s.RefreshIntervalMillis <= 0 {
		s.RefreshIntervalMillis = defaults.RefreshIntervalMillis
	}
	if s.WindowWidth <= 0 {
		s.WindowWidth = defaults.WindowWidth
	}
	if s.WindowHeight <= 0 {
		s.WindowHeight = defaults.WindowHeight
	}
	if !s.ForceWindow && !s.KeepOpen && !s.AutoPlayNext && !s.RememberWindowSize && s.SeekStepSeconds == defaults.SeekStepSeconds && s.VolumeStep == defaults.VolumeStep && s.RefreshIntervalMillis == defaults.RefreshIntervalMillis && s.WindowWidth == defaults.WindowWidth && s.WindowHeight == defaults.WindowHeight {
		// Zero-value booleans should fall back to defaults on first run.
		s.ForceWindow = defaults.ForceWindow
		s.AutoPlayNext = defaults.AutoPlayNext
		s.RememberWindowSize = defaults.RememberWindowSize
	}
	return s
}

func settingsPath(appID string) (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	name := sanitizeID(appID)
	if name == "" {
		name = "gomp-gui"
	}
	return filepath.Join(configDir, name, "settings.json"), nil
}

func sanitizeID(value string) string {
	replacer := strings.NewReplacer("/", "_", `\\`, "_", ":", "_", " ", "_")
	return strings.Trim(replacer.Replace(strings.TrimSpace(value)), "._")
}
