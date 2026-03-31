package mpv

import (
	"fmt"
	"strings"
	"time"
)

const (
	defaultBinary         = "mpv"
	defaultReadyTimeout   = 5 * time.Second
	defaultResponseBuffer = 16
)

// Config controls how the mpv backend is started.
type Config struct {
	Binary        string
	IPCPath       string
	WorkingDir    string
	ExtraArgs     []string
	VideoOutput   string
	AudioOutput   string
	UseUserConfig bool
	ReadyTimeout  time.Duration
}

func (c Config) withDefaults() Config {
	if c.Binary == "" {
		c.Binary = defaultBinary
	}
	if c.ReadyTimeout <= 0 {
		c.ReadyTimeout = defaultReadyTimeout
	}

	return c
}

func (c Config) startupArgs(ipcPath string) []string {
	args := []string{
		"--idle=yes",
		"--input-terminal=no",
		"--terminal=no",
		"--msg-level=all=warn",
		"--input-ipc-server=" + ipcPath,
	}

	if !c.UseUserConfig {
		args = append(args, "--no-config")
	}
	if c.VideoOutput != "" {
		args = append(args, "--vo="+c.VideoOutput)
	}
	if c.AudioOutput != "" {
		args = append(args, "--ao="+c.AudioOutput)
	}

	args = append(args, c.ExtraArgs...)

	return args
}

func formatLoadOptions(options map[string]string) string {
	if len(options) == 0 {
		return ""
	}

	parts := make([]string, 0, len(options))
	for key, value := range options {
		parts = append(parts, fmt.Sprintf("%s=%s", key, value))
	}

	return strings.Join(parts, ",")
}
