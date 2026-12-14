// Package labels reads label files: one file per label, named after it.
//
//	# comment
//	needs: qemu
//
//	check: pacman -Q libvirt
//	run:   pacman -S --needed --noconfirm libvirt
//
// needs: lists labels to apply first. Each run: is one step, and the check:
// just before it belongs to it; a run: with no check: always runs. Indented
// lines continue the previous keyword, one command per line.
package labels

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"mysystem-ms/internal/engine"
)

// LoadDir reads every label file in dir. Hidden files and folders are skipped.
func LoadDir(dir string) (map[string]engine.Label, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := map[string]engine.Label{}
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		l, err := Parse(path, e.Name(), f)
		f.Close()
		if err != nil {
			return nil, err
		}
		out[l.Name] = l
	}
	return out, nil
}

// entry is one keyword with its value and continuation lines.
type entry struct {
	key   string
	lines []string
	line  int
}

// Parse reads one label file. path is only used in error messages.
func Parse(path, name string, r io.Reader) (engine.Label, error) {
	entries, err := split(path, r)
	if err != nil {
		return engine.Label{}, err
	}

	l := engine.Label{Name: name}
	var check *entry
	seenNeeds := false
	for _, e := range entries {
		errf := func(format string, a ...any) error {
			return fmt.Errorf("%s:%d: %s", path, e.line, fmt.Sprintf(format, a...))
		}
		switch e.key {
		case "needs":
			if seenNeeds {
				return l, errf("needs: given twice")
			}
			seenNeeds = true
			for _, s := range e.lines {
				l.Needs = append(l.Needs, strings.Fields(s)...)
			}
		case "check":
			if check != nil {
				return l, errf("check: but the check: on line %d has no run:", check.line)
			}
			if len(e.lines) == 0 {
				return l, errf("empty check:")
			}
			check = &e
		case "run":
			if len(e.lines) == 0 {
				return l, errf("empty run:")
			}
			s := engine.Step{Run: strings.Join(e.lines, "\n")}
			if check != nil {
				s.Check = strings.Join(check.lines, "\n")
				check = nil
			}
			l.Steps = append(l.Steps, s)
		default:
			return l, errf("unknown keyword %q (want needs:, check: or run:)", e.key)
		}
	}
	if check != nil {
		return l, fmt.Errorf("%s:%d: check: with no run: after it", path, check.line)
	}
	return l, nil
}

// split turns the file into entries, joining indented lines onto the keyword
// above them and dropping comments and blank lines.
func split(path string, r io.Reader) ([]entry, error) {
	var entries []entry
	sc := bufio.NewScanner(r)
	n := 0
	continuing := false // a blank line ends the current keyword
	for sc.Scan() {
		n++
		raw := sc.Text()
		text := strings.TrimSpace(raw)
		switch {
		case text == "":
			continuing = false
		case strings.HasPrefix(text, "#"):
		case raw[0] == ' ' || raw[0] == '\t':
			if !continuing {
				return nil, fmt.Errorf("%s:%d: indented line doesn't continue a keyword", path, n)
			}
			last := &entries[len(entries)-1]
			last.lines = append(last.lines, text)
		default:
			key, value, ok := strings.Cut(text, ":")
			if !ok {
				return nil, fmt.Errorf("%s:%d: expected keyword: value, got %q", path, n, text)
			}
			e := entry{key: strings.TrimSpace(key), line: n}
			if v := strings.TrimSpace(value); v != "" {
				e.lines = []string{v}
			}
			entries = append(entries, e)
			continuing = true
		}
	}
	return entries, sc.Err()
}

// PackageText is the label file for a plain pacman package.
func PackageText(pkg string) string {
	return fmt.Sprintf("check: pacman -Q %s\nrun:   sudo pacman -S --needed --noconfirm %s\n", pkg, pkg)
}

// Create writes a new label file in dir, failing if the label exists.
func Create(dir, name, text string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return "", err
	}
	return path, f.Close()
}
