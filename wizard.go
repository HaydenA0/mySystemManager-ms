package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"mysystem-ms/internal/dotfiles"
	"mysystem-ms/internal/engine"
	"mysystem-ms/internal/labels"
	"mysystem-ms/internal/pacman"
)

// newLabel makes a label for name, which is not a pacman package: it asks
// what the label needs and where its source is, opens the result in the
// editor, writes it once it is valid, and offers to install it.
func (p *packages) newLabel(name string) error {
	if ok, err := p.confirm(name+" isn't in the repos or the AUR; make a label for it?", true); err != nil || !ok {
		return err
	}
	needs, err := p.askNeeds(name)
	if err != nil {
		return err
	}
	for {
		answer, err := p.ask("how do you get it?", "[b]inary or [s]ource code")
		if err != nil {
			return err
		}
		if answer == "s" || answer == "source" {
			break
		}
		if answer == "b" || answer == "binary" {
			p.fail("binary installs aren't supported yet; for now, choose source code")
		}
	}
	repo, err := p.askRepo()
	if err != nil {
		return err
	}
	def := "~/dev/projects/" + strings.TrimSuffix(path.Base(repo), ".git")
	dir, err := p.ask("where should it live?", "["+def+"]")
	if err != nil {
		return err
	}
	if dir == "" {
		dir = def
	}
	// clone: needs git; it is there if it is a label
	if _, ok := p.labels["git"]; ok && !slices.Contains(needs, "git") {
		needs = append([]string{"git"}, needs...)
	}

	text, err := p.edit(name, sourceTemplate(name, needs, repo, dir))
	if err != nil || text == "" {
		return err
	}
	file, err := labels.Create(p.dir, name, text)
	if err != nil {
		return err
	}
	p.ok("created %s", file)
	l, _ := labels.Parse(file, name, strings.NewReader(text))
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

// askNeeds asks which labels name needs. A pacman package that isn't a label
// yet is offered as a new label.
func (p *packages) askNeeds(name string) ([]string, error) {
	var have []string
	for n := range p.labels {
		have = append(have, n)
	}
	slices.Sort(have)
	for {
		if len(have) > 0 {
			p.info("your labels: %s", strings.Join(have, "  "))
		}
		answer, err := p.ask("does it need other labels?", "(names, or Enter: none)")
		if err != nil {
			return nil, err
		}
		needs := strings.Fields(answer)
		ok, err := p.resolveNeeds(name, needs)
		if err != nil {
			return nil, err
		}
		if ok {
			return needs, nil
		}
	}
}

// resolveNeeds makes sure each of needs is a label, offering to add the ones
// that are packages, from the repos or the AUR. ok is false, with the reason shown, when one
// can't be.
func (p *packages) resolveNeeds(name string, needs []string) (ok bool, err error) {
	for _, n := range needs {
		if _, exists := p.labels[n]; exists {
			continue
		}
		if n == name {
			p.fail("%s can't need itself", n)
			return false, nil
		}
		i, err := pacman.Lookup(n)
		if errors.Is(err, pacman.ErrNotFound) {
			p.fail("%s is neither a label nor a package", n)
			return false, nil
		}
		if err != nil {
			return false, err
		}
		where := "a pacman package"
		if i.AUR {
			where = "in the AUR (" + strings.TrimPrefix(origin(i), "AUR, ") + ")"
		}
		add, err := p.confirm(n+" isn't a label, but it's "+where+": add it?", true)
		if err != nil || !add {
			return false, err
		}
		file, err := labels.Create(p.dir, n, labels.PackageText(n, i.AUR))
		if err != nil {
			return false, err
		}
		p.labels[n] = packageLabel(i)
		p.ok("created %s", file)
	}
	return true, nil
}

// askRepo asks for the source repo until it is one git can read.
func (p *packages) askRepo() (string, error) {
	for {
		repo, err := p.ask("source repo on GitHub?", "(owner/repo)")
		if err != nil {
			return "", err
		}
		if repo == "" {
			continue
		}
		url, err := dotfiles.RepoURL(repo)
		if err == nil {
			err = dotfiles.Reachable(url)
		}
		if err == nil {
			return repo, nil
		}
		p.fail("%v", err)
	}
}

// sourceTemplate is the label for a tool built from source, to finish in the
// editor.
func sourceTemplate(name string, needs []string, repo, dir string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: built from source\n", name)
	if len(needs) > 0 {
		fmt.Fprintf(&b, "needs: %s\n", strings.Join(needs, " "))
	}
	fmt.Fprintf(&b, "clone: %s %s\n", repo, dir)
	b.WriteString("# needs: can still change here; new packages are offered when you save\n\n")
	fmt.Fprintf(&b, "# Below, $ROOT is the project root: %s\n", dir)
	b.WriteString("# Commands run from $ROOT. Write how to install it: check says how ms\n")
	b.WriteString("# knows it's done (without one, the step runs every time), run what to do.\n\n")
	fmt.Fprintf(&b, "check: command -v %s\n", name)
	b.WriteString("run:   ./install.sh\n")
	return b.String()
}

// edit opens text in the editor until it is a valid label whose needs all
// exist, and returns it; "" when given up.
func (p *packages) edit(name, text string) (string, error) {
	f, err := os.CreateTemp("", "ms-"+name+"-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(text); err != nil {
		return "", err
	}
	f.Close()
	for {
		if err := runEditor(f.Name()); err != nil {
			return "", err
		}
		b, err := os.ReadFile(f.Name())
		if err != nil {
			return "", err
		}
		text = string(b)
		l, err := labels.Parse(name, name, strings.NewReader(text))
		if err != nil {
			p.fail("%v", err)
		} else if ok, err := p.resolveNeeds(name, l.Needs); err != nil {
			return "", err
		} else if ok {
			all := maps.Clone(p.labels)
			all[name] = l
			if _, err := engine.Order(all, []string{name}); err != nil {
				p.fail("%v", err)
			} else {
				return text, nil
			}
		}
		if again, err := p.confirm("edit it again?", true); err != nil || !again {
			return "", err
		}
	}
}

// runEditor opens file in $VISUAL or $EDITOR, else nvim or vi.
func runEditor(file string) error {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
		if _, err := exec.LookPath("nvim"); err == nil {
			editor = "nvim"
		}
	}
	// through sh, so EDITOR may carry arguments ("code --wait")
	c := exec.Command("sh", "-c", editor+` "$1"`, "sh", filepath.Clean(file))
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("editor %s: %w", editor, err)
	}
	return nil
}
