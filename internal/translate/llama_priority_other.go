//go:build !windows

package translate

import "os/exec"

func configureLlamaCmd(cmd *exec.Cmd) {}
