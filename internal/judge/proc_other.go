//go:build !windows

package judge

import "os/exec"

func setProcAttr(cmd *exec.Cmd) {}
