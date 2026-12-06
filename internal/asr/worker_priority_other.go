//go:build !windows

package asr

import "os/exec"

func configureWorkerCmd(cmd *exec.Cmd) {}
