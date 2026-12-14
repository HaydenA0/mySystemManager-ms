package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestExecShellLetsCommandFinishWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	file := filepath.Join(t.TempDir(), "finished")
	if err := (ExecShell{}).Run(ctx, "sleep 0.2\ntouch "+file, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("command was stopped before finishing:", err)
	}
}

func TestExecShellStopsAtFirstFailingLine(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ran")
	if err := (ExecShell{}).Run(context.Background(), "false\ntouch "+file, true); err == nil {
		t.Fatal("want an error")
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("ran the line after the failing one")
	}
}
