package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"mysystem-ms/internal/prompt"
)

// ui asks questions and reports what happened, in color when color is set.
type ui struct {
	in    *prompt.Reader
	out   io.Writer
	color bool
}

func (u *ui) paint(style, s string) string {
	if !u.color {
		return s
	}
	return "\x1b[" + style + "m" + s + "\x1b[0m"
}

// ask asks question, with hint dimmed after it, and returns the answer.
// Ctrl+C returns prompt.ErrInterrupted.
func (u *ui) ask(question, hint string) (string, error) {
	q := u.paint("36", "? ") + u.paint("1", question) + " "
	if hint != "" {
		q += u.paint("2", hint) + " "
	}
	answer, err := u.in.ReadLine(q)
	if err == io.EOF {
		return "", errors.New("no answer")
	}
	return answer, err
}

// confirm asks a yes/no question; just Enter means def.
func (u *ui) confirm(question string, def bool) (bool, error) {
	hint := "[y/N]"
	if def {
		hint = "[Y/n]"
	}
	answer, err := u.ask(question, hint)
	if err != nil {
		return false, err
	}
	answer = strings.ToLower(answer)
	yes := answer == "y" || answer == "yes" || answer == "" && def
	if !yes {
		u.info("nothing done")
	}
	return yes, nil
}

// ok reports something done, with a green mark.
func (u *ui) ok(format string, a ...any) {
	fmt.Fprintln(u.out, u.paint("32", "✓ ")+fmt.Sprintf(format, a...))
}

// fail reports a wrong answer, in red.
func (u *ui) fail(format string, a ...any) {
	fmt.Fprintln(u.out, u.paint("31", "✗ "+fmt.Sprintf(format, a...)))
}

// info prints something to know, dimmed.
func (u *ui) info(format string, a ...any) {
	fmt.Fprintln(u.out, u.paint("2", fmt.Sprintf(format, a...)))
}
