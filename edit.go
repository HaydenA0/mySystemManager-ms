package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"mysystem-ms/internal/engine"
	"mysystem-ms/internal/labels"
)

// editLabel opens a label in the editor and saves it once it is valid, the
// same way as a new one: needs that are pacman packages are offered as new
// labels. The file is only changed by a valid save.
func (p *packages) editLabel(name string) error {
	path, text, err := p.labelFile(name)
	if err != nil {
		return err
	}
	edited, err := p.edit(name, text)
	if err != nil || edited == "" {
		return err
	}
	if edited == text {
		p.info("no changes")
		return nil
	}
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		return err
	}
	p.ok("saved %s", path)
	return p.offerInstall(name, edited)
}

// need adds names to a label's needs:, offering the pacman packages among
// them as new labels. Nothing changes if one of them can't be needed.
func (p *packages) need(name string, names []string) error {
	path, text, err := p.labelFile(name)
	if err != nil {
		return err
	}
	l := p.labels[name]
	var add []string
	for _, n := range names {
		if slices.Contains(l.Needs, n) || slices.Contains(add, n) {
			p.info("%s already needs %s", name, n)
			continue
		}
		add = append(add, n)
	}
	if len(add) == 0 {
		return nil
	}
	// a cycle through labels that exist, before creating any new one
	all := maps.Clone(p.labels)
	l.Needs = append(slices.Clone(l.Needs), add...)
	all[name] = l
	for _, n := range add {
		if _, ok := all[n]; !ok {
			all[n] = engine.Label{Name: n} // stands for a label that may be created
		}
	}
	if _, err := engine.Order(all, []string{name}); err != nil {
		return err
	}
	ok, err := p.resolveNeeds(name, add)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("nothing changed")
	}

	text = labels.AddNeeds(text, add)
	parsed, err := labels.Parse(path, name, strings.NewReader(text))
	if err != nil {
		return fmt.Errorf("adding to needs: would break %s: %w", path, err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return err
	}
	p.ok("%s now needs: %s", name, strings.Join(parsed.Needs, " "))
	return p.offerInstall(name, text)
}

// labelFile is the path and text of an existing label.
func (p *packages) labelFile(name string) (path, text string, err error) {
	if _, ok := p.labels[name]; !ok {
		return "", "", fmt.Errorf("no label %s; make one with: ms add %s", name, name)
	}
	path = filepath.Join(p.dir, name)
	b, err := os.ReadFile(path)
	return path, string(b), err
}

// offerInstall asks to install a label just changed, with what it needs.
func (p *packages) offerInstall(name, text string) error {
	l, err := labels.Parse(name, name, strings.NewReader(text))
	if err != nil {
		return err
	}
	p.labels[name] = l
	if ok, err := p.confirm("install it now?", true); err != nil || !ok {
		return err
	}
	order, err := engine.Order(p.labels, []string{name})
	if err != nil {
		return err
	}
	return install(p.ctx, p.e, p.ui, order)
}
