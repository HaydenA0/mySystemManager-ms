package main

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"mysystem-ms/internal/engine"
	"mysystem-ms/internal/labels"
	"mysystem-ms/internal/pacman"
)

// candidate is a package in no label, as ms adopt shows it.
type candidate struct {
	name, desc string
	aur        bool
	used       time.Time // when its programs last ran
	known      bool      // false: it has no programs
}

// adoption is what was decided in the adopt list.
type adoption struct {
	labels map[string][]string // label name -> packages
	ignore []string
	remove []string
}

// adopt lists the packages chosen by name that are in no label, lets each be
// given a label, ignored or removed in the editor, and does it once
// confirmed. With usedOnly, only those used in the last 30 days are listed.
func (p *packages) adopt(usedOnly bool) error {
	ignored, err := readIgnore(p.ignorePath())
	if err != nil {
		return err
	}
	chosen, err := pacman.Chosen()
	if err != nil {
		return err
	}
	covered := coveredPackages(p.labels)
	var names []string
	for _, n := range chosen {
		if !covered[n] && !ignored[n] && !p.trying.Has(n) {
			names = append(names, n)
		}
	}
	cands := candidates(names, time.Now())
	if usedOnly {
		cands = slices.DeleteFunc(cands, func(c candidate) bool { return section(c, time.Now()) != 0 })
	}
	if len(cands) == 0 {
		p.ok("every package you chose is in a label, ignored or being tried")
		p.extras(ignored)
		return nil
	}

	a, err := p.editAdopt(adoptList(cands, time.Now()), cands)
	if err != nil || a == nil {
		return err
	}
	if len(a.labels) == 0 && len(a.ignore) == 0 && len(a.remove) == 0 {
		p.info("nothing decided: everything stays for the next ms adopt")
		return nil
	}
	if ok, err := p.confirmAdoption(a); err != nil || !ok {
		return err
	}
	if err := p.applyAdoption(a, cands); err != nil {
		return err
	}
	p.extras(ignored)
	return nil
}

// candidates looks up what adopt shows about each package, most recently
// used first, then those not used for a while, then those without programs.
func candidates(names []string, now time.Time) []candidate {
	desc := pacman.Descriptions(names)
	files := pacman.FileLists(names)
	foreign := pacman.Foreign()
	var cands []candidate
	for _, n := range names {
		used, known := lastUsed(files[n])
		cands = append(cands, candidate{name: n, desc: desc[n], aur: foreign[n], used: used, known: known})
	}
	slices.SortStableFunc(cands, func(a, b candidate) int {
		if r := cmp.Compare(section(a, now), section(b, now)); r != 0 {
			return r
		}
		if r := b.used.Compare(a.used); r != 0 {
			return r
		}
		return cmp.Compare(a.name, b.name)
	})
	return cands
}

// section is where a candidate goes in the list: 0 used in the last 30 days,
// 1 not used for longer, 2 no programs.
func section(c candidate, now time.Time) int {
	switch {
	case !c.known:
		return 2
	case now.Sub(c.used) < 30*24*time.Hour:
		return 0
	}
	return 1
}

var sectionTitles = []string{
	"used in the last 30 days",
	"not used for 30+ days",
	"no programs: fonts, firmware, drivers, themes, libraries",
}

// adoptList is the text of the list to fill in.
func adoptList(cands []candidate, now time.Time) string {
	width := 0
	for _, c := range cands {
		width = max(width, len(c.name))
	}
	var b strings.Builder
	fmt.Fprintf(&b, `# ms adopt: %d packages you chose are in no label. After each one, write:
#   a label name  it goes in that label, new or existing (same name, same label)
#   ignore        never asked about again (kept in ~/.config/mysystem/ignore)
#   remove        uninstall it, with what only it needed (you confirm first)
#   -             decide later
# Then save and quit. Quit without saving, or leave everything at -, to do nothing.
`, len(cands))
	last := -1
	for _, c := range cands {
		if s := section(c, now); s != last {
			fmt.Fprintf(&b, "\n# ── %s ──\n", sectionTitles[s])
			last = s
		}
		var about []string
		if c.aur {
			about = append(about, "AUR")
		}
		if c.known {
			if now.Sub(c.used) < 30*24*time.Hour {
				about = append(about, "used "+ago(c.used, now))
			} else {
				about = append(about, fmt.Sprintf("not used for %d days", int(now.Sub(c.used).Hours()/24)))
			}
		}
		about = append(about, truncateText(c.desc, 60))
		fmt.Fprintf(&b, "%-*s  -       # %s\n", width, c.name, strings.Join(about, " · "))
	}
	return b.String()
}

// parseAdoption reads the filled-in list. Lines are "package action";
// everything after # is a comment.
func parseAdoption(text string, cands []candidate) (*adoption, error) {
	listed := map[string]bool{}
	for _, c := range cands {
		listed[c.name] = true
	}
	a := &adoption{labels: map[string][]string{}}
	seen := map[string]bool{}
	for i, line := range strings.Split(text, "\n") {
		if j := strings.Index(line, "#"); j >= 0 {
			line = line[:j]
		}
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		errf := func(format string, args ...any) error {
			return fmt.Errorf("line %d: %s", i+1, fmt.Sprintf(format, args...))
		}
		if len(f) > 2 {
			return nil, errf("want: package action, got %q", strings.Join(f, " "))
		}
		pkg, action := f[0], "-"
		if len(f) == 2 {
			action = f[1]
		}
		if !listed[pkg] {
			return nil, errf("%s isn't in the list", pkg)
		}
		if seen[pkg] {
			return nil, errf("%s is listed twice", pkg)
		}
		seen[pkg] = true
		switch action {
		case "-":
		case "ignore":
			a.ignore = append(a.ignore, pkg)
		case "remove":
			a.remove = append(a.remove, pkg)
		default:
			if !pacman.ValidName(action) {
				return nil, errf("%q isn't a label name (lowercase letters, digits, -._+@)", action)
			}
			a.labels[action] = append(a.labels[action], pkg)
		}
	}
	return a, nil
}

// editAdopt opens the list in the editor until it reads; nil when given up.
func (p *packages) editAdopt(text string, cands []candidate) (*adoption, error) {
	f, err := os.CreateTemp("", "ms-adopt-*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(text); err != nil {
		return nil, err
	}
	f.Close()
	for {
		if err := runEditor(f.Name()); err != nil {
			return nil, err
		}
		b, err := os.ReadFile(f.Name())
		if err != nil {
			return nil, err
		}
		a, err := parseAdoption(string(b), cands)
		if err == nil {
			return a, nil
		}
		p.fail("%v", err)
		if again, err := p.confirm("edit it again?", true); err != nil || !again {
			return nil, err
		}
	}
}

// confirmAdoption shows what will happen and asks to go ahead.
func (p *packages) confirmAdoption(a *adoption) (bool, error) {
	for _, l := range slices.Sorted(maps.Keys(a.labels)) {
		verb := "new label"
		if _, ok := p.labels[l]; ok {
			verb = "add to label"
		}
		fmt.Fprintf(p.out, "%s %s: %s\n", verb, p.paint("1", l), strings.Join(a.labels[l], " "))
	}
	if len(a.ignore) > 0 {
		fmt.Fprintf(p.out, "ignore: %s\n", strings.Join(a.ignore, " "))
	}
	if len(a.remove) > 0 {
		gone, err := pacman.Removal(a.remove)
		if err != nil {
			return false, err
		}
		fmt.Fprintf(p.out, "%s %s\n", p.paint("31", "remove:"), strings.Join(a.remove, " "))
		if extra := slices.DeleteFunc(gone, func(n string) bool { return slices.Contains(a.remove, n) }); len(extra) > 0 {
			p.info("        and what only they needed: %s", strings.Join(extra, " "))
		}
	}
	return p.confirm("do it?", true)
}

// applyAdoption writes the labels and the ignore list, then removes.
func (p *packages) applyAdoption(a *adoption, cands []candidate) error {
	aur := map[string]bool{}
	for _, c := range cands {
		aur[c.name] = c.aur
	}
	for _, l := range slices.Sorted(maps.Keys(a.labels)) {
		var repo, fromAUR []string
		for _, n := range a.labels[l] {
			if aur[n] {
				fromAUR = append(fromAUR, n)
			} else {
				repo = append(repo, n)
			}
		}
		var add strings.Builder
		if len(repo) > 0 {
			fmt.Fprintf(&add, "packages: %s\n", strings.Join(repo, " "))
		}
		if len(fromAUR) > 0 {
			fmt.Fprintf(&add, "aur:      %s\n", strings.Join(fromAUR, " "))
		}
		path := filepath.Join(p.dir, l)
		text := "# " + l + "\n"
		verb := "created"
		if _, ok := p.labels[l]; ok {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			text, verb = strings.TrimRight(string(b), "\n")+"\n\n", "added to"
		}
		text += add.String()
		parsed, err := labels.Parse(path, l, strings.NewReader(text))
		if err != nil {
			return err
		}
		if err := os.MkdirAll(p.dir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			return err
		}
		p.labels[l] = parsed
		p.ok("%s %s", verb, path)
	}
	if len(a.ignore) > 0 {
		if err := appendIgnore(p.ignorePath(), a.ignore); err != nil {
			return err
		}
		p.ok("ignoring %s", strings.Join(a.ignore, " "))
	}
	if len(a.remove) > 0 {
		list := strings.Join(a.remove, " ")
		l := engine.Label{Name: "remove", Steps: []engine.Step{{
			Check: "! pacman -Qq " + list + " 2>/dev/null | grep -q .",
			Run:   "sudo pacman -Rns --noconfirm " + list,
		}}}
		if err := install(p.ctx, p.e, p.ui, []engine.Label{l}); err != nil {
			return err
		}
	}
	return nil
}

// notConfig are /etc files every machine changes for itself: never worth a
// label.
var notConfig = []string{
	"/etc/fstab", "/etc/crypttab", "/etc/passwd", "/etc/group", "/etc/shadow", "/etc/gshadow",
	"/etc/shells", "/etc/subuid", "/etc/subgid", "/etc/resolv.conf", "/etc/hostname", "/etc/hosts",
	"/etc/machine-id", "/etc/locale.conf", "/etc/vconsole.conf", "/etc/adjtime",
}

// extras lists what adopt can't adopt yet: /etc files that were changed, and
// tools installed outside pacman, unless a label mentions them or they are
// ignored.
func (p *packages) extras(ignored map[string]bool) {
	var all strings.Builder
	for n := range p.labels {
		b, _ := os.ReadFile(filepath.Join(p.dir, n))
		all.Write(b)
	}
	mentioned := func(s string) bool { return ignored[s] || strings.Contains(all.String(), s) }

	var configs []string
	for _, f := range pacman.ModifiedConfigs() {
		if !slices.Contains(notConfig, f) && !mentioned(f) {
			configs = append(configs, f)
		}
	}
	home, _ := os.UserHomeDir()
	var tools []string
	for _, dir := range []string{".local/bin", "go/bin", ".cargo/bin"} {
		entries, _ := os.ReadDir(filepath.Join(home, dir))
		for _, e := range entries {
			if path := "~/" + dir + "/" + e.Name(); !mentioned(e.Name()) && !mentioned(path) {
				tools = append(tools, path)
			}
		}
	}
	if len(configs)+len(tools) == 0 {
		return
	}
	p.info("also in no label, which adopt can't take yet:")
	if len(configs) > 0 {
		p.info("  /etc files you changed: %s", strings.Join(configs, " "))
	}
	if len(tools) > 0 {
		p.info("  tools outside pacman (ms add <name>): %s", strings.Join(tools, " "))
	}
}

// coveredPackages is every package a label installs, from its pacman -Q
// checks.
func coveredPackages(all map[string]engine.Label) map[string]bool {
	covered := map[string]bool{}
	for _, l := range all {
		for _, s := range l.Steps {
			if rest, ok := strings.CutPrefix(s.Check, "pacman -Q "); ok {
				for _, n := range strings.Fields(rest) {
					covered[n] = true
				}
			}
		}
	}
	return covered
}

// ignorePath is ~/.config/mysystem/ignore, next to the labels.
func (p *packages) ignorePath() string {
	return filepath.Join(filepath.Dir(p.dir), "ignore")
}

// readIgnore reads the ignore list: one package or path per line, # comments.
func readIgnore(path string) (map[string]bool, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	ignored := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		if j := strings.Index(line, "#"); j >= 0 {
			line = line[:j]
		}
		if line = strings.TrimSpace(line); line != "" {
			ignored[line] = true
		}
	}
	return ignored, nil
}

// appendIgnore adds names to the ignore list, creating it if needed.
func appendIgnore(path string, names []string) error {
	text := ""
	if _, err := os.Stat(path); os.IsNotExist(err) {
		text = "# what ms adopt never asks about: one package or path per line\n"
	}
	text += strings.Join(names, "\n") + "\n"
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// truncateText cuts s to n characters, marking the cut.
func truncateText(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
