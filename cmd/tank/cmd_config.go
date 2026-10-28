package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/rhettg/tank/share"
	"github.com/rhettg/tank/ui"
	"github.com/spf13/cobra"
)

func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "config", Short: "Manage your personal base and layer catalog"}
	cmd.AddCommand(&cobra.Command{
		Use: "init", Short: "Create personal catalog directories and commented examples",
		Long: "Create the Tank user configuration directory with bases/, layers/, and commented examples.\nExisting files are preserved. Examples are hidden from the picker until renamed.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := share.ConfigDir()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			ui.PrintInfo(out, "Initializing personal catalog in %s", dir)
			for _, file := range configTemplates {
				path := filepath.Join(dir, file.name)
				if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
					return fmt.Errorf("creating catalog directory: %w", err)
				}
				dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, file.mode)
				if os.IsExist(err) {
					ui.PrintStep(out, "Kept existing %s", file.name)
					continue
				}
				if err != nil {
					return fmt.Errorf("creating %s: %w", path, err)
				}
				_, writeErr := dst.WriteString(file.content)
				closeErr := dst.Close()
				if writeErr != nil {
					return fmt.Errorf("writing %s: %w", path, writeErr)
				}
				if closeErr != nil {
					return fmt.Errorf("writing %s: %w", path, closeErr)
				}
				ui.PrintStep(out, "Created %s", file.name)
			}
			ui.PrintSuccess(out, "Personal catalog ready in %s", dir)
			ui.PrintNextSteps(out,
				"Rename bases/.example to bases/ubuntu-dev, or layers/.example to layers/60-devtools.\nEdit the examples, then run tank init in a project directory to choose them.",
				"tank init")
			return nil
		},
	})
	return cmd
}

var configTemplates = []struct {
	name, content string
	mode          os.FileMode
}{
	{"README.md", `# Your Tank catalog

Tank merges this directory with its installed catalog. User entries override
shipped entries with the same name. Existing files are preserved by config init.

## Bases

Rename bases/.example to bases/ubuntu-dev and edit it.
The filename is the name shown in tank init. The first # comment supplies its
optional description. Exactly one non-comment line supplies the image URL/path.
Relative paths resolve beside the catalog file. {arch} expands to amd64 or arm64.
The generated project's BASE contains only the resolved URL/path.

## Layers

Rename layers/.example to layers/60-devtools and edit its install script.
Use ordinary Tank hooks and directories: install, firstboot, preboot, files/,
and volumes/. Numeric prefixes control order but are excluded from override names:
60-dotfiles overrides shipped 00-dotfiles. Unnumbered layers use 50-<name>.
10-base is reserved for project provisioning. Layers are symlinked into projects.

Optional DESCRIPTION and SETUP files explain the layer in the picker.
An optional .env.example contributes placeholders to the project's .env.example.
Keep actual credentials in the project's .env.

Entries beginning with a dot are ignored, so examples stay out of the picker
until renamed. Run tank init in a project directory to see your active entries.
`, 0644},
	{"bases/.example", `# Ubuntu development baseline
# Rename this file to ubuntu-dev (or another name) to show it in tank init.
# Use exactly one image URL or local path below. {arch} uses the host architecture.
# Release URLs track publisher updates; use a dated URL for a fixed image.
https://cloud-images.ubuntu.com/releases/24.04/release/ubuntu-24.04-server-cloudimg-{arch}.img
`, 0644},
	{"layers/.example/DESCRIPTION", "My reusable development tools\n", 0644},
	{"layers/.example/install", `#!/bin/sh
set -eu

# Rename this directory to 60-devtools to show it in tank init.
# Runs as root inside the image during build. Keep provisioning idempotent.
# Example for an Ubuntu/Debian base (uncomment to enable):
# apt-get update
# apt-get install -y git curl build-essential
`, 0755},
}
