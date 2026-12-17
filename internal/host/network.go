package host

import (
	"context"
	"strings"
)

func (r *Report) network(ctx context.Context, p platform, connected bool) {
	if !connected {
		r.check("Default network", false, "Connect to system libvirt to check the default network")
		if !r.pendingLibvirt {
			r.service(ctx, p)
			r.ensureNetwork()
		}
		return
	}
	out, err := query(ctx, "virsh", "-c", uri, "net-info", "default")
	active, auto, valid := networkState(out)
	if err != nil || !valid {
		r.check("Default network", false, "Check that the default network is defined with virsh -c "+uri+" net-list --all")
		return
	}
	r.check("Default network active", active, "Check virsh -c "+uri+" net-info default and start the network")
	r.check("Default network autostart", auto, "Enable autostart for the default network")
	if !active || !auto {
		r.ensureNetwork()
	}
}

func networkState(out string) (active, auto, valid bool) {
	fields := map[string]bool{}
	for line := range strings.Lines(out) {
		key, val, _ := strings.Cut(line, ":")
		switch strings.TrimSpace(val) {
		case "yes":
			fields[strings.TrimSpace(key)] = true
		case "no":
			fields[strings.TrimSpace(key)] = false
		}
	}
	active, hasActive := fields["Active"]
	auto, hasAuto := fields["Autostart"]
	return active, auto, hasActive && hasAuto
}

// Avoid switching daemon models when an existing service is already active.
func (r *Report) service(ctx context.Context, p platform) {
	if !hasTool("systemctl") || len(p.install) == 0 {
		return
	}
	if _, err := query(ctx, "systemctl", "is-active", "--quiet", "libvirtd.service", "libvirtd.socket", "virtqemud.socket", "virtqemud.service"); err == nil {
		return
	}
	if p.modular {
		r.add("systemctl", "enable", "--now", "virtqemud.socket", "virtnetworkd.socket", "virtstoraged.socket")
	} else {
		r.add("systemctl", "enable", "--now", "libvirtd.service")
	}
}
