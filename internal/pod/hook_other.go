//go:build !unix

package pod

import "os/exec"

func isolate(cmd *exec.Cmd) {}
