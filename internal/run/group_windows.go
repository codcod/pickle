//go:build windows

package run

import (
	"errors"
	"os/exec"
	"syscall"
)

// Windows has no process groups to signal; only the direct child is reached.
func ownGroup(*exec.Cmd) {}

// groupAlive finds nothing here, so only cmd itself and its output count.
func groupAlive(*exec.Cmd) bool { return false }

func signalGroup(cmd *exec.Cmd, sig syscall.Signal) error {
	if cmd.Process == nil {
		return errors.New("not started")
	}
	return cmd.Process.Signal(sig)
}
