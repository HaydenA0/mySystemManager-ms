package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"mysystem-ms/internal/dotfiles"
	"mysystem-ms/internal/engine"
	"mysystem-ms/internal/labels"
)

const usage = `usage: ms init [owner/repo]       make ~/.config a clone of your GitHub dotfiles repo
       ms [-a]                    list labels and their status (-a: unfold)
       ms <label>...             list labels with all their parts
       ms [-v] plan|install <label>...
                                 -v: show commands' output as they run`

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
	if len(args) == 1 && (args[0] == "plan" || args[0] == "install") || len(args) > 2 && args[0] == "init" {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if os.Geteuid() == 0 {
		fmt.Fprintln(os.Stderr, "ms: don't run ms as root or with sudo; labels use sudo for the commands that need it")
		os.Exit(2)
	}
	if err := run(args, all, verbose); err != nil {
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
		return dotfiles.Init(repo, config, os.Stdin, os.Stdout, func() error {
			return install(ctx, e, []engine.Label{{Name: "git", Steps: []engine.Step{
				{Check: "pacman -Q git", Run: "sudo pacman -S --needed --noconfirm git"},
			}}})
		})
	}
	dir := filepath.Join(config, "mysystem", "labels")
	all, err := labels.LoadDir(dir)
	if err != nil {
		return err
	}
	if len(args) == 0 {
		if len(all) == 0 {
			fmt.Printf("no labels in %s\n", dir)
			return nil
		}
		return e.List(ctx, all, nil, !unfold)
	}
	if args[0] != "plan" && args[0] != "install" {
		return e.List(ctx, all, args, false)
	}

	order, err := engine.Order(all, args[1:])
	if err != nil {
		return err
	}
	e.DryRun = args[0] == "plan"
	if e.DryRun {
		return e.Apply(ctx, order)
	}
	return install(ctx, e, order)
}

// install applies labels with e, writing all output to the log file.
func install(ctx context.Context, e *engine.Engine, labels []engine.Label) error {
	log, path, err := openLog()
	if err != nil {
		return err
	}
	defer log.Close()
	e.Log = log
	if err := e.Apply(ctx, labels); err != nil {
		return fmt.Errorf("%w\nfull output: %s", err, path)
	}
	return nil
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

// configDir is ~/.config.
func configDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config"), nil
}
