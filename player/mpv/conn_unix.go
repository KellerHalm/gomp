//go:build !windows

package mpv

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"
)

func defaultIPCPath() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("gomp-%d.sock", time.Now().UnixNano()))
}

func normalizeIPCPath(path string) string {
	if path == "" {
		return defaultIPCPath()
	}

	return path
}

func dialIPC(ctx context.Context, path string) (net.Conn, error) {
	var dialer net.Dialer
	return dialer.DialContext(ctx, "unix", path)
}

func cleanupIPCPath(path string) error {
	if path == "" {
		return nil
	}

	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}

	return nil
}
