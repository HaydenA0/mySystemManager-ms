package main

import (
	"fmt"
	"os"
	"path/filepath"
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
	return install(p.ctx, p.e, order)
}
