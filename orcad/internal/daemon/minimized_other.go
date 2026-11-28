//go:build !windows

package daemon

import "errors"

func startMinimized(string, ...string) error { return errors.New("not supported") }
