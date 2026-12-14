//go:build !windows

package app

import "errors"

func windowsInhibit() (func(), error) { return nil, errors.New("not windows") }
