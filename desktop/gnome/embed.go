package gnome

import "embed"

// ExtensionFS embeds the native GNOME Shell 45-50+ Top Bar extension files directly into the unburn binary.
//
//go:embed unburn@unburn.app/*
var ExtensionFS embed.FS
