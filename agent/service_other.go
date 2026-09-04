//go:build !windows

package main

import (
	"context"
	"errors"
)

func isWindowsService() (bool, error) {
	return false, nil
}

func runAsService(name string, run func(ctx context.Context)) error {
	return errors.New("windows service mode is only supported on windows")
}
