package engine

import (
	"context"
	"io"
	"os/exec"
)

// ExecShell runs commands with sh -ec, so a multi-line command stops at its
// first failing line. Commands with an output writer also get Stdin; sudo asks
// for passwords on the terminal itself, so that works with output hidden.
//
// ctx is not used to kill the command: Ctrl+C already reaches it from the
// terminal, and a command like pacman must be left to handle that itself
// rather than be killed halfway through. The caller checks ctx afterwards.
type ExecShell struct {
	Stdin io.Reader
}

func (s ExecShell) Run(_ context.Context, cmd string, out io.Writer) error {
	c := exec.Command("sh", "-ec", cmd)
	if out != nil {
		c.Stdin, c.Stdout, c.Stderr = s.Stdin, out, out
	}
	return c.Run()
}
