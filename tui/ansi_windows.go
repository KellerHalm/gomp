//go:build windows

package tui

import (
	"os"

	"golang.org/x/sys/windows"
)

func enableANSI() (func(), error) {
	handle := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(handle, &mode); err != nil {
		return func() {}, nil
	}

	nextMode := mode | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING
	if err := windows.SetConsoleMode(handle, nextMode); err != nil {
		return nil, err
	}

	return func() {
		_ = windows.SetConsoleMode(handle, mode)
	}, nil
}
