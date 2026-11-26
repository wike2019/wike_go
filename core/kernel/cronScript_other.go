//go:build !unix

package kernel

import "os/exec"

func killProcessGroupOnCancel(*exec.Cmd) {}
