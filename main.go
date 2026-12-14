package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"mysystem-ms/internal/engine"
)

// labels is hardcoded until the parser exists and they move to labels/ files.
var labels = map[string]engine.Label{
	"qemu": {Name: "qemu", Steps: []engine.Step{
		{Check: "pacman -Q qemu-full", Run: "pacman -S --needed --noconfirm qemu-full"},
	}},
	"libvirt": {Name: "libvirt", Needs: []string{"qemu"}, Steps: []engine.Step{
		{Check: "pacman -Q libvirt dnsmasq", Run: "pacman -S --needed --noconfirm libvirt dnsmasq"},
		{Check: "systemctl is-enabled libvirtd && systemctl is-active libvirtd", Run: "systemctl enable --now libvirtd"},
		{Check: "id -nG anasr | grep -qw libvirt", Run: "usermod -aG libvirt anasr"},
		{
			Check: "virsh -c qemu:///system net-info default | grep -q 'Autostart:.*yes' && virsh -c qemu:///system net-info default | grep -q 'Active:.*yes'",
			Run:   "virsh -c qemu:///system net-autostart default && (virsh -c qemu:///system net-info default | grep -q 'Active:.*yes' || virsh -c qemu:///system net-start default)",
		},
	}},
	"virt-manager": {Name: "virt-manager", Needs: []string{"libvirt"}, Steps: []engine.Step{
		{Check: "pacman -Q virt-manager", Run: "pacman -S --needed --noconfirm virt-manager"},
	}},
	"virtualization": {Name: "virtualization", Needs: []string{"qemu", "libvirt", "virt-manager"}},
}

func main() {
	if len(os.Args) < 3 || (os.Args[1] != "plan" && os.Args[1] != "install") {
		fmt.Fprintln(os.Stderr, "usage: ms plan|install <label>...")
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	order, err := engine.Order(labels, os.Args[2:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "ms:", err)
		os.Exit(1)
	}
	e := &engine.Engine{
		Shell:  engine.ExecShell{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr},
		Out:    os.Stdout,
		DryRun: os.Args[1] == "plan",
	}
	if err := e.Apply(ctx, order); err != nil {
		fmt.Fprintln(os.Stderr, "ms:", err)
		os.Exit(1)
	}
}
