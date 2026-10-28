package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"
	"github.com/rhettg/tank/instance"
	"github.com/rhettg/tank/share"
	"github.com/rhettg/tank/ui"
	"github.com/spf13/cobra"
)

func newInitCmd(projectPath *string) *cobra.Command {
	return &cobra.Command{
		Use:   "init [base-url]",
		Short: "Initialize a project with an interactive setup",
		Long:  "Choose a base image and bundled layers interactively, then review and create the project.\nPass an image URL or local path to use the non-interactive starter setup.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := *projectPath
			if err := checkInitDestination(dir); err != nil {
				return err
			}
			plan := initPlan{}
			if len(args) == 1 {
				plan.base = strings.TrimSpace(args[0])
				catalog, err := share.CatalogForUser()
				if err != nil {
					return err
				}
				for _, layer := range catalogLayers(catalog) {
					if layer.name == "user-ssh" {
						plan.layers = []initLayer{layer}
						break
					}
				}
				if len(plan.layers) == 0 {
					return fmt.Errorf("user-ssh layer not found in user or installed catalog")
				}
			} else {
				in, inOK := cmd.InOrStdin().(*os.File)
				out, outOK := cmd.OutOrStdout().(*os.File)
				if !inOK || !outOK || !term.IsTerminal(in.Fd()) || !term.IsTerminal(out.Fd()) {
					return fmt.Errorf("interactive setup requires a terminal; use tank init <base-url> for non-interactive setup")
				}
				catalog, err := share.CatalogForUser()
				if err != nil {
					return err
				}
				result, err := tea.NewProgram(newInitWizard(dir, catalog), tea.WithInput(in), tea.WithOutput(out), tea.WithContext(cmd.Context())).Run()
				if err != nil {
					return fmt.Errorf("interactive setup: %w", err)
				}
				wizard := result.(initWizard)
				if !wizard.confirmed {
					fmt.Fprintln(cmd.OutOrStdout(), "Initialization cancelled.")
					return nil
				}
				plan = wizard.plan
			}
			if err := createInitProject(dir, plan); err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			ui.PrintSuccess(out, "Initialized project in %s", dir)
			ui.PrintStep(out, "BASE: %s", plan.base)
			for _, layer := range plan.layers {
				ui.PrintStep(out, "layers/%s: %s", layer.directory, layer.description)
			}
			if initEnvExample(plan) != "" {
				fmt.Fprintln(out, "\nCopy .env.example to .env and fill in the values before starting.")
			}
			prefix := "tank"
			if dir != "." {
				prefix = fmt.Sprintf("tank --project %q", dir)
			}
			fmt.Fprintf(out, "\nNext: %s start\n      %s ssh\n", prefix, prefix)
			return nil
		},
	}
}

func checkInitDestination(dir string) error {
	for _, name := range []string{"BASE", "cloud-init.yaml", "layers", ".env.example"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			return fmt.Errorf("cannot initialize: %s already exists in %s", name, dir)
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// Prepare everything before publishing project files. Existing files are never overwritten.
func createInitProject(dir string, plan initPlan) error {
	if plan.base == "" || strings.ContainsAny(plan.base, "\r\n") {
		return fmt.Errorf("base image must be a single non-empty URL or path")
	}
	if err := checkInitDestination(dir); err != nil {
		return err
	}
	targets := make([]string, len(plan.layers))
	for i, layer := range plan.layers {
		target := layer.path
		info, err := os.Stat(target)
		if err != nil {
			return fmt.Errorf("finding %s layer: %w", layer.name, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("layer %s is not a directory", layer.name)
		}
		targets[i] = target
	}
	cloudInit, err := instance.DefaultCloudInit()
	if err != nil {
		return fmt.Errorf("generating cloud-init: %w", err)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, ".tank-init-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	files := map[string]string{"BASE": plan.base + "\n", "cloud-init.yaml": cloudInit}
	if example := initEnvExample(plan); example != "" {
		files[".env.example"] = example
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(stage, name), []byte(content), 0644); err != nil {
			return err
		}
	}
	starter := filepath.Join(stage, "layers", "10-base")
	if err := os.MkdirAll(starter, 0755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(starter, "install"), []byte("#!/bin/sh\nset -e\n\n# Add your base provisioning here\n"), 0755); err != nil {
		return err
	}
	for i, layer := range plan.layers {
		if err := os.Symlink(targets[i], filepath.Join(stage, "layers", layer.directory)); err != nil {
			return err
		}
	}
	// Publish files exclusively, rolling back only entries created by this invocation.
	var created []string
	complete := false
	defer func() {
		if !complete {
			for _, name := range created {
				os.RemoveAll(filepath.Join(dir, name))
			}
		}
	}()
	for _, name := range []string{"cloud-init.yaml", ".env.example", "layers", "BASE"} {
		source := filepath.Join(stage, name)
		if _, err := os.Stat(source); os.IsNotExist(err) {
			continue
		}
		dest := filepath.Join(dir, name)
		if name == "layers" {
			if err := os.Mkdir(dest, 0755); err != nil {
				return err
			}
			created = append(created, name)
			entries, err := os.ReadDir(source)
			if err != nil {
				return err
			}
			for _, entry := range entries {
				if err := os.Rename(filepath.Join(source, entry.Name()), filepath.Join(dest, entry.Name())); err != nil {
					return err
				}
			}
		} else {
			src, err := os.Open(source)
			if err != nil {
				return err
			}
			dst, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
			if err != nil {
				src.Close()
				return err
			}
			created = append(created, name)
			_, copyErr := io.Copy(dst, src)
			src.Close()
			closeErr := dst.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		}
	}
	complete = true
	return nil
}
