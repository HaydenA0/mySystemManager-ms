package engine

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

// fakeShell simulates a system: a check passes when it is in done, and running
// a command marks the check in effects as done.
type fakeShell struct {
	done    map[string]bool
	effects map[string]string // run command -> check it makes pass
	ran     []string
}

func (f *fakeShell) Run(_ context.Context, cmd string, quiet bool) error {
	if quiet {
		if f.done[cmd] {
			return nil
		}
		return errors.New("exit 1")
	}
	f.ran = append(f.ran, cmd)
	if check, ok := f.effects[cmd]; ok {
		f.done[check] = true
	}
	return nil
}

func names(ls []Label) []string {
	var out []string
	for _, l := range ls {
		out = append(out, l.Name)
	}
	return out
}

func TestOrderPutsNeedsFirstOnce(t *testing.T) {
	labels := map[string]Label{
		"qemu":           {Name: "qemu"},
		"libvirt":        {Name: "libvirt", Needs: []string{"qemu"}},
		"virt-manager":   {Name: "virt-manager", Needs: []string{"libvirt"}},
		"virtualization": {Name: "virtualization", Needs: []string{"qemu", "libvirt", "virt-manager"}},
	}
	got, err := Order(labels, []string{"virtualization", "qemu"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"qemu", "libvirt", "virt-manager", "virtualization"}
	if !slices.Equal(names(got), want) {
		t.Fatalf("got %v, want %v", names(got), want)
	}
}

func TestOrderUnknownLabel(t *testing.T) {
	labels := map[string]Label{"nvim": {Name: "nvim", Needs: []string{"dotfiles"}}}
	_, err := Order(labels, []string{"nvim"})
	if err == nil || !strings.Contains(err.Error(), `unknown label "dotfiles" (needed by "nvim")`) {
		t.Fatalf("got %v", err)
	}
}

func TestOrderCycle(t *testing.T) {
	labels := map[string]Label{
		"a": {Name: "a", Needs: []string{"b"}},
		"b": {Name: "b", Needs: []string{"a"}},
	}
	_, err := Order(labels, []string{"a"})
	if err == nil || !strings.Contains(err.Error(), "cycle: a -> b -> a") {
		t.Fatalf("got %v", err)
	}
}

func TestApplySkipsDoneAndRunsTheRest(t *testing.T) {
	sh := &fakeShell{
		done:    map[string]bool{"pacman -Q qemu-full": true},
		effects: map[string]string{"pacman -S libvirt": "pacman -Q libvirt"},
	}
	e := &Engine{Shell: sh, Out: io.Discard}
	err := e.Apply(context.Background(), []Label{
		{Name: "qemu", Steps: []Step{{Check: "pacman -Q qemu-full", Run: "pacman -S qemu-full"}}},
		{Name: "libvirt", Steps: []Step{{Check: "pacman -Q libvirt", Run: "pacman -S libvirt"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"pacman -S libvirt"}; !slices.Equal(sh.ran, want) {
		t.Fatalf("ran %v, want %v", sh.ran, want)
	}
}

func TestApplyFailsWhenCheckStillFailsAfterRun(t *testing.T) {
	sh := &fakeShell{done: map[string]bool{}}
	e := &Engine{Shell: sh, Out: io.Discard}
	err := e.Apply(context.Background(), []Label{
		{Name: "steam", Steps: []Step{
			{Check: "pacman-conf --repo-list | grep -qx multilib", Run: "sed -i ... /etc/pacman.conf"},
			{Check: "pacman -Q steam", Run: "pacman -Syu steam"},
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "still fails") {
		t.Fatalf("got %v", err)
	}
	if want := []string{"sed -i ... /etc/pacman.conf"}; !slices.Equal(sh.ran, want) {
		t.Fatalf("ran %v, want %v (must stop at the failed step)", sh.ran, want)
	}
}

func TestApplyStepWithoutCheckAlwaysRuns(t *testing.T) {
	sh := &fakeShell{done: map[string]bool{}}
	e := &Engine{Shell: sh, Out: io.Discard}
	l := []Label{{Name: "nvim", Steps: []Step{{Run: `nvim --headless "+Lazy! restore" +qa`}}}}
	for range 2 {
		if err := e.Apply(context.Background(), l); err != nil {
			t.Fatal(err)
		}
	}
	if len(sh.ran) != 2 {
		t.Fatalf("ran %v, want it twice", sh.ran)
	}
}

func TestDryRunNeverRuns(t *testing.T) {
	sh := &fakeShell{done: map[string]bool{}}
	var out strings.Builder
	e := &Engine{Shell: sh, Out: &out, DryRun: true}
	err := e.Apply(context.Background(), []Label{
		{Name: "qemu", Steps: []Step{{Check: "pacman -Q qemu-full", Run: "pacman -S qemu-full"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sh.ran) != 0 {
		t.Fatalf("dry run ran %v", sh.ran)
	}
	if !strings.Contains(out.String(), "would run  pacman -S qemu-full") {
		t.Fatalf("output:\n%s", out.String())
	}
}
