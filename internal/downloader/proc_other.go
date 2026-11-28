//go:build !windows

package downloader

import (
	"os/exec"
	"time"
)

func hideWindow(_ *exec.Cmd) {}

func configureCmdCancel(cmd *exec.Cmd) {
	cmd.WaitDelay = 2 * time.Second
}
