package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"mysystem-ms/internal/engine"
	"mysystem-ms/internal/labels"
)

func main() {
	args := os.Args[1:]
	if len(args) == 1 && (args[0] == "plan" || args[0] == "install") {
		fmt.Fprintln(os.Stderr, "usage: ms [-a]                     list labels and their status (-a: unfold)")
		fmt.Fprintln(os.Stderr, "       ms <label>                  list one label with all its parts")
		fmt.Fprintln(os.Stderr, "       ms plan|install <label>...")
		os.Exit(2)
	}
	if os.Geteuid() == 0 {
		fmt.Fprintln(os.Stderr, "ms: don't run ms as root or with sudo; labels use sudo for the commands that need it")
		os.Exit(2)
	}
	if err := run(args); err != nil {
		msg := "ms: " + err.Error()
		if colorFor(os.Stderr) {
			msg = "\x1b[31m" + msg + "\x1b[0m"
		}
		fmt.Fprintln(os.Stderr, msg)
		os.Exit(1)
	}
}

func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	dir, err := labelsDir()
	if err != nil {
		return err
	}
	all, err := labels.LoadDir(dir)
	if err != nil {
		return err
	}
	e := &engine.Engine{
		Shell: engine.ExecShell{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr},
		Out:   os.Stdout,
		Color: colorFor(os.Stdout),
	}
	if len(args) == 0 || args[0] == "-a" {
		if len(all) == 0 {
			fmt.Printf("no labels in %s\n", dir)
			return nil
		}
		return e.List(ctx, all, nil, len(args) == 0)
	}
	if args[0] != "plan" && args[0] != "install" {
		return e.List(ctx, all, args, false)
	}

	order, err := engine.Order(all, args[1:])
	if err != nil {
		return err
	}
	e.DryRun = args[0] == "plan"
	return e.Apply(ctx, order)
}

// labelsDir is ~/.config/mysystem/labels.
func labelsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "mysystem", "labels"), nil
}

// colorFor reports whether to use colors on f: only on a terminal, and not
// when NO_COLOR is set (https://no-color.org).
func colorFor(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0 && os.Getenv("NO_COLOR") == ""
}
