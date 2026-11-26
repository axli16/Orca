//go:build !windows

package ipc

import (
	"errors"
	"net"
	"os"
	"path/filepath"

	"github.com/axli16/orca/orcad/internal/config"
)

func defaultAddr() (string, error) {
	d, err := config.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "orcad.sock"), nil
}

func ListenAt(addr string) (net.Listener, error) {
	if c, err := net.Dial("unix", addr); err == nil {
		c.Close()
		return nil, errors.New("orcad already running")
	}
	os.Remove(addr) // stale socket
	l, err := net.Listen("unix", addr)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(addr, 0o600); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

func DialAt(addr string) (net.Conn, error) { return net.Dial("unix", addr) }
