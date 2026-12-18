package host

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPackagePlans(t *testing.T) {
	for _, tc := range []struct{ release, manager, customize, fish string }{
		{"ID=omarchy", "pacman -S --needed", "guestfs-tools", "libguestfs"},
		{"ID=derivative\nID_LIKE=\"arch linux\"", "pacman -S --needed", "guestfs-tools", "libguestfs"},
		{"ID=ubuntu", "apt-get install", "libguestfs-tools", "guestfish"},
		{"ID=fedora", "dnf install", "guestfs-tools", "libguestfs"},
	} {
		t.Run(tc.release, func(t *testing.T) {
			var r Report
			r.tools(detectPlatform(tc.release), func(tool string) bool { return tool != "virt-customize" && tool != "guestfish" }, Full)
			want := "sudo " + tc.manager + " " + tc.customize + " " + tc.fish
			if len(r.Actions) != 1 || r.Actions[0].String() != want {
				t.Fatalf("actions %v, want %s", r.Actions, want)
			}
		})
	}
}

func TestToolScope(t *testing.T) {
	has := func(tool string) bool {
		return slices.Contains([]string{"virsh", "virt-customize", "guestfish", "qemu-img", "virt-install", "xorriso", "lvm", "dhcpcd", "sgdisk"}, tool)
	}
	var build, full, unknown Report
	build.tools(detectPlatform("ID=arch"), has, Build)
	full.tools(detectPlatform("ID=arch"), has, Full)
	unknown.tools(detectPlatform("ID=other"), has, Full)
	if !build.Ready() || len(build.Actions) != 0 {
		t.Fatal(build)
	}
	if full.Ready() || len(full.Actions) != 1 || strings.Contains(full.Actions[0].String(), "cdrtools") {
		t.Fatal(full)
	}
	if unknown.Ready() || len(unknown.Actions) != 0 {
		t.Fatal(unknown)
	}
}

func TestMembership(t *testing.T) {
	var r Report
	r.membership("dev", "libvirt", false, false)
	if r.Ready() || len(r.Actions) != 1 || r.Actions[0].String() != "sudo usermod -aG libvirt -- dev" {
		t.Fatal(r)
	}
	r = Report{}
	r.membership("dev", "libvirt", true, false)
	if r.Ready() || !r.pendingLibvirt || len(r.Actions) != 0 || !strings.Contains(r.Checks[0].Hint, "Log out") {
		t.Fatal(r)
	}
	r = Report{}
	r.membership("dev", "libvirt", true, true)
	if !r.Ready() || len(r.Actions) != 0 {
		t.Fatal(r)
	}
}

func TestStorageReadOnlyProbe(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".tank-write-test")
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	var r Report
	r.storage(dir)
	if !r.Ready() {
		t.Fatal(r)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "keep" {
		t.Fatal("storage probe modified existing file")
	}
	for _, p := range []string{path, filepath.Join(dir, "missing")} {
		r = Report{}
		r.storage(p)
		if r.Ready() || len(r.Actions) > 0 {
			t.Fatal(r)
		}
	}
}

func TestNetworkApply(t *testing.T) {
	for _, tc := range []struct {
		info, want string
		fail       bool
	}{
		{"Active: yes\nAutostart: yes", "net-info", false},
		{"Active:  no\nAutostart: yes", "net-info net-start", false},
		{"Active: yes\nAutostart: no", "net-info net-autostart", false},
		{"Active: no\nAutostart: no", "net-info net-start net-autostart", false},
		{"unexpected", "net-info", true},
	} {
		var r Report
		r.ensureNetwork()
		var calls []string
		err := r.apply(func(out io.Writer, args ...string) error {
			calls = append(calls, args[len(args)-2])
			_, err := io.WriteString(out, tc.info)
			return err
		}, io.Discard)
		if (err != nil) != tc.fail || strings.Join(calls, " ") != tc.want {
			t.Errorf("%q: got %v, %v", tc.info, calls, err)
		}
	}
}

func TestApplyStopsOnFailure(t *testing.T) {
	var r Report
	r.add("pacman", "-S", "libvirt")
	r.ensureNetwork()
	failure := errors.New("install failed")
	calls := 0
	err := r.apply(func(io.Writer, ...string) error { calls++; return failure }, io.Discard)
	if !errors.Is(err, failure) || calls != 1 {
		t.Fatalf("%v after %d calls", err, calls)
	}
}

func TestNetworkPlan(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for tool, script := range map[string]string{
		"systemctl": "exit 3",
		"virsh": `[ "$LC_ALL" = C ] || exit 1
[ "$*" = "-c qemu:///system net-info default" ] || exit 1
printf 'Active: yes\nAutostart: %s\n' "$AUTOSTART"`,
	} {
		if err := os.WriteFile(filepath.Join(dir, tool), []byte("#!/bin/sh\n"+script), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct{ id, unit string }{
		{"arch", "libvirtd.service"},
		{"fedora", "virtqemud.socket"},
	} {
		var r Report
		r.network(t.Context(), detectPlatform("ID="+tc.id), false)
		if len(r.Actions) != 2 || !strings.Contains(r.Actions[0].String(), tc.unit) || !r.Actions[1].network {
			t.Fatal(r)
		}
	}
	for _, auto := range []string{"yes", "no", "unknown"} {
		t.Setenv("AUTOSTART", auto)
		var r Report
		r.network(t.Context(), platform{}, true)
		if r.Ready() != (auto == "yes") || (len(r.Actions) > 0) != (auto == "no") {
			t.Fatalf("%s: %v", auto, r)
		}
	}
}

func TestArchApplianceDependencies(t *testing.T) {
	var r Report
	r.tools(detectPlatform("ID=arch"), func(tool string) bool {
		return tool != "lvm" && tool != "dhcpcd"
	}, Build)
	if r.Ready() || len(r.Actions) != 1 {
		t.Fatalf("missing guestfs dependencies: %v", r)
	}
	for _, pkg := range []string{"lvm2", "dhcpcd"} {
		if !slices.Contains(r.Actions[0].args, pkg) {
			t.Errorf("missing %s in %v", pkg, r.Actions)
		}
	}
}

func TestMissingSGDisk(t *testing.T) {
	for _, scope := range []Scope{Build, Full} {
		var r Report
		r.tools(detectPlatform("ID=omarchy"), func(tool string) bool {
			return tool != "sgdisk"
		}, scope)
		if r.Ready() || len(r.Actions) != 1 || !slices.Contains(r.Actions[0].args, "gptfdisk") {
			t.Fatalf("scope %d should require gptfdisk: %v", scope, r)
		}
	}
}
