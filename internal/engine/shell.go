package engine

import (
	"context"
	"io"
	"os/exec"
)

// ExecShell runs commands with sh -ec, so a multi-line command stops at its
// first failing line. Commands that aren't quiet are wired to Stdin, Stdout
// and Stderr, so prompts and progress reach the user.
//
// ctx is not used to kill the command: Ctrl+C already reaches it from the
// terminal, and a command like pacman must be left to handle that itself
// rather than be killed halfway through. The caller checks ctx afterwards.
type ExecShell struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
}

func (s ExecShell) Run(_ context.Context, cmd string, quiet bool) error {
	c := exec.Command("sh", "-ec", cmd)
	if !quiet {
		c.Stdin, c.Stdout, c.Stderr = s.Stdin, s.Stdout, s.Stderr
	}
	return c.Run()
}
