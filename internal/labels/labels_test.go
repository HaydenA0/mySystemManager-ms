package labels

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"mysystem-ms/internal/engine"
)

func TestParse(t *testing.T) {
	src := `# libvirt daemon and its default network
needs: qemu
  dnsmasq

check: pacman -Q libvirt
run:   pacman -S --needed --noconfirm libvirt

run: nvim --headless "+Lazy! restore" +qa

check: virsh net-info default | grep -q 'Autostart:.*yes'
run:   virsh net-autostart default
       # comments inside are dropped
       virsh net-start default
`
	got, err := Parse("libvirt", "libvirt", strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	want := engine.Label{
		Name:  "libvirt",
		Needs: []string{"qemu", "dnsmasq"},
		Steps: []engine.Step{
			{Check: "pacman -Q libvirt", Run: "pacman -S --needed --noconfirm libvirt"},
			{Run: `nvim --headless "+Lazy! restore" +qa`},
			{
				Check: "virsh net-info default | grep -q 'Autostart:.*yes'",
				Run:   "virsh net-autostart default\nvirsh net-start default",
			},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %#v\nwant %#v", got, want)
	}
}

func TestParseOnlyNeeds(t *testing.T) {
	got, err := Parse("virtualization", "virtualization", strings.NewReader("needs: qemu libvirt virt-manager\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"qemu", "libvirt", "virt-manager"}; !reflect.DeepEqual(got.Needs, want) || got.Steps != nil {
		t.Fatalf("got %#v", got)
	}
}

func TestParseErrors(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"chek: x\nrun: y\n", `f:1: unknown keyword "chek"`},
		{"pacman -S x\n", "f:1: expected keyword: value"},
		{"  run: x\n", "f:1: indented line doesn't continue a keyword"},
		{"run: x\n\n  y\n", "f:3: indented line doesn't continue a keyword"},
		{"check: a\ncheck: b\nrun: c\n", "f:2: check: but the check: on line 1 has no run:"},
		{"run: a\ncheck: b\n", "f:2: check: with no run: after it"},
		{"check:\nrun: a\n", "f:1: empty check:"},
		{"run:\n", "f:1: empty run:"},
		{"needs: a\nneeds: b\n", "f:2: needs: given twice"},
	} {
		_, err := Parse("f", "f", strings.NewReader(tc.src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: got %v, want %q", tc.src, err, tc.want)
		}
	}
}

func TestLoadDirSkipsHidden(t *testing.T) {
	dir := t.TempDir()
	write := func(name, src string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("qemu", "check: pacman -Q qemu-full\nrun: pacman -S qemu-full\n")
	write("virtualization", "needs: qemu\n")
	write(".hidden", "not a label")
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["qemu"].Name != "qemu" || got["virtualization"].Needs[0] != "qemu" {
		t.Fatalf("got %#v", got)
	}
}

func TestCreatePackageLabel(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "labels")
	path, err := Create(dir, "fastfetch", PackageText("fastfetch", false))
	if err != nil {
		t.Fatal(err)
	}
	l, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := engine.Label{Name: "fastfetch", Steps: []engine.Step{
		{Check: "pacman -Q fastfetch", Run: "sudo pacman -S --needed --noconfirm fastfetch"},
	}}
	if !reflect.DeepEqual(l["fastfetch"], want) {
		t.Fatalf("got %#v", l["fastfetch"])
	}
	if _, err := Create(dir, "fastfetch", "other"); err == nil {
		t.Fatal("overwrote an existing label")
	}
	if b, _ := os.ReadFile(path); string(b) != PackageText("fastfetch", false) {
		t.Fatalf("file changed: %q", b)
	}
}

func TestParseClone(t *testing.T) {
	home, _ := os.UserHomeDir()
	src := `needs: git go
clone: HaydenA0/Mitt-Git- ~/dev/projects/Mitt-Git-

check: command -v mitt
run:   ./install.sh
`
	got, err := Parse("mitt", "mitt", strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	root := home + "/dev/projects/Mitt-Git-"
	want := engine.Label{
		Name:  "mitt",
		Needs: []string{"git", "go"},
		Steps: []engine.Step{
			{
				Check: "test -d " + root + "/.git",
				Run: "GIT_TERMINAL_PROMPT=0 git clone https://github.com/HaydenA0/Mitt-Git-.git " + root +
					"\ngit -C " + root + " remote set-url --push origin git@github.com:HaydenA0/Mitt-Git-.git",
			},
			{Check: "command -v mitt", Run: "./install.sh", Root: root},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %#v\nwant %#v", got, want)
	}
}

func TestParseCloneErrors(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"clone: HaydenA0/x\n", "want clone: owner/repo folder"},
		{"clone: nope ~/x\n", `"nope" is not a repo`},
		{"clone: a/b dev/x\n", "want an absolute folder"},
		{"clone: a/b ~/my dir\n", "want clone: owner/repo folder"},
		{"clone: a/b ~/$(id)\n", "without spaces or special characters"},
		{"clone: a/b ~/x\nclone: a/c ~/y\n", "f:2: clone: given twice"},
		{"check: x\nclone: a/b ~/x\nrun: y\n", "clone: after a check: with no run:"},
	} {
		_, err := Parse("f", "f", strings.NewReader(tc.src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: got %v, want %q", tc.src, err, tc.want)
		}
	}
}

func TestAddNeeds(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{ // added to the existing line, the rest untouched
			"# my shell\nneeds: git\n\ncheck: pacman -Q zsh\nrun:   x\n",
			"# my shell\nneeds: git fzf eza\n\ncheck: pacman -Q zsh\nrun:   x\n",
		},
		{ // no needs: line: after the comments at the top
			"# night light\n# more\ncheck: pacman -Q gammastep\nrun:   x\n",
			"# night light\n# more\nneeds: fzf eza\ncheck: pacman -Q gammastep\nrun:   x\n",
		},
		{ // no comments either: first line
			"check: a\nrun: b\n",
			"needs: fzf eza\ncheck: a\nrun: b\n",
		},
		{ // continuation lines of needs: stay
			"needs: git   \n  go\nrun: x\n",
			"needs: git fzf eza\n  go\nrun: x\n",
		},
	} {
		got := AddNeeds(tc.text, []string{"fzf", "eza"})
		if got != tc.want {
			t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
		}
		if _, err := Parse("f", "f", strings.NewReader(got)); err != nil {
			t.Errorf("result doesn't parse: %v\n%s", err, got)
		}
	}
}

func TestParsePackagesAndAUR(t *testing.T) {
	src := `# browsers
packages: firefox
          chromium
aur:      brave-bin
`
	got, err := Parse("browser", "browser", strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	want := engine.Label{
		Name:  "browser",
		Needs: []string{"yay"},
		Steps: []engine.Step{
			{Check: "pacman -Q firefox chromium", Run: "sudo pacman -S --needed --noconfirm firefox chromium"},
			{
				Check: "pacman -Q brave-bin",
				Run: "sudo -v\nyay -S --needed --noconfirm --answerclean None --answerdiff None" +
					" --answeredit None --sudoloop brave-bin",
			},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %#v\nwant %#v", got, want)
	}

	// yay is needed once, even when the label already says so
	got, err = Parse("x", "x", strings.NewReader("needs: yay git\naur: a\naur: b\n"))
	if err != nil || !reflect.DeepEqual(got.Needs, []string{"yay", "git"}) {
		t.Fatalf("got %v, %v", got.Needs, err)
	}
	// and yay's own label can't need itself
	got, err = Parse("yay", "yay", strings.NewReader("aur: yay-bin\n"))
	if err != nil || len(got.Needs) != 0 {
		t.Fatalf("yay label: got %v, %v", got.Needs, err)
	}
}

func TestParsePackagesErrors(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"packages:\n", "f:1: empty packages:"},
		{"aur:\n", "f:1: empty aur:"},
		{"packages: firefox $(id)\n", `"$(id)" is not a package name`},
		{"aur: Brave\n", `"Brave" is not a package name`},
		{"check: x\npackages: a\nrun: y\n", "packages: after a check: with no run:"},
	} {
		_, err := Parse("f", "f", strings.NewReader(tc.src))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: got %v, want %q", tc.src, err, tc.want)
		}
	}
}
