//go:build !linux

package tray

import "github.com/ArturInspector/unburn/internal/server"

func Start(_ *server.Server, _ string, _ <-chan struct{}) {}
