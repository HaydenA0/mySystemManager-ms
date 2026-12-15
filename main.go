package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"

	"mysystem-ms/internal/dotfiles"
	"mysystem-ms/internal/engine"
	"mysystem-ms/internal/labels"
	"mysystem-ms/internal/prompt"
	"mysystem-ms/internal/trying"
)

const usage = `usage: ms init [owner/repo]       make ~/.config a clone of your GitHub dotfiles repo
       ms [-a]                    list labels and their status (-a: unfold)
       ms <label>...             list labels with all their parts
       ms [-v] plan|install [label]...
                                 (no label: all of them)
                                 -v: show commands' output as they run
       ms try [package]...        install packages only to try them (no package: list them)
       ms add [package]...        add packages to your labels and install them
                                 (no package: add everything you are trying)
       ms remove [package]...     uninstall packages you are trying
                                 (no package: all of them)
       ms edit <label>            change a label in your editor, checked when you save
       ms need <label> <name>...  add to what a label needs (new packages become labels)
       ms adopt [--used]          put packages in no label into labels, ignore or remove them
                                 (--used: only those used in the last 30 days)`

func main() {
	var all, verbose bool
	args := os.Args[1:]
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "-a":
			all = true
		case "-v":
			verbose = true
		default:
			fmt.Fprintln(os.Stderr, usage)
			os.Exit(2)
		}
		args = args[1:]
	}
	if len(args) > 0 && (args[0] == "edit" && len(args) != 2 || args[0] == "need" && len(args) < 3) || len(args) > 2 && args[0] == "init" {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if os.Geteuid() == 0 {
		fmt.Fprintln(os.Stderr, "ms: don't run ms as root or with sudo; labels use sudo for the commands that need it")
		os.Exit(2)
	}
	if err := run(args, all, verbose); err != nil {
		if errors.Is(err, prompt.ErrInterrupted) {
			os.Exit(130) // Ctrl+C at a question: the ^C shown is enough
		}
		msg := "ms: " + err.Error()
		if colorFor(os.Stderr) {
			msg = "\x1b[31m" + msg + "\x1b[0m"
		}
		fmt.Fprintln(os.Stderr, msg)
		os.Exit(1)
	}
}

func run(args []string, unfold, verbose bool) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	e := &engine.Engine{
		Shell:   engine.ExecShell{Stdin: os.Stdin},
		Out:     os.Stdout,
		Color:   colorFor(os.Stdout),
		Live:    isTerminal(os.Stdout),
		Width:   termWidth(os.Stdout),
		Verbose: verbose,
	}
	u := &ui{in: &prompt.Reader{In: os.Stdin, Out: os.Stdout}, out: os.Stdout, color: e.Color}
	config, err := configDir()
	if err != nil {
		return err
	}
	// before loading labels: on a new machine, init is what brings them
	if len(args) > 0 && args[0] == "init" {
		repo := ""
		if len(args) == 2 {
			repo = args[1]
		}
		return dotfiles.Init(repo, config, u.ask, os.Stdout, func() error {
			return install(ctx, e, u, []engine.Label{{Name: "git", Steps: []engine.Step{
				{Check: "pacman -Q git", Run: "sudo pacman -S --needed --noconfirm git"},
			}}})
		})
	}
	dir := filepath.Join(config, "mysystem", "labels")
	all, err := labels.LoadDir(dir)
	if os.IsNotExist(err) {
		all, err = map[string]engine.Label{}, nil // a new machine: ms add starts it
	}
	if err != nil {
		return err
	}
	tried, err := trying.Load(tryingPath())
	if err != nil {
		return err
	}
	if len(args) == 0 {
		if len(all) == 0 {
			fmt.Printf("no labels in %s\n", dir)
		} else if err := e.List(ctx, all, nil, !unfold); err != nil {
			return err
		}
		if s := trySummary(tried); s != "" {
			if e.Color {
				s = "\x1b[2m" + s + "\x1b[0m"
			}
			fmt.Println(s)
		}
		return nil
	}
	p := &packages{ctx: ctx, e: e, labels: all, dir: dir, trying: tried, ui: u}
	switch args[0] {
	case "add":
		return p.add(args[1:])
	case "try":
		return p.try(args[1:])
	case "remove":
		return p.remove(args[1:])
	case "edit":
		return p.editLabel(args[1])
	case "need":
		return p.need(args[1], args[2:])
	case "adopt":
		return p.adopt(slices.Contains(args[1:], "--used"))
	}
	if args[0] != "plan" && args[0] != "install" {
		return e.List(ctx, all, args, false)
	}

	targets := args[1:]
	if len(targets) == 0 { // everything: one order, each label once
		targets = slices.Sorted(maps.Keys(all))
	}
	order, err := engine.Order(all, targets)
	if err != nil {
		return err
	}
	e.DryRun = args[0] == "plan"
	if e.DryRun {
		return e.Apply(ctx, order)
	}
	return install(ctx, e, u, order)
}

// install applies labels with e, writing all output to the log file. When
// pacman failed because its package lists are out of date, it offers to
// upgrade the system and tries again.
func install(ctx context.Context, e *engine.Engine, u *ui, labels []engine.Label) error {
	path, err := apply(ctx, e, labels)
	if err == nil || errors.Is(err, engine.ErrInterrupted) {
		return err
	}
	if b, _ := os.ReadFile(path); !outdatedLists(string(b)) {
		return err
	}
	u.info("pacman asked the mirrors for versions they no longer have: your package lists are out of date")
	if ok, qerr := u.confirm("upgrade the system now (sudo pacman -Syu) and try again?", true); qerr != nil || !ok {
		return cmp.Or(qerr, err)
	}
	// in the open, not behind the live view: pacman shows what it will
	// upgrade and asks before doing it
	up := exec.Command("sudo", "pacman", "-Syu")
	up.Stdin, up.Stdout, up.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := up.Run(); err != nil {
		return fmt.Errorf("system upgrade: %w", err)
	}
	_, err = apply(ctx, e, labels)
	return err
}

// apply applies labels with e, writing all output to the log file, whose
// path it returns.
func apply(ctx context.Context, e *engine.Engine, labels []engine.Label) (string, error) {
	log, path, err := openLog()
	if err != nil {
		return "", err
	}
	defer log.Close()
	e.Log = log
	if err := e.Apply(ctx, labels); err != nil {
		return path, fmt.Errorf("%w\nfull output: %s", err, path)
	}
	return path, nil
}

// outdatedLists tells whether pacman failed because the mirrors no longer
// have the versions in its package lists: they were replaced since the
// lists were last refreshed (pacman -Sy).
func outdatedLists(output string) bool {
	return strings.Contains(output, "failed retrieving file") && strings.Contains(output, "returned error: 404")
}

// openLog creates ~/.cache/mysystem/last.log, replacing the last run's.
func openLog() (*os.File, string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return nil, "", err
	}
	dir = filepath.Join(dir, "mysystem")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, "", err
	}
	path := filepath.Join(dir, "last.log")
	f, err := os.Create(path)
	return f, path, err
}

// tryingPath is where the packages being tried are listed:
// ~/.local/state/mysystem/trying.
func tryingPath() string {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "mysystem", "trying")
}

// configDir is ~/.config.
func configDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config"), nil
}
