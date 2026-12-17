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
//
//	clone: HaydenA0/Mitt-Git- ~/dev/projects/Mitt-Git-
//
//	packages: firefox chromium
//	aur:      brave-bin spotify
//
// packages: is a step that installs pacman packages, and aur: one that
// installs AUR packages with yay (so the label needs yay).
//
// clone: is a step that clones a repo (owner/repo on GitHub, or a url) into a
// folder if it isn't there, pulling over HTTPS and pushing over SSH. The
// steps after it run from that folder, with $ROOT set to it.
package labels

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"mysystem-ms/internal/dotfiles"
	"mysystem-ms/internal/engine"
	"mysystem-ms/internal/pacman"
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

// cloneStep clones url into dir unless it is a repo already. git never asks
// for a login: a missing repo fails with a message instead.
func cloneStep(url, dir string) engine.Step {
	run := fmt.Sprintf("GIT_TERMINAL_PROMPT=0 git clone %s %s", url, dir)
	if push := dotfiles.SSHURL(url); push != "" {
		run += fmt.Sprintf("\ngit -C %s remote set-url --push origin %s", dir, push)
	}
	return engine.Step{Check: fmt.Sprintf("test -d %s/.git", dir), Run: run}
}

// expandHome turns a leading ~ into the home folder; the path must then be
// absolute, and fit in a command without quoting.
func expandHome(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = home + path[1:]
	}
	if !filepath.IsAbs(path) || strings.ContainsAny(path, " '\"$`\\;&|<>()*?[]{}") {
		return "", fmt.Errorf("%q: want an absolute folder (or ~/...) without spaces or special characters", path)
	}
	return filepath.Clean(path), nil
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
	root := "" // the folder of clone:, once seen
	needsYay := false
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
			s := engine.Step{Run: strings.Join(e.lines, "\n"), Root: root}
			if check != nil {
				s.Check = strings.Join(check.lines, "\n")
				check = nil
			}
			l.Steps = append(l.Steps, s)
		case "clone":
			if root != "" {
				return l, errf("clone: given twice")
			}
			if check != nil {
				return l, errf("clone: after a check: with no run:")
			}
			f := strings.Fields(strings.Join(e.lines, " "))
			if len(f) != 2 {
				return l, errf("want clone: owner/repo folder")
			}
			url, err := dotfiles.RepoURL(f[0])
			if err != nil {
				return l, errf("%v", err)
			}
			if root, err = expandHome(f[1]); err != nil {
				return l, errf("%v", err)
			}
			l.Steps = append(l.Steps, cloneStep(url, root))
		case "packages", "aur":
			if check != nil {
				return l, errf("%s: after a check: with no run:", e.key)
			}
			names := strings.Fields(strings.Join(e.lines, " "))
			if len(names) == 0 {
				return l, errf("empty %s:", e.key)
			}
			for _, n := range names {
				if !pacman.ValidName(n) {
					return l, errf("%q is not a package name", n)
				}
			}
			if e.key == "packages" {
				l.Steps = append(l.Steps, packagesStep(names))
				break
			}
			l.Steps = append(l.Steps, aurStep(names))
			if name != "yay" {
				needsYay = true
			}
		default:
			return l, errf("unknown keyword %q (want needs:, packages:, aur:, clone:, check: or run:)", e.key)
		}
	}
	if check != nil {
		return l, fmt.Errorf("%s:%d: check: with no run: after it", path, check.line)
	}
	if needsYay && !slices.Contains(l.Needs, "yay") {
		l.Needs = append(l.Needs, "yay")
	}
	return l, nil
}

// packagesStep installs pacman packages.
func packagesStep(names []string) engine.Step {
	list := strings.Join(names, " ")
	return engine.Step{Check: "pacman -Q " + list, Run: "sudo pacman -S --needed --noconfirm " + list}
}

// aurStep installs AUR packages with yay, which never stops to ask. yay asks
// for the sudo password itself, mid-build, while ms hides its output: sudo -v
// makes ms ask first, and --sudoloop keeps it valid through long builds.
func aurStep(names []string) engine.Step {
	list := strings.Join(names, " ")
	return engine.Step{
		Check: "pacman -Q " + list,
		Run: "sudo -v\nyay -S --needed --noconfirm --answerclean None --answerdiff None" +
			" --answeredit None --sudoloop " + list,
	}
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

// PackageText is the label file for a plain package, from the repos or,
// when aur is set, from the AUR.
func PackageText(pkg string, aur bool) string {
	if aur {
		return "aur: " + pkg + "\n"
	}
	return "packages: " + pkg + "\n"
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

// AddNeeds adds names to the needs: line of a label file's text, keeping the
// rest as it is. Without a needs: line, one is added after the comments at
// the top.
func AddNeeds(text string, names []string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "needs:") {
			lines[i] = strings.TrimRight(l, " \t") + " " + strings.Join(names, " ")
			return strings.Join(lines, "\n")
		}
	}
	i := 0
	for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "#") {
		i++
	}
	needs := "needs: " + strings.Join(names, " ")
	return strings.Join(append(lines[:i:i], append([]string{needs}, lines[i:]...)...), "\n")
}
