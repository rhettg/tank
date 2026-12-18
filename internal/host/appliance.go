package host

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Fixed appliances snapshot the optional tools installed at build time.
// Keep older caches intact but skip them when the required tools change.
func (p platform) applianceName(name string) string {
	for _, dep := range p.applianceTools {
		name += "-" + dep.tool
	}
	return name
}

// Keep privileged writes outside the group-writable Tank image store.
func setupAppliancePath() string {
	return filepath.Join("/var/cache/tank", localPlatform().applianceName("appliance"))
}

func KernelReadable() bool {
	matches, _ := filepath.Glob("/boot/vmlinuz-*")
	if len(matches) == 0 {
		matches, _ = filepath.Glob("/boot/vmlinuz*")
	}
	for _, kernel := range matches {
		if syscall.Access(kernel, read) == nil {
			return true
		}
	}
	return len(matches) == 0
}

func GuestfsVersion(ctx context.Context) (string, error) {
	output, err := query(ctx, "virt-customize", "--version")
	if err != nil {
		return "", fmt.Errorf("reading virt-customize version: %w", err)
	}
	fields := strings.Fields(output)
	if len(fields) < 2 {
		return "", fmt.Errorf("unexpected virt-customize version output: %q", output)
	}
	return fields[len(fields)-1], nil
}

func AppliancePath(dir, version string) string {
	return filepath.Join(dir, "guestfs", localPlatform().applianceName("appliance-"+version))
}

func SystemAppliance() string {
	for _, dir := range []string{
		"/usr/lib/libguestfs/appliance",
		"/usr/lib/guestfs/appliance",
		"/usr/local/lib/guestfs/appliance",
		os.Getenv("LIBGUESTFS_PATH"),
		setupAppliancePath(),
	} {
		if HasAppliance(dir) {
			return dir
		}
	}
	return ""
}

func (r *Report) appliance(ctx context.Context, dir string) {
	if KernelReadable() || r.pendingLibvirt || SystemAppliance() != "" {
		return
	}
	if version, err := GuestfsVersion(ctx); err == nil && HasAppliance(AppliancePath(dir, version)) {
		return
	}
	r.check("Guestfs appliance", false, "Build a fixed appliance with tank setup because /boot kernels are not readable")
	fixedAppliance := setupAppliancePath()
	r.add("install", "-d", "-o", "root", "-g", "libvirt", "-m", "0750", filepath.Dir(fixedAppliance))
	// Isolate root's supermin cache too when optional packages are required.
	if len(localPlatform().applianceTools) > 0 {
		r.add("install", "-d", "-m", "0750", "-g", "libvirt", fixedAppliance)
		r.add("env", "LIBGUESTFS_CACHEDIR="+fixedAppliance, "libguestfs-make-fixed-appliance", fixedAppliance)
	} else {
		r.add("libguestfs-make-fixed-appliance", fixedAppliance)
	}
	// The helper can preserve mode 0600 on its private kernel copy.
	files := []string{fixedAppliance + "/kernel", fixedAppliance + "/initrd", fixedAppliance + "/root"}
	r.add(append([]string{"chgrp", "libvirt"}, files...)...)
	r.add(append([]string{"chmod", "0640"}, files...)...)
}

func HasAppliance(dir string) bool {
	if dir == "" {
		return false
	}
	for _, name := range []string{"kernel", "initrd", "root"} {
		if syscall.Access(filepath.Join(dir, name), read) != nil {
			return false
		}
	}
	return true
}
