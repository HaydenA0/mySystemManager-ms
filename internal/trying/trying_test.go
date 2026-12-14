package trying

import (
	"path/filepath"
	"testing"
	"time"
)

func TestListRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "trying")
	l, err := Load(path)
	if err != nil || len(l.Entries) != 0 {
		t.Fatalf("missing file: %v, %v", l, err)
	}
	now := time.Date(2026, 12, 14, 18, 30, 15, 0, time.UTC)
	if err := l.Add("fastfetch", now); err != nil {
		t.Fatal(err)
	}
	if err := l.Add("htop", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := l.Add("fastfetch", now.Add(2*time.Hour)); err != nil { // already there: kept as is
		t.Fatal(err)
	}
	if err := l.Remove("htop"); err != nil {
		t.Fatal(err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Entries) != 1 || got.Entries[0] != (Entry{"fastfetch", now}) || !got.Has("fastfetch") || got.Has("htop") {
		t.Fatalf("got %+v", got.Entries)
	}
}

func TestAge(t *testing.T) {
	now := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	for since, want := range map[time.Time]string{
		now.Add(-time.Hour):      "today",
		now.Add(-30 * time.Hour): "1 day",
		now.Add(-80 * time.Hour): "3 days",
	} {
		if got := Age(since, now); got != want {
			t.Errorf("%v: got %q, want %q", since, got, want)
		}
	}
}
