package godownloader

import _ "embed"

//go:embed assets/godownloader.png
var Icon []byte

//go:embed assets/godownloader.svg
var IconSVG []byte

//go:embed DISCLAIMER.md
var Disclaimer string

const Unofficial = "goDownloader is an unofficial project. It is not affiliated with, endorsed by or connected to AppWork GmbH or JDownloader."

const Credits = "Behavior and layout are modelled on JDownloader 2 (GPLv3) by AppWork GmbH and the JDownloader contributors, whom we credit here. goDownloader is a new implementation in Go, released under AGPLv3."
