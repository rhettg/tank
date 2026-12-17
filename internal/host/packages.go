package host

import (
	"os"
	"runtime"
	"slices"
	"strings"
)

type dependency struct {
	pkg, tool string
}

type platform struct {
	applianceTools                  []dependency
	install                         []string
	libvirt, emulator, image        string
	customize, guestfish            string
	virtInstall, iso, dns, firewall string
	modular                         bool
}

func detectPlatform(release string) platform {
	fields := map[string]string{}
	for line := range strings.Lines(release) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok {
			fields[key] = strings.Trim(value, "\"'")
		}
	}
	for _, id := range strings.Fields(fields["ID"] + " " + fields["ID_LIKE"]) {
		switch id {
		case "arch", "omarchy":
			return platform{
				// Arch supermin omits optional host packages from the appliance.
				// Tank probes LVM even on plain disks and runs networked installs.
				applianceTools: []dependency{{"lvm2", "lvm"}, {"dhcpcd", "dhcpcd"}},
				install:        []string{"pacman", "-S", "--needed"},
				libvirt:        "libvirt",
				emulator:       "qemu-base",
				image:          "qemu-img",
				customize:      "guestfs-tools",
				guestfish:      "libguestfs",
				virtInstall:    "virt-install",
				iso:            "cdrtools",
				dns:            "dnsmasq",
				firewall:       "iptables",
			}
		case "debian", "ubuntu":
			emulator := "qemu-system-x86"
			if runtime.GOARCH == "arm64" {
				emulator = "qemu-system-arm"
			}
			return platform{
				install:     []string{"apt-get", "install"},
				libvirt:     "libvirt-daemon-system libvirt-clients",
				emulator:    emulator,
				image:       "qemu-utils",
				customize:   "libguestfs-tools",
				guestfish:   "guestfish",
				virtInstall: "virtinst",
				iso:         "genisoimage",
				dns:         "dnsmasq-base",
			}
		case "fedora":
			return platform{
				install:     []string{"dnf", "install"},
				libvirt:     "libvirt libvirt-client",
				emulator:    "qemu-kvm",
				image:       "qemu-img",
				customize:   "guestfs-tools",
				guestfish:   "libguestfs",
				virtInstall: "virt-install",
				iso:         "genisoimage",
				dns:         "dnsmasq",
				modular:     true,
			}
		}
	}
	return platform{}
}

func localPlatform() platform {
	data, _ := os.ReadFile("/etc/os-release")
	return detectPlatform(string(data))
}

func (r *Report) tools(p platform, has func(string) bool, scope Scope) {
	var packages []string
	require := func(pkg string, names ...string) {
		ok := slices.ContainsFunc(names, has)
		name := strings.Join(names, " or ")
		hint := "Install " + name
		if pkg != "" {
			hint = "Install " + pkg
		}
		r.check(name, ok, hint)
		if !ok {
			for _, s := range strings.Fields(pkg) {
				if !slices.Contains(packages, s) {
					packages = append(packages, s)
				}
			}
		}
	}
	require(p.libvirt, "virsh")
	require(p.customize, "virt-customize")
	require(p.guestfish, "guestfish")
	for _, dep := range p.applianceTools {
		require(dep.pkg, dep.tool)
	}
	require(p.image, "qemu-img")
	require(p.virtInstall, "virt-install")
	require(p.iso, "genisoimage", "mkisofs", "xorriso")
	if scope == Full {
		if p.libvirt != "" {
			require(p.libvirt, "libvirtd", "virtqemud")
		}
		emulator := "qemu-system-x86_64"
		if runtime.GOARCH == "arm64" {
			emulator = "qemu-system-aarch64"
		}
		require(p.emulator, emulator, "qemu-kvm")
		require(p.dns, "dnsmasq")
		if p.firewall != "" {
			require(p.firewall, "iptables", "nft")
		}
	}
	if len(packages) > 0 {
		r.add(append(slices.Clone(p.install), packages...)...)
	}
}
