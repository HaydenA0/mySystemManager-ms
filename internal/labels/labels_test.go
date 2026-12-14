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
	path, err := Create(dir, "fastfetch", PackageText("fastfetch"))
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
	if b, _ := os.ReadFile(path); string(b) != PackageText("fastfetch") {
		t.Fatalf("file changed: %q", b)
	}
}
