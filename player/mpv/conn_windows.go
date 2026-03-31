//go:build windows

package mpv

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/Microsoft/go-winio"
)

func defaultIPCPath() string {
	return fmt.Sprintf(`\\.\pipe\gomp-%d`, time.Now().UnixNano())
}

func normalizeIPCPath(path string) string {
	if path == "" {
		return defaultIPCPath()
	}
	if strings.HasPrefix(path, `\\.\pipe\`) {
		return path
	}

	trimmed := strings.TrimLeft(path, `\/`)
	return `\\.\pipe\` + trimmed
}

func dialIPC(ctx context.Context, path string) (net.Conn, error) {
	return winio.DialPipeContext(ctx, path)
}

func cleanupIPCPath(string) error {
	return nil
}
