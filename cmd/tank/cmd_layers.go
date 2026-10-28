package main

import (
	"fmt"
	"io"
	"os"

	"github.com/charmbracelet/x/term"
	"github.com/rhettg/tank/build"
	"github.com/rhettg/tank/project"
	"github.com/rhettg/tank/share"
	"github.com/rhettg/tank/ui"
	"github.com/spf13/cobra"
)

func newLayersCmd(projectPath *string) *cobra.Command {
	var jsonOutput, available bool

	cmd := &cobra.Command{
		Use:   "layers",
		Short: "List project layers or browse available layers",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			if available {
				return listAvailableLayers(out, jsonOutput)
			}
			p, err := project.Load(*projectPath)
			if err != nil {
				return fmt.Errorf("loading project: %w", err)
			}

			_, _, rootSize, err := project.CollectVolumes(p.Layers)
			if err != nil {
				return fmt.Errorf("collecting volumes: %w", err)
			}
			resolvedRootSize, err := build.ResolveRootSize(rootSize)
			if err != nil {
				return err
			}

			stages := p.BuildChain(resolvedRootSize)
			cacheByLayer := make(map[string]ui.LayerCacheStatus)
			if len(stages) > 0 {
				for _, stage := range stages[1:] {
					if stage.Layer == nil {
						continue
					}
					if build.BuildImageExists(stage.Hash) {
						cacheByLayer[stage.Layer.Name] = ui.LayerCacheCached
					} else if stage.Layer.HasScript || stage.Layer.HasFiles || stage.Layer.HasFirstboot {
						cacheByLayer[stage.Layer.Name] = ui.LayerCacheBuild
					}
				}
			}

			baseCached := build.BaseImageCached(p.Base)

			rows := make([]ui.LayerRow, len(p.Layers))
			for i, layer := range p.Layers {
				cacheStatus := cacheByLayer[layer.Name]
				if cacheStatus == "" {
					if layer.HasScript || layer.HasFiles || layer.HasFirstboot {
						cacheStatus = ui.LayerCacheBuild
					} else {
						cacheStatus = ui.LayerCacheNA
					}
				}

				rows[i] = ui.LayerRow{
					Name:    layer.Name,
					Script:  layer.HasScript,
					Files:   layer.HasFiles,
					Volumes: len(layer.Volumes) > 0,
					Hash:    layer.ContentHash,
					Cache:   cacheStatus,
				}
			}

			if jsonOutput {
				type layerResult struct {
					Name       string `json:"name"`
					Hash       string `json:"hash"`
					HasScript  bool   `json:"has_script"`
					HasFiles   bool   `json:"has_files"`
					HasVolumes bool   `json:"has_volumes"`
					Cache      string `json:"cache"`
				}

				result := struct {
					Base       string        `json:"base"`
					BaseCached bool          `json:"base_cached"`
					Layers     []layerResult `json:"layers"`
				}{
					Base:       p.Base,
					BaseCached: baseCached,
					Layers:     make([]layerResult, len(rows)),
				}

				for i, row := range rows {
					result.Layers[i] = layerResult{
						Name:       row.Name,
						Hash:       row.Hash,
						HasScript:  row.Script,
						HasFiles:   row.Files,
						HasVolumes: row.Volumes,
						Cache:      string(row.Cache),
					}
				}

				return writeJSON(out, result)
			}

			fmt.Fprintln(out, ui.RenderLayerTable(p.Base, baseCached, rows))
			return nil
		},
	}
	cmd.Flags().BoolVar(&available, "available", false, "list user and shipped catalog layers without requiring a project")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "print machine-readable JSON")
	return cmd
}

func listAvailableLayers(out io.Writer, jsonOutput bool) error {
	catalog, err := share.CatalogForUser()
	if err != nil {
		return fmt.Errorf("loading layer catalog: %w", err)
	}
	type layerResult struct {
		Name        string `json:"name"`
		Directory   string `json:"directory"`
		Source      string `json:"source"`
		Description string `json:"description"`
		Setup       string `json:"setup,omitempty"`
		Path        string `json:"path"`
	}
	layers := make([]layerResult, 0, len(catalog.Layers))
	for _, layer := range catalog.Layers {
		layers = append(layers, layerResult{layer.Name, layer.Directory, layer.Source, layer.Description, layer.Setup, layer.Path})
	}
	if jsonOutput {
		return writeJSON(out, struct {
			Layers []layerResult `json:"layers"`
		}{layers})
	}
	rows := make([]ui.AvailableLayerRow, len(layers))
	for i, layer := range layers {
		rows[i] = ui.AvailableLayerRow{Name: layer.Directory, Source: layer.Source, Description: layer.Description}
	}
	width := 100
	if file, ok := out.(*os.File); ok {
		if columns, _, err := term.GetSize(file.Fd()); err == nil && columns > 0 {
			width = columns
		}
	}
	_, err = fmt.Fprintln(out, ui.RenderAvailableLayerTable(rows, width))
	return err
}
