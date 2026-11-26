package session

import (
	"os"
	"os/exec"
	"strconv"
)

// killTree ends the process and its children.
func killTree(p *os.Process) error {
	if err := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(p.Pid)).Run(); err != nil {
		return p.Kill()
	}
	return nil
}
