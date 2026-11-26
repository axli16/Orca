//go:build !windows

package session

import "os"

// shortcut: kills only the claude process; children exit on stdin EOF. Use a process group if a child outlives it.
func killTree(p *os.Process) error { return p.Kill() }
