//go:build !windows

package deps

import "os/exec"

func hideWindow(_ *exec.Cmd) {}
