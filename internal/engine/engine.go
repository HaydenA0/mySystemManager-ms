// Package engine brings the system to the state described by labels: for each
// step it runs the check, and only if the check fails, runs the step.
package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// Step is one unit of work. Check is a shell command that exits 0 when the
// step is already done; Run makes it done. A step with no Check always runs.
type Step struct {
	Check string
	Run   string
	Root  string // when set, both run from this folder, with $ROOT set to it
}

// script is cmd as the shell runs it: from s.Root, when the step has one.
func (s Step) script(cmd string) string {
	if s.Root == "" {
		return cmd
	}
	return "export ROOT=" + quote(s.Root) + "\ncd \"$ROOT\"\n" + cmd
}

// quote makes s a single shell word.
func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Label is a named thing to have on the system (qemu, nvim, virtualization).
// Its Needs are applied before it; a label may have Needs and no Steps.
type Label struct {
	Name  string
	Needs []string
	Steps []Step
}

// Shell runs a shell command; a nil error means it exited 0. Its output goes
// to out, or nowhere when out is nil (used for checks).
type Shell interface {
	Run(ctx context.Context, cmd string, out io.Writer) error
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
//
// The output of commands is hidden: Live shows a running one as a spinner and
// its latest line (Out must be a terminal of Width columns), and a step that
// fails shows the end of its output. Verbose shows all output instead. All of
// it also goes to Log, when set.
type Engine struct {
	Shell   Shell
	Out     io.Writer
	Log     io.Writer
	DryRun  bool // only run checks, and report what would run
	Color   bool // ANSI colors in reports
	Live    bool
	Width   int
	Verbose bool
}

// Apply applies labels in the given order (see Order), stopping at the first
// step that fails. After a step runs, its check is run again to confirm it
// actually worked. When ctx is cancelled (Ctrl+C), the command running is
// left to finish and Apply stops before the next one.
func (e *Engine) Apply(ctx context.Context, labels []Label) error {
	for _, l := range labels {
		fmt.Fprintln(e.Out, e.paint(bold, l.Name))
		for _, s := range l.Steps {
			if err := e.step(ctx, s); err != nil {
				return fmt.Errorf("%s: %w", l.Name, err)
			}
		}
	}
	return nil
}

// ErrInterrupted is returned when ctx is cancelled while applying.
var ErrInterrupted = errors.New("interrupted; run again to continue")

func (e *Engine) step(ctx context.Context, s Step) error {
	if ctx.Err() != nil {
		return ErrInterrupted
	}
	if s.Check != "" {
		err := e.Shell.Run(ctx, s.script(s.Check), nil)
		// an interrupted check fails, but that says nothing about the system
		if ctx.Err() != nil {
			return ErrInterrupted
		}
		if err == nil {
			e.report(green, "✓ ok", s.Check)
			return nil
		}
	}
	if e.DryRun {
		e.report(cyan, "○ would run", s.Run)
		return nil
	}
	p, err := e.run(ctx, s.Run, s.script(s.Run))
	if ctx.Err() != nil {
		return ErrInterrupted
	}
	if err != nil {
		e.showOutput(p)
		return fmt.Errorf("step failed: %w", err)
	}
	if s.Check != "" {
		err := e.Shell.Run(ctx, s.script(s.Check), nil)
		if ctx.Err() != nil {
			return ErrInterrupted
		}
		if err != nil {
			e.showOutput(p)
			return errors.New("step ran, but its check still fails")
		}
	}
	return nil
}

var sudo = regexp.MustCompile(`\bsudo\b`)

// run runs a step's command, shown as cmd and run as script, its output shown
// as Live, Verbose or neither says. The returned progress holds the output; it
// is nil with Verbose.
func (e *Engine) run(ctx context.Context, cmd, script string) (*progress, error) {
	if e.Log != nil {
		fmt.Fprintf(e.Log, "\n== %s\n", cmd)
	}
	if e.Verbose {
		e.report(yellow, "▶ run", cmd)
		out := e.Out
		if e.Log != nil {
			out = io.MultiWriter(e.Out, e.Log)
		}
		return nil, e.Shell.Run(ctx, script, out)
	}

	p := &progress{log: e.Log}
	if !e.Live {
		e.report(yellow, "▶ run", cmd)
		return p, e.Shell.Run(ctx, script, p)
	}
	if sudo.MatchString(cmd) {
		// ask for the password now: the live view would draw over sudo's prompt
		if err := e.Shell.Run(ctx, "sudo -v", e.Out); err != nil {
			return p, fmt.Errorf("sudo: %w", err)
		}
	}
	err := e.runLive(ctx, cmd, script, p)
	if err != nil {
		e.report(red, "✗ failed", cmd)
	} else {
		e.report(green, "✓ ran", cmd)
	}
	return p, err
}

// failTail is how many lines of a failed step's output are shown.
const failTail = 20

// showOutput prints the end of a failed step's output in red.
func (e *Engine) showOutput(p *progress) {
	if p == nil {
		return // Verbose: already shown
	}
	for _, l := range p.tail(failTail) {
		fmt.Fprintln(e.Out, e.paint(red, strings.Repeat(" ", 15)+l))
	}
}

// report prints a step's status and command, keeping the lines of a
// multi-line command aligned.
func (e *Engine) report(style, status, cmd string) {
	cmd = strings.ReplaceAll(cmd, "\n", "\n"+strings.Repeat(" ", 15))
	fmt.Fprintf(e.Out, "  %s  %s\n", e.paint(style, fmt.Sprintf("%-11s", status)), cmd)
}
