package utils

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"time"
)

const terminationGrace = 30 * time.Second

func RunCommand(ctx context.Context, dirName, commit string, timeout time.Duration, command string, args ...string) error {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, command, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Dir = dirName
	cmd.Env = append(os.Environ(), "GINX_COMMIT="+commit)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = terminationGrace
	return cmd.Run()
}
