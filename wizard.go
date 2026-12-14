package main

import (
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
	if !p.confirm(name+" isn't a pacman package; make a label for it? [Y/n] ", true) {
		return nil
	}
	needs, err := p.askNeeds(name)
	if err != nil {
		return err
	}
	for {
		fmt.Fprint(p.out, "how do you get it? [b]inary or [s]ource code: ")
		answer, err := p.line()
		if err != nil {
			return err
		}
		if answer == "s" || answer == "source" {
			break
		}
		if answer == "b" || answer == "binary" {
			fmt.Fprintln(p.out, "binary installs aren't supported yet; for now, choose source code")
		}
	}
	repo, err := p.askRepo()
	if err != nil {
		return err
	}
	def := "~/dev/projects/" + strings.TrimSuffix(path.Base(repo), ".git")
	fmt.Fprintf(p.out, "where should it live? [%s] ", def)
	dir, err := p.line()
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
	fmt.Fprintf(p.out, "created %s\n", file)
	l, _ := labels.Parse(file, name, strings.NewReader(text))
	p.labels[name] = l
	if !p.confirm("install it now? [Y/n] ", true) {
		return nil
	}
	order, err := engine.Order(p.labels, []string{name})
	if err != nil {
		return err
	}
	return install(p.ctx, p.e, order)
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
		fmt.Fprintln(p.out, "does it need other labels? (Enter: none)")
		if len(have) > 0 {
			fmt.Fprintf(p.out, "  your labels: %s\n", strings.Join(have, "  "))
		}
		fmt.Fprint(p.out, "> ")
		answer, err := p.line()
		if err != nil {
			return nil, err
		}
		needs, ok := strings.Fields(answer), true
		for _, n := range needs {
			if _, exists := p.labels[n]; exists {
				continue
			}
			if n == name {
				fmt.Fprintf(p.out, "%s can't need itself\n", n)
				ok = false
				break
			}
			if _, err := pacman.Find(n); err != nil {
				fmt.Fprintf(p.out, "%s is neither a label nor a pacman package\n", n)
				ok = false
				break
			}
			if !p.confirm(n+" isn't a label, but it's a pacman package: add it? [Y/n] ", true) {
				ok = false
				break
			}
			file, err := labels.Create(p.dir, n, labels.PackageText(n))
			if err != nil {
				return nil, err
			}
			p.labels[n] = packageLabel(n)
			fmt.Fprintf(p.out, "created %s\n", file)
		}
		if ok {
			return needs, nil
		}
	}
}

// askRepo asks for the source repo until it is one git can read.
func (p *packages) askRepo() (string, error) {
	for {
		fmt.Fprint(p.out, "source repo on GitHub (owner/repo): ")
		repo, err := p.line()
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
		fmt.Fprintln(p.out, err)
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
	fmt.Fprintf(&b, "clone: %s %s\n\n", repo, dir)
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
		if err == nil {
			all := maps.Clone(p.labels)
			all[name] = l
			_, err = engine.Order(all, []string{name})
		}
		if err == nil {
			return text, nil
		}
		fmt.Fprintln(p.out, p.e.Red(err.Error()))
		if !p.confirm("edit it again? [Y/n] ", true) {
			return "", nil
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
