package main

import "testing"

func TestOutdatedLists(t *testing.T) {
	for output, want := range map[string]bool{
		"error: failed retrieving file 'poppler-qt6-26.11.0-1-x86_64.pkg.tar.zst' from mirror.trap.moe : The requested URL returned error: 404\n" +
			"error: failed to commit transaction (failed to retrieve some files)": true,
		// a mirror down, not lists out of date
		"error: failed retrieving file 'a.pkg.tar.zst' from archlinux.datagr.am : Connection timeout after 10000 ms": false,
		"error: target not found: dolphn": false,
	} {
		if got := outdatedLists(output); got != want {
			t.Errorf("%q: got %v, want %v", output, got, want)
		}
	}
}
