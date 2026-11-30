//go:build !unix

package plan

import "os/exec"

func setProcessGroup(*exec.Cmd) {}
