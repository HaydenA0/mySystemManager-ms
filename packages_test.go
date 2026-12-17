package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"mysystem-ms/internal/pacman"
	"mysystem-ms/internal/trying"
)

func TestLastUsed(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "usr", "bin")
	share := filepath.Join(dir, "usr", "share", "htop")
	for _, d := range []string{bin, share} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	day := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	files := map[string]time.Time{
		filepath.Join(bin, "htop"):        day,
		filepath.Join(bin, "htop-helper"): day.Add(48 * time.Hour), // the latest program wins
		filepath.Join(share, "htoprc"):    day.Add(96 * time.Hour), // not a program: ignored
	}
	var list []string
	for f, atime := range files {
		if err := os.WriteFile(f, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(f, atime, day); err != nil {
			t.Fatal(err)
		}
		list = append(list, f)
	}
	list = append(list, bin+"/", filepath.Join(bin, "missing"))

	used, known := lastUsed(list)
	if !known || !used.Equal(day.Add(48*time.Hour)) {
		t.Fatalf("got %v, %v", used, known)
	}
	if _, known := lastUsed([]string{filepath.Join(share, "htoprc")}); known {
		t.Fatal("a package without programs has a known use")
	}
}

func TestSortTries(t *testing.T) {
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	tries := []try{
		{Entry: trying.Entry{Name: "font"}, known: false},
		{Entry: trying.Entry{Name: "ncdu"}, known: true},
		{Entry: trying.Entry{Name: "htop"}, used: day, known: true},
		{Entry: trying.Entry{Name: "theme"}, known: false},
		{Entry: trying.Entry{Name: "btop"}, used: day.Add(24 * time.Hour), known: true},
		{Entry: trying.Entry{Name: "duf"}, known: true},
	}
	sortTries(tries)
	var got []string
	for _, t := range tries {
		got = append(got, t.Name)
	}
	if want := []string{"btop", "htop", "ncdu", "duf", "font", "theme"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	for when, want := range map[time.Time]string{
		now.Add(-time.Hour):      "today",
		now.Add(-25 * time.Hour): "1 day ago",
		now.Add(-73 * time.Hour): "3 days ago",
	} {
		if got := ago(when, now); got != want {
			t.Errorf("%v: got %q, want %q", when, got, want)
		}
	}
}

func TestPackageLabelAUR(t *testing.T) {
	l := packageLabel(pacman.Info{Name: "google-chrome", AUR: true})
	if !slices.Equal(l.Needs, []string{"yay"}) || len(l.Steps) != 1 || !strings.Contains(l.Steps[0].Run, "yay -S") {
		t.Errorf("AUR package label: %+v", l)
	}
	if l := packageLabel(pacman.Info{Name: "fastfetch"}); len(l.Needs) != 0 || !strings.Contains(l.Steps[0].Run, "pacman -S") {
		t.Errorf("repo package label: %+v", l)
	}
}

func TestOrigin(t *testing.T) {
	for want, i := range map[string]pacman.Info{
		"1.2 MiB":       {Size: "1.2 MiB"},
		"AUR, 12 votes": {AUR: true, Votes: 12},
		"AUR, 0 votes, flagged out of date, orphaned": {AUR: true, OutOfDate: true, Orphan: true},
	} {
		if got := origin(i); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
