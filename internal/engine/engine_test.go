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

func (f *fakeShell) Run(_ context.Context, cmd string, out io.Writer) error {
	if out == nil {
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
	if !strings.Contains(out.String(), "○ would run  pacman -S qemu-full") {
		t.Fatalf("output:\n%s", out.String())
	}
}

// interruptingShell cancels the context while running the command at, as
// Ctrl+C would; the command then fails, as an interrupted one does.
type interruptingShell struct {
	fakeShell
	at     string
	cancel context.CancelFunc
}

func (s *interruptingShell) Run(ctx context.Context, cmd string, out io.Writer) error {
	if cmd == s.at {
		s.cancel()
		if out != nil {
			s.ran = append(s.ran, cmd)
		}
		return errors.New("interrupted")
	}
	return s.fakeShell.Run(ctx, cmd, out)
}

func TestApplyInterrupted(t *testing.T) {
	labels := []Label{
		{Name: "libvirt", Steps: []Step{
			{Check: "pacman -Q libvirt", Run: "pacman -S libvirt"},
			{Check: "systemctl is-active libvirtd", Run: "systemctl enable --now libvirtd"},
		}},
	}
	for _, at := range []string{"pacman -Q libvirt", "pacman -S libvirt"} {
		ctx, cancel := context.WithCancel(context.Background())
		sh := &interruptingShell{fakeShell: fakeShell{done: map[string]bool{}}, at: at, cancel: cancel}
		e := &Engine{Shell: sh, Out: io.Discard}
		err := e.Apply(ctx, labels)
		if !errors.Is(err, ErrInterrupted) {
			t.Errorf("interrupted at %q: got %v", at, err)
		}
		// an interrupted check must not count as "not done" and lead to a run;
		// an interrupted run must not be followed by the next step
		want := []string(nil)
		if at == "pacman -S libvirt" {
			want = []string{"pacman -S libvirt"}
		}
		if !slices.Equal(sh.ran, want) {
			t.Errorf("interrupted at %q: ran %v, want %v", at, sh.ran, want)
		}
	}
}

func TestColorOnlyWhenAsked(t *testing.T) {
	sh := &fakeShell{done: map[string]bool{"pacman -Q qemu-full": true}}
	l := []Label{{Name: "qemu", Steps: []Step{{Check: "pacman -Q qemu-full", Run: "pacman -S qemu-full"}}}}
	for _, color := range []bool{false, true} {
		var out strings.Builder
		e := &Engine{Shell: sh, Out: &out, Color: color}
		if err := e.Apply(context.Background(), l); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(out.String(), "\x1b["); got != color {
			t.Errorf("Color %v: output has colors %v:\n%q", color, got, out.String())
		}
		if !strings.Contains(out.String(), "✓ ok") {
			t.Errorf("Color %v: no check mark:\n%q", color, out.String())
		}
	}
}

func TestStepRootRunsFromIt(t *testing.T) {
	sh := &outputShell{}
	var out strings.Builder
	e := &Engine{Shell: sh, Out: &out}
	err := e.Apply(context.Background(), []Label{{Name: "mitt", Steps: []Step{
		{Run: "./install.sh", Root: "/home/me/dev/it's"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	want := "export ROOT='/home/me/dev/it'\\''s'\ncd \"$ROOT\"\n./install.sh"
	if len(sh.ran) != 1 || sh.ran[0] != want {
		t.Fatalf("ran %q, want %q", sh.ran, want)
	}
	if !strings.Contains(out.String(), "▶ run        ./install.sh\n") {
		t.Fatalf("shown:\n%s", out.String())
	}
}
