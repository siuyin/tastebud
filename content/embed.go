// Package content embeds the static web assets into the binary.
package content

import "embed"

//go:embed web/*
var Web embed.FS
