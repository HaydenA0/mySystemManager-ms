package prompt

import (
	"bufio"
	"errors"
	"io"
	"strings"
	"testing"
)

func type_(t *testing.T, keys string) (string, error) {
	t.Helper()
	return edit(bufio.NewReader(strings.NewReader(keys)), io.Discard, "? ")
}

func TestEdit(t *testing.T) {
	for keys, want := range map[string]string{
		"go\r":                   "go",
		"gp\x7fo\r":              "go",       // Backspace as DEL
		"gp\x08o\r":              "go",       // Backspace as ^H
		"\x7f\x7fgo\r":           "go",       // Backspace on an empty line
		"Haydn\x1b[De\x1b[F/x\r": "Hayden/x", // ←, insert, End
		"wrong\x15right\r":       "right",    // Ctrl+U
		"git nope\x17go\r":       "git go",   // Ctrl+W
		"abc\x1b[H\x1b[3~\r":     "bc",       // Home, Delete
		"ab\x01x\x05y\r":         "xaby",     // Ctrl+A, Ctrl+E
		"  ~/dev/é \n":           "~/dev/é",  // trimmed, UTF-8
		"a\x1b[1;5Cb\r":          "ab",       // unknown sequence ignored
	} {
		got, err := type_(t, keys)
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", keys, got, err, want)
		}
	}
}

func TestEditCtrlCAndEnd(t *testing.T) {
	if _, err := type_(t, "half\x03rest\r"); !errors.Is(err, ErrInterrupted) {
		t.Errorf("Ctrl+C: got %v", err)
	}
	if _, err := type_(t, "\x04"); err != io.EOF {
		t.Errorf("Ctrl+D on empty line: got %v", err)
	}
	if got, err := type_(t, "ab\x04c\r"); err != nil || got != "abc" {
		t.Errorf("Ctrl+D with text: got %q, %v", got, err)
	}
	if _, err := type_(t, "no enter"); err != io.EOF {
		t.Errorf("input ends: got %v", err)
	}
}
