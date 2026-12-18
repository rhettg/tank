package host

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFixedAppliance(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"kernel", "initrd", "root"} {
		if HasAppliance(dir) {
			t.Fatalf("accepted incomplete appliance before %s", name)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("test"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if !HasAppliance(dir) {
		t.Fatal("complete appliance not detected")
	}
}

func TestGuestfsVersion(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	tool := filepath.Join(dir, "virt-customize")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\necho 'virt-customize 1.52.0'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	version, err := GuestfsVersion(t.Context())
	if err != nil || version != "1.52.0" {
		t.Fatalf("got %q, %v", version, err)
	}
}

func TestApplianceToolCache(t *testing.T) {
	const legacy = "appliance-1.52.0"
	if detectPlatform("ID=ubuntu").applianceName(legacy) != legacy {
		t.Fatal("unexpected invalidation of Ubuntu cache")
	}
	arch := detectPlatform("ID=omarchy")
	current := arch.applianceName(legacy)
	if current == legacy {
		t.Fatal("reused an appliance built before GPT support was required")
	}
	arch.applianceTools = append(arch.applianceTools, dependency{"extra", "extra"})
	if arch.applianceName(legacy) == current {
		t.Fatal("reused an appliance after tool requirements changed")
	}
}
