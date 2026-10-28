package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rhettg/tank/share"
)

func TestConfigInitTemplatesAndPreservation(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	run := func() string {
		t.Helper()
		var out bytes.Buffer
		cmd := newConfigCmd()
		cmd.SetArgs([]string{"init"})
		cmd.SetOut(&out)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	run()
	dir := filepath.Join(config, "tank")
	for _, file := range configTemplates {
		info, err := os.Stat(filepath.Join(dir, file.name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != file.mode {
			t.Fatalf("wrong permissions for %s: %v", file.name, info.Mode())
		}
	}
	catalog, err := share.LoadCatalog("", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Bases) != 0 || len(catalog.Layers) != 0 {
		t.Fatal("inactive templates appeared in catalog")
	}
	install := filepath.Join(dir, "layers/.example/install")
	if err := os.WriteFile(install, []byte("my edits\n"), 0755); err != nil {
		t.Fatal(err)
	}
	output := run()
	content, err := os.ReadFile(install)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "my edits\n" || !strings.Contains(output, "Kept existing") {
		t.Fatal("reinitializing lost edits")
	}
	if err := os.Rename(filepath.Join(dir, "bases/.example"), filepath.Join(dir, "bases/ubuntu-dev")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "layers/.example"), filepath.Join(dir, "layers/60-devtools")); err != nil {
		t.Fatal(err)
	}
	catalog, err = share.LoadCatalog("", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Bases) != 1 || catalog.Bases[0].Name != "ubuntu-dev" || len(catalog.Layers) != 1 || catalog.Layers[0].Name != "devtools" {
		t.Fatalf("activated templates not discovered: %+v", catalog)
	}
}

func TestConfigInitReportsBlockedDirectory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", root)
	if err := os.WriteFile(filepath.Join(root, "tank"), []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := newConfigCmd()
	cmd.SetArgs([]string{"init"})
	cmd.SetOut(&bytes.Buffer{})
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected error when config directory is a file")
	}
	content, _ := os.ReadFile(filepath.Join(root, "tank"))
	if string(content) != "keep" {
		t.Fatal("existing file modified")
	}
}
