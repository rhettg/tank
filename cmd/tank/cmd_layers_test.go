package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLayersAvailableWithoutProject(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	installed, _ := filepath.Abs("../../share")
	t.Setenv("TANK_SHARE_DIR", installed)
	personal := filepath.Join(config, "tank/layers/60-tailscale")
	if err := os.MkdirAll(personal, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(personal, "DESCRIPTION"), []byte("My personal networking"), 0644); err != nil {
		t.Fatal(err)
	}
	projectPath := filepath.Join(t.TempDir(), "not-a-project")
	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		cmd := newLayersCmd(&projectPath)
		cmd.SetOut(&out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	output := run("--available")
	if !strings.Contains(output, "60-tailscale") || !strings.Contains(output, "My personal networking") || !strings.Contains(output, "user") || !strings.Contains(output, "Tank") {
		t.Fatal(output)
	}
	if strings.Contains(output, "00-tailscale") {
		t.Fatal("shadowed shipped entry listed")
	}
	var result struct {
		Layers []struct{ Name, Directory, Source, Description, Path string }
	}
	if err := json.Unmarshal([]byte(run("--available", "--json")), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Layers) != 5 {
		t.Fatalf("unexpected merged count: %d", len(result.Layers))
	}
	for _, layer := range result.Layers {
		if layer.Name == "tailscale" && (layer.Path != personal || layer.Source != "user") {
			t.Fatalf("wrong override: %+v", layer)
		}
	}
}
func TestLayersAvailableEmptyCatalog(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("TANK_SHARE_DIR", t.TempDir())
	path := t.TempDir()
	var out bytes.Buffer
	cmd := newLayersCmd(&path)
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--available", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"layers": []`) {
		t.Fatal(out.String())
	}
}
