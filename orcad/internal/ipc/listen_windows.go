//go:build windows

package ipc

import (
	"net"
	"os/user"
	"regexp"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

func defaultAddr() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return `\\.\pipe\orcad-` + unsafeName.ReplaceAllString(u.Username, "_"), nil
}

// ListenAt fails if the pipe already exists (go-winio sets FILE_FLAG_FIRST_PIPE_INSTANCE).
func ListenAt(addr string) (net.Listener, error) {
	tu, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return winio.ListenPipe(addr, &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;" + tu.User.Sid.String() + ")",
		InputBufferSize:    64 * 1024, // default 0 makes writes block until the peer reads
		OutputBufferSize:   64 * 1024,
	})
}

func DialAt(addr string) (net.Conn, error) { return winio.DialPipe(addr, nil) }
