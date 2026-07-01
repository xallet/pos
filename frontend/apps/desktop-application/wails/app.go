package main

import (
	"context"
	"os"
	"runtime"
)

type App struct {
	ctx context.Context
}

type HostInfo struct {
	Name      string `json:"name"`
	Platform  string `json:"platform"`
	Arch      string `json:"arch"`
	Workspace string `json:"workspace"`
}

func NewApp() *App {
	return &App{}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

func (a *App) GetHostInfo() HostInfo {
	workspace, _ := os.Getwd()

	return HostInfo{
		Name:      "Xallet Desktop",
		Platform:  runtime.GOOS,
		Arch:      runtime.GOARCH,
		Workspace: workspace,
	}
}
