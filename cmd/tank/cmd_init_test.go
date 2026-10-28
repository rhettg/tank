package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rhettg/tank/project"
	"github.com/rhettg/tank/share"
)

func testCatalog() share.Catalog {
	root, err := filepath.Abs("../../share")
	if err != nil {
		panic(err)
	}
	catalog, err := share.LoadCatalog(root, "")
	if err != nil {
		panic(err)
	}
	var layers []share.Layer
	for _, name := range []string{"user-ssh", "dotfiles", "tailscale", "console-login", "preboot-debug"} {
		for _, layer := range catalog.Layers {
			if layer.Name == name {
				layers = append(layers, layer)
			}
		}
	}
	catalog.Layers = layers
	return catalog
}

var initLayers = catalogLayers(testCatalog())

func testInitWizard(dir string) initWizard {
	m := newInitWizard(dir, testCatalog())
	m.cursor = 0
	m.baseChoice = 0
	return m
}

func wizardKey(m initWizard, key tea.KeyType) initWizard {
	updated, _ := m.Update(tea.KeyMsg{Type: key})
	return updated.(initWizard)
}

func TestInitWizardSelectionAndBack(t *testing.T) {
	m := testInitWizard("demo")
	// Custom image allows the same test on any host architecture.
	m = wizardKey(m, tea.KeyDown)
	m = wizardKey(m, tea.KeyDown)
	m = wizardKey(m, tea.KeyEnter)
	m = wizardKey(m, tea.KeyEnter)
	if m.step != 1 || m.validation == "" {
		t.Fatal("empty custom image accepted")
	}
	m.input.SetValue("/tmp/base.qcow2")
	m = wizardKey(m, tea.KeyEnter)
	m = wizardKey(m, tea.KeyDown)
	m = wizardKey(m, tea.KeyEnter)
	if m.step != 2 || !m.selected[1] {
		t.Fatal("Enter should toggle a layer without continuing")
	}
	for m.cursor < len(initLayers) {
		m = wizardKey(m, tea.KeyDown)
	}
	m = wizardKey(m, tea.KeySpace)
	if m.step != 2 {
		t.Fatal("Space on Done should not continue")
	}
	if !strings.Contains(m.View(), "Done — review project") {
		t.Fatal("missing explicit completion action")
	}
	m = wizardKey(m, tea.KeyEnter)
	if m.step != 3 || len(m.plan.layers) != 2 || m.plan.layers[1].name != "dotfiles" {
		t.Fatalf("unexpected review: %+v", m.plan)
	}
	if !strings.Contains(m.View(), "DOTFILES_REPO") {
		t.Fatal("review omits setup requirements")
	}
	m = wizardKey(m, tea.KeyEsc)
	if m.step != 2 || !m.selected[1] {
		t.Fatal("back lost selection")
	}
	for m.cursor < len(initLayers) {
		m = wizardKey(m, tea.KeyDown)
	}
	m = wizardKey(m, tea.KeyEnter)
	m = wizardKey(m, tea.KeyEnter)
	if !m.confirmed {
		t.Fatal("review did not confirm")
	}
}

func TestInitWizardCancel(t *testing.T) {
	for _, step := range []int{0, 1, 2, 3} {
		m := testInitWizard(t.TempDir())
		m.step = step
		m = wizardKey(m, tea.KeyCtrlC)
		if !m.cancelled || m.confirmed {
			t.Fatalf("cancel failed at step %d", step)
		}
	}
}

func TestInitCreatesLoadableProject(t *testing.T) {
	shareDir, err := filepath.Abs("../../share")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TANK_SHARE_DIR", shareDir)
	dir := filepath.Join(t.TempDir(), "project")
	plan := initPlan{base: "https://example.com/base.img", layers: []initLayer{initLayers[0], initLayers[1], initLayers[2]}}
	if err := createInitProject(dir, plan); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"BASE", "cloud-init.yaml", "layers/10-base/install", "layers/00-user-ssh", "layers/00-dotfiles", "layers/00-tailscale", ".env.example"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	loaded, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Base != plan.base || len(loaded.Layers) != 4 {
		t.Fatalf("unexpected project: %+v", loaded)
	}
	example, err := os.ReadFile(filepath.Join(dir, ".env.example"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(example), "DOTFILES_REPO=") || !strings.Contains(string(example), "TAILSCALE_CLIENT_SECRET=") {
		t.Fatal("missing configuration template")
	}
	if err := createInitProject(dir, plan); err == nil {
		t.Fatal("existing project overwritten")
	}
}

func TestInitFailureLeavesDestinationUntouched(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TANK_SHARE_DIR", t.TempDir())
	missing := initLayers[0]
	missing.path = filepath.Join(dir, "missing")
	if err := createInitProject(dir, initPlan{base: "image", layers: []initLayer{missing}}); err == nil {
		t.Fatal("missing shared layer accepted")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatal("failed setup left partial project")
	}
	for _, name := range []string{"BASE", "cloud-init.yaml", "layers", ".env.example"} {
		t.Run(name, func(t *testing.T) {
			dest := t.TempDir()
			target := filepath.Join(dest, name)
			if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := createInitProject(dest, initPlan{base: "image"}); err == nil {
				t.Fatal("existing file accepted")
			}
			content, _ := os.ReadFile(target)
			if string(content) != "keep" {
				t.Fatal("existing file changed")
			}
		})
	}
}

func TestInitNonInteractive(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	cmd := newInitCmd(&dir)
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(&bytes.Buffer{})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "tank init <base-url>") {
		t.Fatalf("expected actionable terminal error, got %v", err)
	}
	shareDir, _ := filepath.Abs("../../share")
	t.Setenv("TANK_SHARE_DIR", shareDir)
	cmd = newInitCmd(&dir)
	cmd.SetArgs([]string{"/tmp/base.qcow2"})
	cmd.SetOut(&bytes.Buffer{})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "layers/00-user-ssh")); err != nil {
		t.Fatal(err)
	}
}

func TestInitWizardBackRestoresBaseCursor(t *testing.T) {
	m := testInitWizard("demo")
	m = wizardKey(m, tea.KeyEnter)
	for i := 0; i < 4; i++ {
		m = wizardKey(m, tea.KeyDown)
	}
	m = wizardKey(m, tea.KeyEsc)
	if m.step != 0 || m.cursor != m.baseChoice {
		t.Fatal("back did not restore base selection")
	}
}

func TestInitUsesPersonalCatalog(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("TANK_SHARE_DIR", t.TempDir())
	layer := filepath.Join(config, "tank", "layers", "60-personal")
	if err := os.MkdirAll(layer, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(layer, "install"), []byte("echo personal\n"), 0755); err != nil {
		t.Fatal(err)
	}
	bases := filepath.Join(config, "tank", "bases")
	if err := os.MkdirAll(bases, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bases, "my-base"), []byte("# My base\nhttps://example.com/personal.img\n"), 0644); err != nil {
		t.Fatal(err)
	}
	catalog, err := share.CatalogForUser()
	if err != nil {
		t.Fatal(err)
	}
	m := newInitWizard("demo", catalog)
	m = wizardKey(m, tea.KeyEnter)
	m = wizardKey(m, tea.KeySpace)
	m = wizardKey(m, tea.KeyDown)
	m = wizardKey(m, tea.KeyEnter)
	if m.step != 3 {
		t.Fatal("did not reach review")
	}
	dest := t.TempDir()
	if err := createInitProject(dest, m.plan); err != nil {
		t.Fatal(err)
	}
	base, err := os.ReadFile(filepath.Join(dest, "BASE"))
	if err != nil {
		t.Fatal(err)
	}
	if string(base) != "https://example.com/personal.img\n" {
		t.Fatalf("catalog comments leaked to BASE: %s", base)
	}
	target, err := os.Readlink(filepath.Join(dest, "layers", "60-personal"))
	if err != nil || target != layer {
		t.Fatalf("wrong personal layer: %s %v", target, err)
	}
}
func TestInitEmptyCatalogAndScrolling(t *testing.T) {
	m := newInitWizard("demo", share.Catalog{})
	m = wizardKey(m, tea.KeyEnter)
	m.input.SetValue("/tmp/image")
	m = wizardKey(m, tea.KeyEnter)
	if !strings.Contains(m.View(), "Done — review project") {
		t.Fatal("no completion action for empty layers")
	}
	m = wizardKey(m, tea.KeyEnter)
	if m.step != 3 {
		t.Fatal("empty catalog cannot proceed")
	}
	m.cursor = 30
	m.height = 24
	start, end := m.visibleRows(40)
	if start > m.cursor || end <= m.cursor || end-start > 6 {
		t.Fatal("focused entry not visible")
	}
}
