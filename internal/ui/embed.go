package ui

import "embed"

//go:embed index.html
var IndexHTML []byte

//go:embed mini.html
var MiniHTML []byte

//go:embed logos/*
var LogosFS embed.FS
