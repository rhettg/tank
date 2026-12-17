package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhettg/tank/internal/host"
)

func TestDoctorPass(t *testing.T) {
	var out bytes.Buffer
	r := host.Report{Checks: []host.Check{{Name: "virsh", Passed: true}}}
	if err := printDoctor(&out, r); err != nil || !strings.Contains(out.String(), "Host checks passed") {
		t.Fatalf("%s %v", out.String(), err)
	}
}

func TestHostCommandsWithoutProject(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", dir)
	t.Setenv("TANK_CACHE_DIR", dir)
	marker := filepath.Join(dir, "ran-sudo")
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte("#!/bin/sh\n: > ran-sudo\n"), 0755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	doctor := newDoctorCmd()
	doctor.SetArgs([]string{})
	doctor.SetOut(&out)
	doctor.SetErr(&out)
	if err := doctor.Execute(); err == nil || !strings.Contains(out.String(), "virsh") {
		t.Fatalf("%s %v", out.String(), err)
	}
	out.Reset()
	setup := newSetupCmd()
	setup.SetArgs([]string{})
	setup.SetOut(&out)
	setup.SetErr(&out)
	err := setup.Execute()
	if !strings.Contains(out.String(), "Automatic setup") && (err != nil || !strings.Contains(out.String(), "Preview only")) {
		t.Fatalf("%s %v", out.String(), err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("preview called sudo")
	}
}

func TestSetupApplyFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("setup refuses root")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("TANK_CACHE_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte("#!/bin/sh\necho simulated-failure >&2\nexit 42\n"), 0755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	setup := newSetupCmd()
	setup.SetArgs([]string{"--apply"})
	setup.SetOut(&out)
	setup.SetErr(&out)
	err := setup.Execute()
	if strings.Contains(out.String(), "Automatic setup") {
		t.Skip("unsupported distribution")
	}
	if err == nil || !strings.Contains(out.String(), "simulated-failure") || !strings.Contains(err.Error(), "exit status 42") {
		t.Fatalf("%s %v", out.String(), err)
	}
}
