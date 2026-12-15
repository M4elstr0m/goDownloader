package godownloader

import (
	"embed"
)

//go:embed assets/godownloader.png
var Icon []byte

// IconSizes holds the logo pre-scaled to 16, 24, 32, 48, 64, 128 and 256 pixels so desktops never have to scale it down themselves.
//
//go:embed assets/icons/*.png
var IconSizes embed.FS

//go:embed assets/godownloader.svg
var IconSVG []byte

//go:embed DISCLAIMER.md
var Disclaimer string

const Unofficial = "goDownloader is an unofficial project. It is not affiliated with, endorsed by or connected to AppWork GmbH or JDownloader."

const Credits = "Behavior and layout are modelled on JDownloader 2 (GPLv3) by AppWork GmbH and the JDownloader contributors, whom we credit here. goDownloader is a new implementation in Go, released under AGPLv3."
