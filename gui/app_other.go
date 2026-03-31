//go:build !windows

package gui

import (
	"context"
	"fmt"
)

type App struct{}

func Run(context.Context, Options) error {
	return fmt.Errorf("gui is only supported on Windows in this build")
}

func New(context.Context, Options) (*App, error) {
	return nil, fmt.Errorf("gui is only supported on Windows in this build")
}

func (a *App) ShowAndRun() {}

func (a *App) Close() error { return nil }
