package main

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"mysystem-ms/internal/engine"
)

var cands = []candidate{
	{name: "firefox", desc: "Web browser", known: true},
	{name: "brave-bin", desc: "Browser", aur: true, known: true},
	{name: "sddm", desc: "Display manager", known: true},
	{name: "efibootmgr", known: true},
	{name: "binwalk", known: true},
	{name: "ttf-iosevka", aur: true},
}

func TestParseAdoption(t *testing.T) {
	text := `# ms adopt: header
# ── used ──
firefox     browser   # used today · Web browser
brave-bin   browser
sddm        remove    # never mind the comment
efibootmgr  ignore
binwalk     -
ttf-iosevka
`
	a, err := parseAdoption(text, cands)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.labels, map[string][]string{"browser": {"firefox", "brave-bin"}}) ||
		!slices.Equal(a.ignore, []string{"efibootmgr"}) || !slices.Equal(a.remove, []string{"sddm"}) {
		t.Fatalf("got %+v", a)
	}
}

func TestParseAdoptionErrors(t *testing.T) {
	for text, want := range map[string]string{
		"chromium browser\n":     `line 1: chromium isn't in the list`,
		"firefox a\nfirefox b\n": "line 2: firefox is listed twice",
		"firefox my browser\n":   "line 1: want: package action",
		"\n\nfirefox Browser\n":  `line 3: "Browser" isn't a label name`,
		"firefox $(rm)\n":        `isn't a label name`,
	} {
		if _, err := parseAdoption(text, cands); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", text, err, want)
		}
	}
}

func TestAdoptListSectionsAndOrder(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	list := []candidate{
		{name: "firefox", desc: "Web browser", known: true, used: now.Add(-time.Hour)},
		{name: "brave-bin", desc: "Browser", aur: true, known: true, used: now.Add(-50 * time.Hour)},
		{name: "sddm", desc: "Display manager", known: true, used: now.Add(-183 * 24 * time.Hour)},
		{name: "ttf-iosevka", desc: "Font", aur: true},
	}
	got := adoptList(list, now)
	for _, want := range []string{
		"4 packages you chose are in no label",
		"# ── used in the last 30 days ──\nfirefox      -       # used today · Web browser\n" +
			"brave-bin    -       # AUR · used 2 days ago · Browser\n",
		"# ── not used for 30+ days ──\nsddm         -       # not used for 183 days · Display manager\n",
		"# ── no programs: fonts, firmware, drivers, themes, libraries ──\nttf-iosevka  -       # AUR · Font\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("list lacks:\n%s\n--- list:\n%s", want, got)
		}
	}
	// what the list says reads back as nothing decided
	a, err := parseAdoption(got, list)
	if err != nil || len(a.labels)+len(a.ignore)+len(a.remove) != 0 {
		t.Errorf("untouched list: %+v, %v", a, err)
	}
}

func TestCoveredPackages(t *testing.T) {
	got := coveredPackages(map[string]engine.Label{
		"browser": {Steps: []engine.Step{{Check: "pacman -Q firefox chromium"}, {Check: "pacman -Q brave-bin"}}},
		"mitt":    {Steps: []engine.Step{{Check: "command -v mitt"}}},
	})
	if !reflect.DeepEqual(got, map[string]bool{"firefox": true, "chromium": true, "brave-bin": true}) {
		t.Fatalf("got %v", got)
	}
}

func TestIgnoreFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ignore")
	if got, err := readIgnore(path); err != nil || len(got) != 0 {
		t.Fatalf("missing file: %v, %v", got, err)
	}
	if err := appendIgnore(path, []string{"efibootmgr", "grub"}); err != nil {
		t.Fatal(err)
	}
	if err := appendIgnore(path, []string{"/etc/locale.gen"}); err != nil {
		t.Fatal(err)
	}
	got, err := readIgnore(path)
	if err != nil || !reflect.DeepEqual(got, map[string]bool{"efibootmgr": true, "grub": true, "/etc/locale.gen": true}) {
		t.Fatalf("got %v, %v", got, err)
	}
}
