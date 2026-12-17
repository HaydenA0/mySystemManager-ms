package pacman

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// ErrNotFound is returned by Lookup when a name is neither in the repos nor
// in the AUR.
var ErrNotFound = errors.New("no such package in the repos or the AUR")

// aurRPC is the AUR's web API, which works before yay is installed.
var aurRPC = "https://aur.archlinux.org/rpc/v5/info"

// Lookup looks a package up in the repos, then in the AUR.
func Lookup(pkg string) (Info, error) {
	if i, err := Find(pkg); err == nil || !ValidName(pkg) {
		return i, err
	}
	return FindAUR(pkg)
}

// FindAUR looks a package up in the AUR.
func FindAUR(pkg string) (Info, error) {
	if !ValidName(pkg) {
		return Info{}, fmt.Errorf("%q is not a package name", pkg)
	}
	client := http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(aurRPC + "?arg[]=" + url.QueryEscape(pkg))
	if err != nil {
		return Info{}, fmt.Errorf("%s is not in the repos, and the AUR can't be reached: %w", pkg, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Info{}, fmt.Errorf("%s is not in the repos, and the AUR answered: %s", pkg, resp.Status)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return Info{}, err
	}
	return parseAUR(pkg, b)
}

// parseAUR reads the AUR's answer about pkg.
func parseAUR(pkg string, b []byte) (Info, error) {
	var answer struct {
		Error   string
		Results []struct {
			Name, Version, Description string
			NumVotes                   int
			OutOfDate                  *int64 // when it was flagged, or null
			Maintainer                 *string
		}
	}
	if err := json.Unmarshal(b, &answer); err != nil {
		return Info{}, fmt.Errorf("reading the AUR's answer: %w", err)
	}
	if answer.Error != "" {
		return Info{}, fmt.Errorf("the AUR: %s", answer.Error)
	}
	for _, r := range answer.Results {
		if r.Name == pkg {
			return Info{
				Name: r.Name, Version: r.Version, Description: r.Description,
				AUR: true, Votes: r.NumVotes,
				OutOfDate: r.OutOfDate != nil, Orphan: r.Maintainer == nil,
			}, nil
		}
	}
	return Info{}, fmt.Errorf("%s: %w", pkg, ErrNotFound)
}
