// Package pacman asks pacman, and the AUR, about packages. It never changes
// anything: installing and removing go through labels and the engine.
package pacman

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// Info is what the repos or the AUR say about a package.
type Info struct {
	Name, Version, Description, Size string // Size: in the repos only

	AUR       bool // from the AUR, not the repos
	Votes     int
	OutOfDate bool // flagged out of date
	Orphan    bool // no maintainer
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

// Chosen lists the packages installed explicitly that no other package
// requires: the ones someone asked for by name. Packages that are only an
// optional extra of another are included.
func Chosen() ([]string, error) {
	out, err := command("-Qqett").Output()
	if err != nil {
		return nil, fmt.Errorf("pacman -Qqett: %w", err)
	}
	return strings.Fields(string(out)), nil
}

// Foreign lists installed packages that aren't from the repos: the AUR ones.
func Foreign() map[string]bool {
	out, _ := command("-Qqm").Output()
	foreign := map[string]bool{}
	for _, p := range strings.Fields(string(out)) {
		foreign[p] = true
	}
	return foreign
}

// Descriptions gives the description of each installed package, in one call.
func Descriptions(pkgs []string) map[string]string {
	if len(pkgs) == 0 {
		return nil
	}
	out, _ := command(append([]string{"-Qi"}, pkgs...)...).Output()
	return parseDescriptions(string(out))
}

func parseDescriptions(out string) map[string]string {
	desc := map[string]string{}
	name := ""
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(line, " ") {
			continue
		}
		switch strings.TrimSpace(key) {
		case "Name":
			name = strings.TrimSpace(value)
		case "Description":
			desc[name] = strings.TrimSpace(value)
		}
	}
	return desc
}

// FileLists gives the files of each installed package, in one call.
func FileLists(pkgs []string) map[string][]string {
	if len(pkgs) == 0 {
		return nil
	}
	out, _ := command(append([]string{"-Ql"}, pkgs...)...).Output()
	files := map[string][]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if pkg, file, ok := strings.Cut(line, " "); ok {
			files[pkg] = append(files[pkg], file)
		}
	}
	return files
}

// Removal lists what removing pkgs would remove: them, and what was installed
// only for them.
func Removal(pkgs []string) ([]string, error) {
	out, err := command(append([]string{"-Rsp", "--print-format", "%n"}, pkgs...)...).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("pacman: %s", strings.TrimSpace(string(out)))
	}
	return strings.Fields(string(out)), nil
}

// ModifiedConfigs lists the config files that packages installed and that
// were changed since.
func ModifiedConfigs() []string {
	out, _ := command("-Qii").Output()
	var files []string
	for _, line := range strings.Split(string(out), "\n") {
		if f, ok := strings.CutSuffix(strings.TrimSpace(line), " [modified]"); ok {
			if _, after, ok := strings.Cut(f, ": "); ok {
				f = after // the first one, on the "Backup Files :" line
			}
			files = append(files, strings.TrimSpace(f))
		}
	}
	return files
}
