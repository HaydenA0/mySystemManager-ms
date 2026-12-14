// Package pacman asks pacman about packages. It never changes anything:
// installing and removing go through labels and the engine.
package pacman

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// Info is what the repos say about a package.
type Info struct {
	Name, Version, Description, Size string
}

var name = regexp.MustCompile(`^[a-z0-9@._+-]+$`)

// ValidName reports whether s can be a package name. Names are put in shell
// commands, so nothing else may get through.
func ValidName(s string) bool {
	return name.MatchString(s) && !strings.HasPrefix(s, "-")
}

// Find looks a package up in the repos.
func Find(pkg string) (Info, error) {
	if !ValidName(pkg) {
		return Info{}, fmt.Errorf("%q is not a package name", pkg)
	}
	out, err := command("-Si", pkg).Output()
	if err != nil {
		return Info{}, fmt.Errorf("no package %q in the repos", pkg)
	}
	return parse(string(out)), nil
}

// Installed reports whether pkg is installed.
func Installed(pkg string) bool {
	return ValidName(pkg) && command("-Q", pkg).Run() == nil
}

// command is pacman with args, in English so its output can be read.
func command(args ...string) *exec.Cmd {
	c := exec.Command("pacman", args...)
	c.Env = append(os.Environ(), "LC_ALL=C")
	return c
}

// parse reads the first package of pacman -Si output.
func parse(out string) Info {
	var i Info
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "" && i.Name != "" {
			break // the end of the first package
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(line, " ") {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "Name":
			i.Name = value
		case "Version":
			i.Version = value
		case "Description":
			i.Description = value
		case "Download Size":
			i.Size = value
		}
	}
	return i
}

// Files lists the files an installed package put on the system.
func Files(pkg string) ([]string, error) {
	if !ValidName(pkg) {
		return nil, fmt.Errorf("%q is not a package name", pkg)
	}
	out, err := command("-Qlq", pkg).Output()
	if err != nil {
		return nil, fmt.Errorf("%s is not installed", pkg)
	}
	return strings.Fields(string(out)), nil
}
