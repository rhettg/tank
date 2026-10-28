package share

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func catalogFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}
func TestCatalogMerge(t *testing.T) {
	installed, user := t.TempDir(), t.TempDir()
	catalogFile(t, installed, "bases/ubuntu", "# Shipped Ubuntu\nhttps://example.com/shipped.img\n")
	catalogFile(t, installed, "bases/other", "https://example.com/other.img\n")
	catalogFile(t, user, "bases/ubuntu", "\n# My Ubuntu\n# More notes\nhttps://example.com/custom.img\n")
	catalogFile(t, installed, "layers/00-dotfiles/install", "echo shipped")
	catalogFile(t, installed, "layers/00-dotfiles/SETUP", "shipped setup")
	catalogFile(t, user, "layers/dotfiles/install", "echo user")
	catalogFile(t, user, "layers/dotfiles/DESCRIPTION", "My dotfiles")
	catalogFile(t, user, "layers/dotfiles/.env.example", "DOTFILES_REPO=\n")
	catalogFile(t, user, "layers/70-devtools/install", "echo tools")
	catalog, err := LoadCatalog(installed, user)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Bases) != 2 || len(catalog.Layers) != 2 {
		t.Fatalf("unexpected catalog: %+v", catalog)
	}
	base := catalog.Bases[1]
	if base.Name != "ubuntu" || base.Description != "My Ubuntu" || base.Source != "user" || base.Image != "https://example.com/custom.img" {
		t.Fatalf("bad base override: %+v", base)
	}
	layer := catalog.Layers[0]
	if layer.Name != "dotfiles" || layer.Directory != "50-dotfiles" || layer.Source != "user" || layer.Description != "My dotfiles" || layer.Setup != "" || !strings.Contains(layer.EnvExample, "DOTFILES_REPO=") {
		t.Fatalf("bad layer override: %+v", layer)
	}
	if layer.Path != filepath.Join(user, "layers/dotfiles") {
		t.Fatalf("bad layer target: %s", layer.Path)
	}
}
func TestCatalogBaseValidation(t *testing.T) {
	for _, content := range []string{"", "# No image\n", "https://example.com/a\nhttps://example.com/b\n"} {
		t.Run(content, func(t *testing.T) {
			root := t.TempDir()
			catalogFile(t, root, "bases/broken", content)
			_, err := LoadCatalog("", root)
			if err == nil || !strings.Contains(err.Error(), "broken") {
				t.Fatalf("expected path-specific validation: %v", err)
			}
		})
	}
}
func TestCatalogPathsAndArchitecture(t *testing.T) {
	root := t.TempDir()
	catalogFile(t, root, "bases/local", "# Local\n../images/base.qcow2\n")
	catalogFile(t, root, "bases/remote", "https://example.com/{arch}.img\n")
	catalog, err := LoadCatalog("", root)
	if err != nil {
		t.Fatal(err)
	}
	if catalog.Bases[0].Image != filepath.Join(root, "images/base.qcow2") {
		t.Fatal(catalog.Bases[0].Image)
	}
	if catalog.Bases[1].Image != "https://example.com/"+runtime.GOARCH+".img" {
		t.Fatal(catalog.Bases[1].Image)
	}
}
func TestCatalogEmptyAndUserOnly(t *testing.T) {
	root := t.TempDir()
	catalog, err := LoadCatalog("", filepath.Join(root, "absent"))
	if err != nil || len(catalog.Bases) != 0 || len(catalog.Layers) != 0 {
		t.Fatalf("missing optional directory: %+v %v", catalog, err)
	}
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("TANK_SHARE_DIR", filepath.Join(root, "missing-share"))
	if _, err := CatalogForUser(); err == nil {
		t.Fatal("invalid explicit share override ignored")
	}
	catalogFile(t, root, "tank/bases/personal", "https://example.com/personal.img")
	catalogFile(t, root, "tank/layers/tools/install", "echo tools")
	// A valid but empty installed directory must not prevent personal-only catalogs.
	t.Setenv("TANK_SHARE_DIR", t.TempDir())
	catalog, err = CatalogForUser()
	if err != nil || len(catalog.Bases) != 1 || len(catalog.Layers) != 1 {
		t.Fatalf("user config discovery: %+v %v", catalog, err)
	}
}
func TestCatalogRejectsDuplicateLayerNames(t *testing.T) {
	root := t.TempDir()
	catalogFile(t, root, "layers/20-tools/install", "")
	catalogFile(t, root, "layers/30-tools/install", "")
	if _, err := LoadCatalog("", root); err == nil {
		t.Fatal("ambiguous layers accepted")
	}
}
