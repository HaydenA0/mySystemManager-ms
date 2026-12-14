package engine

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// countingShell passes the checks in done and counts how often each runs.
type countingShell struct {
	done  map[string]bool
	calls map[string]int
}

func (c *countingShell) Run(_ context.Context, cmd string, _ bool) error {
	c.calls[cmd]++
	if c.done[cmd] {
		return nil
	}
	return context.Canceled // any error: check fails
}

func virtLabels() map[string]Label {
	return map[string]Label{
		"qemu": {Name: "qemu", Steps: []Step{{Check: "q", Run: "x"}}},
		"libvirt": {Name: "libvirt", Needs: []string{"qemu"}, Steps: []Step{
			{Check: "l1", Run: "x"}, {Check: "l2", Run: "x"}, {Check: "l3", Run: "x"}, {Run: "no check"},
		}},
		"virt-manager":   {Name: "virt-manager", Needs: []string{"libvirt"}, Steps: []Step{{Check: "v", Run: "x"}}},
		"virtualization": {Name: "virtualization", Needs: []string{"qemu", "libvirt", "virt-manager"}},
		"dotfiles":       {Name: "dotfiles", Steps: []Step{{Check: "d", Run: "x"}}},
		"nvim":           {Name: "nvim", Needs: []string{"dotfiles"}, Steps: []Step{{Check: "n", Run: "x"}}},
		"gammastep":      {Name: "gammastep", Steps: []Step{{Check: "g", Run: "x"}}},
	}
}

func TestRoots(t *testing.T) {
	got := Roots(virtLabels())
	if want := []string{"gammastep", "nvim", "virtualization"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestList(t *testing.T) {
	sh := &countingShell{
		done:  map[string]bool{"q": true, "l1": true, "l2": true, "d": true, "n": true, "g": true},
		calls: map[string]int{},
	}
	var out strings.Builder
	e := &Engine{Shell: sh, Out: &out}
	if err := e.List(context.Background(), virtLabels()); err != nil {
		t.Fatal(err)
	}
	want := `gammastep          done
nvim               done
  dotfiles         done
virtualization     not done
  qemu             done
  libvirt          not done (2 of 3 steps)
  virt-manager     not done
`
	if out.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out.String(), want)
	}
	for cmd, n := range sh.calls {
		if n != 1 {
			t.Errorf("check %q ran %d times, want once", cmd, n)
		}
	}
	if sh.calls["no check"] != 0 {
		t.Error("List ran a step's run command")
	}
}

func TestStatusNotDoneWhenANeedIsNot(t *testing.T) {
	sh := &countingShell{done: map[string]bool{"n": true}, calls: map[string]int{}}
	e := &Engine{Shell: sh}
	got := e.Statuses(context.Background(), virtLabels())["nvim"]
	if got.Done || got.String() != "not done" {
		t.Fatalf("got %+v (%s)", got, got)
	}
}

func TestListRejectsCycles(t *testing.T) {
	// a cycle with no root would otherwise be silently invisible
	e := &Engine{Shell: &countingShell{calls: map[string]int{}}, Out: &strings.Builder{}}
	err := e.List(context.Background(), map[string]Label{
		"a": {Name: "a", Needs: []string{"b"}},
		"b": {Name: "b", Needs: []string{"a"}},
	})
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("got %v", err)
	}
}
