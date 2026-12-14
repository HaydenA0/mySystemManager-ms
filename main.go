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
	args := os.Args[1:]
	if len(args) == 1 || (len(args) > 1 && args[0] != "plan" && args[0] != "install") {
		fmt.Fprintln(os.Stderr, "usage: ms                         list labels and their status")
		fmt.Fprintln(os.Stderr, "       ms plan|install <label>...")
		os.Exit(2)
	}
	if err := run(args); err != nil {
		fmt.Fprintln(os.Stderr, "ms:", err)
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
	}
	if len(args) == 0 {
		if len(all) == 0 {
			fmt.Printf("no labels in %s\n", dir)
			return nil
		}
		return e.List(ctx, all)
	}

	order, err := engine.Order(all, args[1:])
	if err != nil {
		return err
	}
	e.DryRun = args[0] == "plan"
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
