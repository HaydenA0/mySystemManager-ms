package engine

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestProgressLatestLine(t *testing.T) {
	p := &progress{}
	io.WriteString(p, ":: Retrieving packages...\n")
	if got := p.latest(); got != ":: Retrieving packages..." {
		t.Fatalf("got %q", got)
	}
	// a line still being written wins, and \r ends a line like \n
	io.WriteString(p, " qemu-img  10%\r qemu-img  50%\r \x1b[1mqemu-img  90%")
	if got := p.latest(); got != "qemu-img  90%" {
		t.Fatalf("got %q", got)
	}
	io.WriteString(p, "\n\n   \n")
	if got := p.latest(); got != "qemu-img  90%" {
		t.Fatalf("blank lines replaced the latest line: got %q", got)
	}
}

func TestProgressTail(t *testing.T) {
	p := &progress{}
	io.WriteString(p, "a\nb\r\nc\n\nd\ne")
	if got, want := p.tail(3), []string{"c", "d", "e"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := p.tail(10); len(got) != 5 {
		t.Fatalf("got %v", got)
	}
}

func TestPercent(t *testing.T) {
	for line, want := range map[string]int{
		"(23/61) installing qemu-img":  37,
		"(61/61) installing qemu-full": 100,
		"(0/5) checking keys":          0,
		"downloading qemu-img...":      -1,
		"(7/0) nonsense":               -1,
		"(9/5) more than all is wrong": -1,
	} {
		got, ok := percent(line)
		if !ok {
			got = -1
		}
		if got != want {
			t.Errorf("%q: got %d, want %d", line, got, want)
		}
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("installing qemu", 8); got != "install…" {
		t.Fatalf("got %q", got)
	}
	if got := truncate("short", 8); got != "short" {
		t.Fatalf("got %q", got)
	}
}

// outputShell writes output for each run command, and fails those in fail.
type outputShell struct {
	output map[string]string
	fail   map[string]bool
	ran    []string
	outs   []io.Writer
}

func (s *outputShell) Run(_ context.Context, cmd string, out io.Writer) error {
	if out == nil {
		return errors.New("check fails")
	}
	s.ran = append(s.ran, cmd)
	s.outs = append(s.outs, out)
	io.WriteString(out, s.output[cmd])
	if s.fail[cmd] {
		return errors.New("exit 1")
	}
	return nil
}

func TestFailedStepShowsOutputTail(t *testing.T) {
	var lines []string
	for i := range 30 {
		lines = append(lines, "noise "+string(rune('a'+i%26)))
	}
	lines = append(lines, "error: failed retrieving file 'qemu-img.pkg.tar.zst'")
	sh := &outputShell{
		output: map[string]string{"pacman -S qemu": strings.Join(lines, "\n") + "\n"},
		fail:   map[string]bool{"pacman -S qemu": true},
	}
	var out, log strings.Builder
	e := &Engine{Shell: sh, Out: &out, Log: &log}
	err := e.Apply(context.Background(), []Label{{Name: "qemu", Steps: []Step{{Run: "pacman -S qemu"}}}})
	if err == nil {
		t.Fatal("want an error")
	}
	if !strings.Contains(out.String(), "error: failed retrieving file") {
		t.Errorf("error line not shown:\n%s", out.String())
	}
	if n := strings.Count(out.String(), "noise"); n != failTail-1 {
		t.Errorf("showed %d noise lines, want %d (the last %d lines)", n, failTail-1, failTail)
	}
	if !strings.Contains(log.String(), "== pacman -S qemu\n") || strings.Count(log.String(), "noise") != 30 {
		t.Errorf("log should have the command and all output:\n%s", log.String())
	}
}

func TestSuccessfulStepHidesOutput(t *testing.T) {
	sh := &outputShell{output: map[string]string{"pacman -S git": "resolving dependencies...\n(1/1) installing git\n"}}
	var out strings.Builder
	e := &Engine{Shell: sh, Out: &out}
	if err := e.Apply(context.Background(), []Label{{Name: "git", Steps: []Step{{Run: "pacman -S git"}}}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "installing") {
		t.Errorf("output not hidden:\n%s", out.String())
	}
}

func TestVerboseShowsOutputDirectly(t *testing.T) {
	sh := &outputShell{}
	var out strings.Builder
	e := &Engine{Shell: sh, Out: &out, Verbose: true}
	if err := e.Apply(context.Background(), []Label{{Name: "git", Steps: []Step{{Run: "pacman -S git"}}}}); err != nil {
		t.Fatal(err)
	}
	if len(sh.outs) != 1 || sh.outs[0] != io.Writer(&out) {
		t.Fatalf("command output went to %v, want Out", sh.outs)
	}
}

func TestLiveAsksSudoFirstAndEndsWithResult(t *testing.T) {
	sh := &outputShell{output: map[string]string{"sudo pacman -S git": "(1/1) installing git\n"}}
	var out strings.Builder
	e := &Engine{Shell: sh, Out: &out, Live: true, Width: 80}
	if err := e.Apply(context.Background(), []Label{{Name: "git", Steps: []Step{{Run: "sudo pacman -S git"}}}}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"sudo -v", "sudo pacman -S git"}; !slices.Equal(sh.ran, want) {
		t.Errorf("ran %v, want %v", sh.ran, want)
	}
	// the live lines are cleared, then the final result line is printed
	if !strings.HasSuffix(out.String(), "\x1b[2A\x1b[J  ✓ ran        sudo pacman -S git\n") {
		t.Errorf("output ends with %q", out.String()[max(0, len(out.String())-80):])
	}
}

func TestLiveNoSudoNoPasswordAsk(t *testing.T) {
	sh := &outputShell{}
	e := &Engine{Shell: sh, Out: io.Discard, Live: true}
	if err := e.Apply(context.Background(), []Label{{Name: "x", Steps: []Step{{Run: "pseudo-cmd; echo sudoku"}}}}); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(sh.ran, "sudo -v") {
		t.Errorf("asked for sudo without a sudo command: %v", sh.ran)
	}
}
