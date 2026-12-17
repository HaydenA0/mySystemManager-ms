package pacman

import (
	"errors"
	"testing"
)

const fastfetch = `Repository      : extra
Name            : fastfetch
Version         : 2.72.0-1
Description     : A feature-rich and performance oriented neofetch like system information tool
Optional Deps   : chafa: Image output as ascii art
                  dbus: Bluetooth, Player & Media detection
Download Size   : 1012.43 KiB
Installed Size  : 3.10 MiB

Repository      : other
Name            : fastfetch
Version         : 9.9.9-1
Description     : a second repo's copy, ignored
`

func TestParse(t *testing.T) {
	got := parse(fastfetch)
	want := Info{
		Name:        "fastfetch",
		Version:     "2.72.0-1",
		Description: "A feature-rich and performance oriented neofetch like system information tool",
		Size:        "1012.43 KiB",
	}
	if got != want {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestValidName(t *testing.T) {
	for s, want := range map[string]bool{
		"fastfetch": true, "lib32-vulkan-intel": true, "gtk+3": true, "python3.12": true, "r8168-lts@x": true,
		"": false, "-Rns": false, "a b": false, "a;rm -rf ~": false, "Firefox": false, "$(id)": false,
	} {
		if got := ValidName(s); got != want {
			t.Errorf("%q: got %v, want %v", s, got, want)
		}
	}
}

func TestParseDescriptions(t *testing.T) {
	out := `Name            : htop
Version         : 3.4.1-1
Description     : Interactive process viewer
Optional Deps   : lsof: show files opened by a process
                  strace: attach to a running process
Required By     : None

Name            : btop
Description     : A monitor of system resources
`
	got := parseDescriptions(out)
	if got["htop"] != "Interactive process viewer" || got["btop"] != "A monitor of system resources" || len(got) != 2 {
		t.Fatalf("got %v", got)
	}
}

func TestParseAUR(t *testing.T) {
	answer := `{"resultcount":2,"type":"multiinfo","version":5,"results":[
		{"Name":"spotify-launcher-git","Version":"1-1","Description":"not this one","NumVotes":1,"OutOfDate":null,"Maintainer":"x"},
		{"Name":"spotify","Version":"1:1.2.50-1","Description":"A proprietary music streaming service","NumVotes":412,"OutOfDate":1765000000,"Maintainer":null}]}`
	got, err := parseAUR("spotify", []byte(answer))
	want := Info{
		Name: "spotify", Version: "1:1.2.50-1", Description: "A proprietary music streaming service",
		AUR: true, Votes: 412, OutOfDate: true, Orphan: true,
	}
	if err != nil || got != want {
		t.Fatalf("got  %+v, %v\nwant %+v", got, err, want)
	}

	none := `{"resultcount":0,"results":[],"type":"multiinfo","version":5}`
	if _, err := parseAUR("nope", []byte(none)); !errors.Is(err, ErrNotFound) {
		t.Errorf("not in the AUR: got %v", err)
	}
	if _, err := parseAUR("x", []byte(`{"error":"Incorrect request type specified.","results":[]}`)); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("AUR error: got %v", err)
	}
}
