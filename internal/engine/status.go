package engine

import (
	"context"
	"fmt"
	"slices"
)

// Status is how much of a label is in place, from running its checks.
type Status struct {
	Done    bool // all own checks pass and everything it needs is done
	Passed  int  // own steps whose check passes
	Checked int  // own steps that have a check
}

func (s Status) String() string {
	switch {
	case s.Done:
		return "done"
	case s.Passed > 0 && s.Passed < s.Checked:
		return fmt.Sprintf("not done (%d of %d steps)", s.Passed, s.Checked)
	}
	return "not done"
}

// Roots returns the labels nothing else needs, sorted by name.
func Roots(labels map[string]Label) []string {
	needed := map[string]bool{}
	for _, l := range labels {
		for _, n := range l.Needs {
			needed[n] = true
		}
	}
	var roots []string
	for name := range labels {
		if !needed[name] {
			roots = append(roots, name)
		}
	}
	slices.Sort(roots)
	return roots
}

// Statuses runs the checks of names and everything they need, each once.
// Steps without a check can't be checked and don't count. Labels must be
// valid (see Order).
func (e *Engine) Statuses(ctx context.Context, labels map[string]Label, names []string) map[string]Status {
	out := map[string]Status{}
	var visit func(name string) Status
	visit = func(name string) Status {
		if s, ok := out[name]; ok {
			return s
		}
		var s Status
		for _, st := range labels[name].Steps {
			if st.Check == "" {
				continue
			}
			s.Checked++
			if e.Shell.Run(ctx, st.script(st.Check), nil) == nil {
				s.Passed++
			}
		}
		s.Done = s.Passed == s.Checked
		for _, n := range labels[name].Needs {
			if !visit(n).Done {
				s.Done = false
			}
		}
		out[name] = s
		return s
	}
	for _, name := range names {
		visit(name)
	}
	return out
}

// foldAt is how many parts List shows under a label when folding.
const foldAt = 3

// List prints each of names (all roots when empty) with its status, and under
// it everything it pulls in, in the order they'd be applied. With fold, only
// the first foldAt parts are shown, when hiding the rest saves lines.
func (e *Engine) List(ctx context.Context, labels map[string]Label, names []string, fold bool) error {
	all := make([]string, 0, len(labels))
	for name := range labels {
		all = append(all, name)
	}
	if _, err := Order(labels, all); err != nil {
		return err
	}
	if len(names) == 0 {
		names = Roots(labels)
	} else if _, err := Order(labels, names); err != nil {
		return err
	}
	width := 0
	for name := range labels {
		width = max(width, len(name)+2)
	}

	status := e.Statuses(ctx, labels, names)
	if ctx.Err() != nil {
		return ErrInterrupted
	}
	for _, name := range names {
		fmt.Fprintf(e.Out, "%s   %s\n", e.paint(bold, fmt.Sprintf("%-*s", width, name)), e.status(status[name]))
		order, _ := Order(labels, []string{name})
		parts := order[:len(order)-1]
		hidden := 0
		if fold && len(parts) > foldAt+1 {
			parts, hidden = parts[:foldAt], len(parts)-foldAt
		}
		for _, l := range parts {
			fmt.Fprintf(e.Out, "  %-*s   %s\n", width-2, l.Name, e.status(status[l.Name]))
		}
		if hidden > 0 {
			fmt.Fprintln(e.Out, e.paint(dim, fmt.Sprintf("  ... %d more", hidden)))
		}
	}
	return nil
}

// status shows s with a mark: green when done, yellow when partly done, red
// otherwise.
func (e *Engine) status(s Status) string {
	switch {
	case s.Done:
		return e.paint(green, "✓ "+s.String())
	case s.Passed > 0:
		return e.paint(yellow, "✗ "+s.String())
	}
	return e.paint(red, "✗ "+s.String())
}
