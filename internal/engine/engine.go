// Package engine brings the system to the state described by labels: for each
// step it runs the check, and only if the check fails, runs the step.
package engine

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// Step is one unit of work. Check is a shell command that exits 0 when the
// step is already done; Run makes it done. A step with no Check always runs.
type Step struct {
	Check string
	Run   string
}

// Label is a named thing to have on the system (qemu, nvim, virtualization).
// Its Needs are applied before it; a label may have Needs and no Steps.
type Label struct {
	Name  string
	Needs []string
	Steps []Step
}

// Shell runs a shell command; a nil error means it exited 0. When quiet is
// true the command's output is hidden (used for checks).
type Shell interface {
	Run(ctx context.Context, cmd string, quiet bool) error
}

// Order returns the labels needed to apply targets, each one after everything
// it needs and each one once. It fails on unknown labels and on cycles.
func Order(labels map[string]Label, targets []string) ([]Label, error) {
	const (
		visiting = 1
		done     = 2
	)
	state := map[string]int{}
	var order []Label
	var path []string

	var visit func(name, neededBy string) error
	visit = func(name, neededBy string) error {
		switch state[name] {
		case done:
			return nil
		case visiting:
			return fmt.Errorf("cycle: %s -> %s", strings.Join(path, " -> "), name)
		}
		l, ok := labels[name]
		if !ok {
			if neededBy == "" {
				return fmt.Errorf("unknown label %q", name)
			}
			return fmt.Errorf("unknown label %q (needed by %q)", name, neededBy)
		}
		state[name] = visiting
		path = append(path, name)
		for _, n := range l.Needs {
			if err := visit(n, name); err != nil {
				return err
			}
		}
		path = path[:len(path)-1]
		state[name] = done
		order = append(order, l)
		return nil
	}

	for _, t := range targets {
		if err := visit(t, ""); err != nil {
			return nil, err
		}
	}
	return order, nil
}

// Engine applies labels through a Shell, reporting each step to Out.
// With DryRun it only runs checks and reports what would run.
type Engine struct {
	Shell  Shell
	Out    io.Writer
	DryRun bool
}

// Apply applies labels in the given order (see Order), stopping at the first
// step that fails. After a step runs, its check is run again to confirm it
// actually worked.
func (e *Engine) Apply(ctx context.Context, labels []Label) error {
	for _, l := range labels {
		fmt.Fprintln(e.Out, l.Name)
		for _, s := range l.Steps {
			if err := e.step(ctx, s); err != nil {
				return fmt.Errorf("%s: %w", l.Name, err)
			}
		}
	}
	return nil
}

func (e *Engine) step(ctx context.Context, s Step) error {
	if s.Check != "" && e.Shell.Run(ctx, s.Check, true) == nil {
		e.report("ok", s.Check)
		return nil
	}
	if e.DryRun {
		e.report("would run", s.Run)
		return nil
	}
	e.report("run", s.Run)
	if err := e.Shell.Run(ctx, s.Run, false); err != nil {
		return fmt.Errorf("%q failed: %w", s.Run, err)
	}
	if s.Check != "" && e.Shell.Run(ctx, s.Check, true) != nil {
		return fmt.Errorf("%q ran but check %q still fails", s.Run, s.Check)
	}
	return nil
}

// report prints a step's status and command, keeping the lines of a
// multi-line command aligned.
func (e *Engine) report(status, cmd string) {
	cmd = strings.ReplaceAll(cmd, "\n", "\n"+strings.Repeat(" ", 13))
	fmt.Fprintf(e.Out, "  %-9s  %s\n", status, cmd)
}
