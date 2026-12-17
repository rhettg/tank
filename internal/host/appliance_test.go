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
	if path := AppliancePath(dir, version); path != filepath.Join(dir, "guestfs", "appliance-1.52.0") {
		t.Fatal(path)
	}
}
