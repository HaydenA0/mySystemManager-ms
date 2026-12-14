package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"strings"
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
		for _, e := range p.trying.Entries {
			fmt.Fprintf(p.out, "%-20s %s\n", e.Name, trying.Age(e.Since, time.Now()))
		}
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
	for _, e := range p.trying.Entries {
		fmt.Fprintf(p.out, "%-20s %s\n", e.Name, trying.Age(e.Since, time.Now()))
	}
	fmt.Fprintln(p.out, "keep with ms add <package>, or remove with ms remove <package>")
	fmt.Fprintln(p.out, "keep them all with ms add, or remove them all with ms remove")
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
