//go:build !windows

package tui

func enableANSI() (func(), error) {
	return func() {}, nil
}
