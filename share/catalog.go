package share

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Base is a named image source. Comments belong to the catalog, not project BASE files.
type Base struct{ Name, Description, Image, Source string }
type Layer struct{ Name, Directory, Description, Setup, Path, Source, EnvExample string }
type Catalog struct {
	Bases  []Base
	Layers []Layer
}

// ConfigDir returns the user catalog directory, respecting XDG_CONFIG_HOME.
func ConfigDir() (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(config, "tank"), nil
}

// CatalogForUser merges installed entries with XDG user entries. User names win.
func CatalogForUser() (Catalog, error) {
	config, err := ConfigDir()
	if err != nil {
		return Catalog{}, err
	}
	installed, err := Dir()
	if err != nil && os.Getenv("TANK_SHARE_DIR") != "" {
		return Catalog{}, err
	}
	return LoadCatalog(installed, config)
}

// LoadCatalog reads optional catalog directories without creating or modifying them.
func LoadCatalog(installed, user string) (Catalog, error) {
	bases := map[string]Base{}
	layers := map[string]Layer{}
	for i, root := range []string{installed, user} {
		if root == "" {
			continue
		}
		source := "Tank"
		if i == 1 {
			source = "user"
		}
		entries, err := catalogEntries(filepath.Join(root, "bases"))
		if err != nil {
			return Catalog{}, err
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			path := filepath.Join(root, "bases", entry.Name())
			info, err := os.Stat(path)
			if err != nil {
				return Catalog{}, fmt.Errorf("%s: %w", path, err)
			}
			if info.IsDir() {
				continue
			}
			base, err := readBase(path)
			if err != nil {
				return Catalog{}, err
			}
			base.Source = source
			bases[base.Name] = base
		}
		entries, err = catalogEntries(filepath.Join(root, "layers"))
		if err != nil {
			return Catalog{}, err
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			path := filepath.Join(root, "layers", entry.Name())
			info, err := os.Stat(path)
			if err != nil {
				return Catalog{}, fmt.Errorf("%s: %w", path, err)
			}
			if !info.IsDir() {
				continue
			}
			name := entry.Name()
			directory := name
			// Numeric directory prefixes control application order, but are not part of the override name.
			if prefix, rest, ok := strings.Cut(name, "-"); ok && allDigits(prefix) {
				name = rest
			}
			if name == "" {
				return Catalog{}, fmt.Errorf("%s: empty layer name", path)
			}
			if !hasOrder(directory) {
				directory = "50-" + directory
			}
			if directory == "10-base" {
				return Catalog{}, fmt.Errorf("%s: 10-base is reserved for project provisioning", path)
			}
			if old, ok := layers[name]; ok && old.Source == source {
				return Catalog{}, fmt.Errorf("%s: duplicate layer name %q", path, name)
			}
			path, err = filepath.Abs(path)
			if err != nil {
				return Catalog{}, err
			}
			layer := Layer{Name: name, Directory: directory, Path: path, Source: source, Description: "Custom provisioning layer"}
			for _, meta := range []struct {
				name  string
				value *string
			}{{"DESCRIPTION", &layer.Description}, {"SETUP", &layer.Setup}, {".env.example", &layer.EnvExample}} {
				value, err := os.ReadFile(filepath.Join(path, meta.name))
				if err == nil {
					*meta.value = strings.TrimSpace(string(value))
				} else if !os.IsNotExist(err) {
					return Catalog{}, err
				}
			}
			layers[name] = layer
		}
	}
	result := Catalog{}
	for _, base := range bases {
		result.Bases = append(result.Bases, base)
	}
	for _, layer := range layers {
		result.Layers = append(result.Layers, layer)
	}
	sort.Slice(result.Bases, func(i, j int) bool { return result.Bases[i].Name < result.Bases[j].Name })
	sort.Slice(result.Layers, func(i, j int) bool { return result.Layers[i].Directory < result.Layers[j].Directory })
	return result, nil
}
func catalogEntries(path string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return entries, err
}
func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
func hasOrder(s string) bool { prefix, _, ok := strings.Cut(s, "-"); return ok && allDigits(prefix) }
func readBase(path string) (Base, error) {
	base := Base{Name: filepath.Base(path)}
	file, err := os.Open(path)
	if err != nil {
		return base, err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if base.Description == "" {
				base.Description = strings.TrimSpace(strings.TrimPrefix(line, "#"))
			}
			continue
		}
		if base.Image != "" {
			return base, fmt.Errorf("%s: expected exactly one image URL or path", path)
		}
		base.Image = line
	}
	if err := scanner.Err(); err != nil {
		return base, fmt.Errorf("%s: %w", path, err)
	}
	if base.Image == "" {
		return base, fmt.Errorf("%s: missing image URL or path", path)
	}
	if strings.Contains(base.Image, "{arch}") {
		if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
			return base, fmt.Errorf("%s: no image architecture mapping for %s; use an explicit image URL", path, runtime.GOARCH)
		}
		base.Image = strings.ReplaceAll(base.Image, "{arch}", runtime.GOARCH)
	}
	if !strings.Contains(base.Image, "://") && !filepath.IsAbs(base.Image) {
		base.Image = filepath.Join(filepath.Dir(path), base.Image)
	}
	if !strings.Contains(base.Image, "://") {
		base.Image, err = filepath.Abs(base.Image)
	}
	return base, err
}
