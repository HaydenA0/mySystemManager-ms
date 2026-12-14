package main

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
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
	in     *bufio.Reader
	out    io.Writer
}

// add installs packages and writes a label for each; with no names, it
// does that for everything being tried.
func (p *packages) add(names []string) error {
	question := "add to your labels and install? [Y/n] "
	if len(names) == 0 {
		if names = p.tried(); len(names) == 0 {
			return nil
		}
		question = "add all of them to your labels? [Y/n] "
	}
	for _, n := range names {
		if _, ok := p.labels[n]; ok {
			return fmt.Errorf("%s is already a label; install it with: ms install %s", n, n)
		}
	}
	// one name that isn't a package: a label of its own, made by asking
	if len(names) == 1 && pacman.ValidName(names[0]) {
		if _, err := pacman.Find(names[0]); err != nil {
			return p.newLabel(names[0])
		}
	}
	if err := p.describe(names); err != nil {
		return err
	}
	if !p.confirm(question, true) {
		return nil
	}
	for _, n := range names {
		if err := install(p.ctx, p.e, []engine.Label{packageLabel(n)}); err != nil {
			return err
		}
		path, err := labels.Create(p.dir, n, labels.PackageText(n))
		if err != nil {
			return err
		}
		fmt.Fprintf(p.out, "created %s\n", path)
		if p.trying.Has(n) {
			if err := p.trying.Remove(n); err != nil {
				return err
			}
			fmt.Fprintf(p.out, "no longer trying %s: it's a label now\n", n)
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
	if err := p.describe(names); err != nil {
		return err
	}
	if !p.confirm("install to try? [Y/n] ", true) {
		return nil
	}
	for _, n := range names {
		if err := install(p.ctx, p.e, []engine.Label{packageLabel(n)}); err != nil {
			return err
		}
		if err := p.trying.Add(n, time.Now()); err != nil {
			return err
		}
	}
	list := strings.Join(names, " ")
	fmt.Fprintf(p.out, "trying %s: keep with ms add %s, or remove with ms remove %s\n", list, list, list)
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
		if !p.confirm("remove all of them? [y/N] ", false) {
			return nil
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
		if err := install(p.ctx, p.e, []engine.Label{l}); err != nil {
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
		fmt.Fprintln(p.out, "not trying anything")
		return
	}
	p.printTries()
	fmt.Fprintln(p.out, "keep with ms add <package>, or remove with ms remove <package>")
	fmt.Fprintln(p.out, "keep them all with ms add, or remove them all with ms remove")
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
		use := "use unknown"
		switch {
		case !t.known:
		case t.used.IsZero():
			use = "never used"
		default:
			use = "used " + ago(t.used, now)
		}
		fmt.Fprintf(p.out, "%-20s %-20s %s\n", t.Name, "tried "+ago(t.Since, now), use)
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
		fmt.Fprintln(p.out, "not trying anything")
	}
	return names
}

// describe prints what the repos say about each package, failing on one that
// isn't there.
func (p *packages) describe(names []string) error {
	for _, n := range names {
		i, err := pacman.Find(n)
		if err != nil {
			return err
		}
		fmt.Fprintf(p.out, "%s %s  %s  (%s)\n", i.Name, i.Version, i.Description, i.Size)
	}
	return nil
}

// line reads one answer, trimmed.
func (p *packages) line() (string, error) {
	s, err := p.in.ReadString('\n')
	if err != nil && s == "" {
		fmt.Fprintln(p.out)
		return "", errors.New("no answer")
	}
	return strings.TrimSpace(s), nil
}

// confirm asks a yes/no question; just Enter means def. No answer at all
// (the input ended) is no.
func (p *packages) confirm(question string, def bool) bool {
	fmt.Fprint(p.out, question)
	line, err := p.in.ReadString('\n')
	answer := strings.ToLower(strings.TrimSpace(line))
	yes := answer == "y" || answer == "yes" || answer == "" && def
	if err != nil && line == "" {
		fmt.Fprintln(p.out)
		yes = false
	}
	if !yes {
		fmt.Fprintln(p.out, "nothing done")
	}
	return yes
}

// packageLabel is the label of a plain package.
func packageLabel(pkg string) engine.Label {
	l, _ := labels.Parse(pkg, pkg, strings.NewReader(labels.PackageText(pkg)))
	return l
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
