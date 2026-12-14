// Package trying keeps the list of packages installed only to try them. The
// list belongs to this machine: it is not config, so it is not in the
// dotfiles.
package trying

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Entry is a package being tried, since when.
type Entry struct {
	Name  string
	Since time.Time
}

// List is the packages being tried, kept in a file.
type List struct {
	Path    string
	Entries []Entry
}

// Load reads the list at path; a missing file is an empty list.
func Load(path string) (*List, error) {
	l := &List{Path: path}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	for i, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		name, since, ok := strings.Cut(line, " ")
		t, err := time.Parse(time.RFC3339, since)
		if !ok || err != nil {
			return nil, fmt.Errorf("%s:%d: want: package time", path, i+1)
		}
		l.Entries = append(l.Entries, Entry{name, t})
	}
	return l, nil
}

// Has reports whether name is being tried.
func (l *List) Has(name string) bool {
	return slices.ContainsFunc(l.Entries, func(e Entry) bool { return e.Name == name })
}

// Add adds name, tried from now, and saves the list.
func (l *List) Add(name string, now time.Time) error {
	if !l.Has(name) {
		l.Entries = append(l.Entries, Entry{name, now.UTC().Truncate(time.Second)})
	}
	return l.save()
}

// Remove drops name, if it is there, and saves the list.
func (l *List) Remove(name string) error {
	l.Entries = slices.DeleteFunc(l.Entries, func(e Entry) bool { return e.Name == name })
	return l.save()
}

func (l *List) save() error {
	if err := os.MkdirAll(filepath.Dir(l.Path), 0o755); err != nil {
		return err
	}
	var b strings.Builder
	for _, e := range l.Entries {
		fmt.Fprintf(&b, "%s %s\n", e.Name, e.Since.Format(time.RFC3339))
	}
	return os.WriteFile(l.Path, []byte(b.String()), 0o644)
}

// Age says how long ago since was, in days.
func Age(since, now time.Time) string {
	switch days := int(now.Sub(since).Hours() / 24); days {
	case 0:
		return "today"
	case 1:
		return "1 day"
	default:
		return fmt.Sprintf("%d days", days)
	}
}
