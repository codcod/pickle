//go:build unix

package run

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// ownGroup starts cmd in a session of its own, so that signalGroup reaches
// everything it starts. Without a terminal, a prompt fails instead of waiting.
func ownGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// groupAlive reports whether anything in cmd's group still runs. Zombies do not
// count: in a Linux container without an init nobody ever collects them.
func groupAlive(cmd *exec.Cmd) bool {
	if errors.Is(signalGroup(cmd, 0), syscall.ESRCH) {
		return false
	}
	stats, _ := filepath.Glob("/proc/[0-9]*/stat")
	for _, path := range stats {
		text, _ := os.ReadFile(path)
		// pid (name) state parent group …, and the name may hold anything.
		f := strings.Fields(string(text[strings.LastIndex(string(text), ")")+1:]))
		if len(f) > 2 && f[2] == strconv.Itoa(cmd.Process.Pid) && f[0] != "Z" && f[0] != "X" {
			return true
		}
	}
	return len(stats) == 0 // no /proc to ask, as on macOS
}

func signalGroup(cmd *exec.Cmd, sig syscall.Signal) error {
	if cmd.Process == nil {
		return errors.New("not started")
	}
	return syscall.Kill(-cmd.Process.Pid, sig)
}
