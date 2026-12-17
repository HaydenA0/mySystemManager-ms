package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"mysystem-ms/internal/engine"
	"mysystem-ms/internal/labels"
	"mysystem-ms/internal/pacman"
	"mysystem-ms/internal/trying"
)

// packages runs ms add, try and remove: plain pacman packages, added to the
// labels or only tried.
type packages struct {
	ctx    context.Context
	e      *engine.Engine
	labels map[string]engine.Label
	dir    string // the labels folder
	trying *trying.List
	*ui
}

// add installs packages and writes a label for each; with no names, it
// does that for everything being tried.
func (p *packages) add(names []string) error {
	question := "add to your labels and install?"
	if len(names) == 0 {
		if names = p.tried(); len(names) == 0 {
			return nil
		}
		question = "add all of them to your labels?"
	}
	for _, n := range names {
		if _, ok := p.labels[n]; ok {
			return fmt.Errorf("%s is already a label; install it with: ms install %s", n, n)
		}
	}
	infos, err := p.describe(names)
	// one name that isn't a package: a label of its own, made by asking
	if len(names) == 1 && errors.Is(err, pacman.ErrNotFound) {
		return p.newLabel(names[0])
	}
	if err != nil {
		return err
	}
	if ok, err := p.confirm(question, true); err != nil || !ok {
		return err
	}
	for _, i := range infos {
		n := i.Name
		if err := p.installPackage(i); err != nil {
			return err
		}
		path, err := labels.Create(p.dir, n, labels.PackageText(n, i.AUR))
		if err != nil {
			return err
		}
		p.ok("created %s", path)
		if p.trying.Has(n) {
			if err := p.trying.Remove(n); err != nil {
				return err
			}
			p.info("no longer trying %s: it's a label now", n)
		}
	}
	return nil
}

// try installs packages without labels, and remembers them as tried.
func (p *packages) try(names []string) error {
	if len(names) == 0 {
		p.listTrying()
		return nil
	}
	for _, n := range names {
		switch {
		case p.labels[n].Name != "":
			return fmt.Errorf("%s is already a label; install it with: ms install %s", n, n)
		case p.trying.Has(n):
			return fmt.Errorf("already trying %s", n)
		case pacman.Installed(n):
			// ms remove would then uninstall something that was there before
			return fmt.Errorf("%s is already installed, there is nothing to try", n)
		}
	}
	infos, err := p.describe(names)
	if err != nil {
		return err
	}
	if ok, err := p.confirm("install to try?", true); err != nil || !ok {
		return err
	}
	for _, i := range infos {
		if err := p.installPackage(i); err != nil {
			return err
		}
		if err := p.trying.Add(i.Name, time.Now()); err != nil {
			return err
		}
	}
	list := strings.Join(names, " ")
	p.ok("trying %s", list)
	p.info("keep with ms add %s, or remove with ms remove %s", list, list)
	return nil
}

// remove uninstalls packages being tried, with the dependencies they
// brought; with no names, everything being tried, once confirmed.
func (p *packages) remove(names []string) error {
	if len(names) == 0 {
		if names = p.tried(); len(names) == 0 {
			return nil
		}
		p.printTries()
		if ok, err := p.confirm("remove all of them?", false); err != nil || !ok {
			return err
		}
	}
	for _, n := range names {
		if !p.trying.Has(n) || !pacman.ValidName(n) {
			return fmt.Errorf("%s is not being tried; ms remove only removes what you try", n)
		}
	}
	for _, n := range names {
		l := engine.Label{Name: n, Steps: []engine.Step{
			{Check: "! pacman -Q " + n, Run: "sudo pacman -Rns --noconfirm " + n},
		}}
		if err := install(p.ctx, p.e, p.ui, []engine.Label{l}); err != nil {
			return err
		}
		if err := p.trying.Remove(n); err != nil {
			return err
		}
	}
	return nil
}

// listTrying prints what is being tried, for ms try.
func (p *packages) listTrying() {
	if len(p.trying.Entries) == 0 {
		p.info("not trying anything")
		return
	}
	p.printTries()
	p.info("keep with ms add <package>, or remove with ms remove <package>")
	p.info("keep them all with ms add, or remove them all with ms remove")
}

// try is a package being tried, with when its programs were last used.
type try struct {
	trying.Entry
	used  time.Time // zero: never used since it is tried
	known bool      // false: it has no programs, so use can't be told
}

// printTries prints what is being tried, most recently used first, then
// never used, then those whose use can't be told.
func (p *packages) printTries() {
	var tries []try
	for _, e := range p.trying.Entries {
		files, _ := pacman.Files(e.Name)
		used, known := lastUsed(files)
		if !used.After(e.Since) {
			used = time.Time{} // installing it is not using it
		}
		tries = append(tries, try{e, used, known})
	}
	sortTries(tries)
	now := time.Now()
	for _, t := range tries {
		use := p.paint("2", "use unknown")
		switch {
		case !t.known:
		case t.used.IsZero():
			use = p.paint("33", "never used")
		default:
			use = p.paint("32", "used "+ago(t.used, now))
		}
		fmt.Fprintf(p.out, "%s %s %s\n", p.paint("1", fmt.Sprintf("%-20s", t.Name)),
			p.paint("2", fmt.Sprintf("%-20s", "tried "+ago(t.Since, now))), use)
	}
}

// sortTries puts the most recently used first, then the never used, then
// those whose use is unknown; ties stay in the order they were tried.
func sortTries(tries []try) {
	rank := func(t try) int {
		switch {
		case !t.known:
			return 2
		case t.used.IsZero():
			return 1
		}
		return 0
	}
	slices.SortStableFunc(tries, func(a, b try) int {
		if r := cmp.Compare(rank(a), rank(b)); r != 0 {
			return r
		}
		return b.used.Compare(a.used)
	})
}

// lastUsed is when the most recently used of a package's programs was last
// started, from their access times. known is false when it has no programs.
func lastUsed(files []string) (last time.Time, known bool) {
	for _, f := range files {
		if filepath.Base(filepath.Dir(f)) != "bin" {
			continue
		}
		fi, err := os.Stat(f)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok {
			continue
		}
		known = true
		if a := time.Unix(st.Atim.Unix()); a.After(last) {
			last = a
		}
	}
	return last, known
}

// ago says how long before now t was: "today", "1 day ago", "3 days ago".
func ago(t, now time.Time) string {
	if a := trying.Age(t, now); a != "today" {
		return a + " ago"
	}
	return "today"
}

// tried is the names of the packages being tried, saying so when there are
// none.
func (p *packages) tried() []string {
	var names []string
	for _, e := range p.trying.Entries {
		names = append(names, e.Name)
	}
	if len(names) == 0 {
		p.info("not trying anything")
	}
	return names
}

// describe prints what the repos say about each package, failing on one that
// describe looks packages up, in the repos then in the AUR, and shows each
// on a line: the AUR's are marked, with their votes.
func (p *packages) describe(names []string) ([]pacman.Info, error) {
	var infos []pacman.Info
	for _, n := range names {
		i, err := pacman.Lookup(n)
		if err != nil {
			return nil, err
		}
		infos = append(infos, i)
		fmt.Fprintf(p.out, "%s %s  %s  %s\n", p.paint("1", i.Name), p.paint("2", i.Version),
			i.Description, p.paint("2", "("+origin(i)+")"))
	}
	return infos, nil
}

// origin is where a package comes from, as shown after it: its size for the
// repos, or the AUR with its votes and what's wrong with it.
func origin(i pacman.Info) string {
	if !i.AUR {
		return i.Size
	}
	s := fmt.Sprintf("AUR, %d votes", i.Votes)
	if i.OutOfDate {
		s += ", flagged out of date"
	}
	if i.Orphan {
		s += ", orphaned"
	}
	return s
}

// packageLabel is the label of a plain package.
func packageLabel(i pacman.Info) engine.Label {
	l, _ := labels.Parse(i.Name, i.Name, strings.NewReader(labels.PackageText(i.Name, i.AUR)))
	return l
}

// installPackage installs a package's label after the labels it needs: yay,
// for one from the AUR.
func (p *packages) installPackage(i pacman.Info) error {
	l := packageLabel(i)
	all := maps.Clone(p.labels)
	all[l.Name] = l
	order, err := engine.Order(all, []string{l.Name})
	if err != nil {
		return err
	}
	return install(p.ctx, p.e, p.ui, order)
}

// trySummary is the line ms shows under the labels, or "" when not trying
// anything.
func trySummary(l *trying.List) string {
	var parts []string
	for _, e := range l.Entries {
		parts = append(parts, fmt.Sprintf("%s (%s)", e.Name, trying.Age(e.Since, time.Now())))
	}
	if len(parts) == 0 {
		return ""
	}
	return "trying: " + strings.Join(parts, ", ")
}
