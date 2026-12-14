package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"

	"mysystem-ms/internal/engine"
	"mysystem-ms/internal/labels"
)

func main() {
	if len(os.Args) < 3 || (os.Args[1] != "plan" && os.Args[1] != "install") {
		fmt.Fprintln(os.Stderr, "usage: ms plan|install <label>...")
		os.Exit(2)
	}
	if err := run(os.Args[1] == "plan", os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "ms:", err)
		os.Exit(1)
	}
}

func run(dryRun bool, targets []string) error {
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
	order, err := engine.Order(all, targets)
	if err != nil {
		return err
	}
	e := &engine.Engine{
		Shell:  engine.ExecShell{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr},
		Out:    os.Stdout,
		DryRun: dryRun,
	}
	return e.Apply(ctx, order)
}

// labelsDir is ~/.config/mysystem/labels of the user running ms; under sudo,
// the user who ran sudo, not root.
func labelsDir() (string, error) {
	home, err := os.UserHomeDir()
	if name := os.Getenv("SUDO_USER"); name != "" {
		var u *user.User
		if u, err = user.Lookup(name); err == nil {
			home = u.HomeDir
		}
	}
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "mysystem", "labels"), nil
}
