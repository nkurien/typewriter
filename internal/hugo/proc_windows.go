//go:build windows

package hugo

import (
	"os/exec"
	"time"
)

func configureProcessGroup(_ *exec.Cmd) {}

func terminateProcessGroup(cmd *exec.Cmd, doneCh <-chan struct{}) {
	_ = cmd.Process.Kill()

	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
	}
}
