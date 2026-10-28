package ui

import (
	"github.com/charmbracelet/x/term"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"
)

// InstanceRow represents a row in the instance table
type InstanceRow struct {
	Name   string
	Status string
	IP     string
}

// RenderInstanceTable renders a styled table of instances
func RenderInstanceTable(rows []InstanceRow, width ...int) string {
	if len(rows) == 0 {
		return MutedStyle.Render("No instances found")
	}

	headerStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(Primary).
		Padding(0, 1)

	cellStyle := lipgloss.NewStyle().
		Padding(0, 1)

	data := make([][]string, len(rows))
	for i, row := range rows {
		data[i] = []string{row.Name, row.Status, row.IP}
	}

	t := table.New().
		Border(lipgloss.NormalBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(Muted)).
		Headers("NAME", "STATUS", "IP").
		Rows(data...).
		StyleFunc(func(row, col int) lipgloss.Style {
			if row == table.HeaderRow {
				return headerStyle
			}
			return cellStyle
		})

	return fitTable(t, width)
}

// LayerRow represents a row in the layer table
type LayerRow struct {
	Name    string
	Script  bool
	Files   bool
	Volumes bool
	Hash    string
	Cache   LayerCacheStatus
}

// LayerCacheStatus represents the cache state for a layer.
type LayerCacheStatus string

const (
	LayerCacheCached LayerCacheStatus = "cached"
	LayerCacheBuild  LayerCacheStatus = "build"
	LayerCacheNA     LayerCacheStatus = "n/a"
)

// RenderLayerTable renders a styled table of layers
func RenderLayerTable(base string, baseCached bool, rows []LayerRow, width ...int) string {
	var out strings.Builder

	baseStatus := MutedStyle.Render("(not cached)")
	if baseCached {
		baseStatus = SuccessStyle.Render("(cached)")
	}

	out.WriteString(Bold.Render("Base: ") + Highlight.Render(base) + " " + baseStatus + "\n\n")

	if len(rows) == 0 {
		out.WriteString(MutedStyle.Render("No layers"))
		return out.String()
	}

	data := make([][]string, len(rows))
	for i, row := range rows {
		scriptMark := MutedStyle.Render("·")
		if row.Script {
			scriptMark = SuccessStyle.Render("▪")
		}

		filesMark := MutedStyle.Render("·")
		if row.Files {
			filesMark = SuccessStyle.Render("▪")
		}

		volumesMark := MutedStyle.Render("·")
		if row.Volumes {
			volumesMark = SuccessStyle.Render("▪")
		}

		cacheLabel := renderLayerCache(row.Cache)

		data[i] = []string{
			row.Name,
			scriptMark,
			filesMark,
			volumesMark,
			cacheLabel,
			FormatHash(row.Hash),
		}
	}

	headerStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(Primary).
		Padding(0, 1)

	cellStyle := lipgloss.NewStyle().
		Padding(0, 1)

	t := table.New().
		Border(lipgloss.NormalBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(Muted)).
		Headers("NAME", "SCRIPT", "FILES", "VOLUMES", "CACHE", "HASH").
		Rows(data...).
		StyleFunc(func(row, col int) lipgloss.Style {
			if row == table.HeaderRow {
				return headerStyle
			}
			return cellStyle
		})

	out.WriteString(fitTable(t, width))
	return out.String()
}

func renderLayerCache(status LayerCacheStatus) string {
	switch status {
	case LayerCacheCached:
		return SuccessStyle.Render(string(status))
	case LayerCacheBuild:
		return Highlight.Render(string(status))
	case LayerCacheNA:
		return MutedStyle.Render(string(status))
	default:
		return MutedStyle.Render("unknown")
	}
}

// VolumeRow represents a row in the volume table
type VolumeRow struct {
	Name     string
	Size     string
	Instance string
	Path     string
}

// RenderVolumeTable renders a styled table of volumes
func RenderVolumeTable(rows []VolumeRow, width ...int) string {
	if len(rows) == 0 {
		return MutedStyle.Render("No volumes found")
	}

	headerStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(Primary).
		Padding(0, 1)

	cellStyle := lipgloss.NewStyle().
		Padding(0, 1)

	data := make([][]string, len(rows))
	for i, row := range rows {
		data[i] = []string{row.Name, row.Size, row.Instance, row.Path}
	}

	t := table.New().
		Border(lipgloss.NormalBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(Muted)).
		Headers("NAME", "SIZE", "INSTANCE", "PATH").
		Rows(data...).
		StyleFunc(func(row, col int) lipgloss.Style {
			if row == table.HeaderRow {
				return headerStyle
			}
			return cellStyle
		})

	return fitTable(t, width)
}

// AvailableLayerRow describes a layer in the merged user and shipped catalog.
type AvailableLayerRow struct {
	Name, Source, Description string
}

// RenderAvailableLayerTable uses the same semantic palette and borders as project layers.
func RenderAvailableLayerTable(rows []AvailableLayerRow, width int) string {
	if len(rows) == 0 {
		return MutedStyle.Render("No available layers") + "\n\n" + MutedStyle.Render("Run tank config init to create your personal catalog.")
	}
	data := make([][]string, len(rows))
	for i, row := range rows {
		data[i] = []string{row.Name, row.Source, strings.Join(strings.Fields(row.Description), " ")}
	}
	cell := lipgloss.NewStyle().Padding(0, 1)
	t := table.New().
		Border(lipgloss.NormalBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(Muted)).
		Headers("NAME", "SOURCE", "DESCRIPTION").
		Rows(data...).
		Wrap(true).
		StyleFunc(func(row, col int) lipgloss.Style {
			if row == table.HeaderRow {
				return cell.Bold(true).Foreground(Primary)
			}
			switch col {
			case 0:
				return cell.Foreground(Secondary)
			case 1:
				if rows[row].Source == "user" {
					return cell.Foreground(Secondary)
				}
				return cell.Foreground(Muted)
			default:
				return cell
			}
		})
	return fitTable(t, []int{width}) + "\n\n" + MutedStyle.Render("Personal layers override shipped layers with the same name.")
}

// StatusLayerRow preserves the hook and content summary shown by status.
type StatusLayerRow struct {
	Name, Hash string
	Flags      []string
}

func RenderStatusLayerTable(rows []StatusLayerRow, width ...int) string {
	if len(rows) == 0 {
		return MutedStyle.Render("No layers")
	}
	data := make([][]string, len(rows))
	for i, row := range rows {
		flags := strings.Join(row.Flags, ", ")
		if flags == "" {
			flags = "—"
		}
		data[i] = []string{Highlight.Render(row.Name), flags, FormatHash(row.Hash)}
	}
	return renderResourceTable([]string{"NAME", "CONTENT", "HASH"}, data, width...)
}

type StatusVolumeRow struct{ Name, Kind, Size, Mount, Details string }

func RenderStatusVolumeTable(rows []StatusVolumeRow, width ...int) string {
	if len(rows) == 0 {
		return MutedStyle.Render("No volumes")
	}
	data := make([][]string, len(rows))
	for i, row := range rows {
		size := row.Size
		if size == "" {
			size = "—"
		}
		data[i] = []string{Highlight.Render(row.Name), row.Kind, size, MutedStyle.Render(row.Mount), row.Details}
	}
	return renderResourceTable([]string{"NAME", "TYPE", "SIZE", "MOUNT", "DETAILS"}, data, width...)
}

func renderResourceTable(headers []string, data [][]string, width ...int) string {
	cell := lipgloss.NewStyle().Padding(0, 1)
	t := table.New().Border(lipgloss.NormalBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(Muted)).
		Headers(headers...).Rows(data...).
		StyleFunc(func(row, col int) lipgloss.Style {
			if row == table.HeaderRow {
				return cell.Bold(true).Foreground(Primary)
			}
			return cell
		})
	return fitTable(t, width)
}

// OutputWidth uses the output terminal, with a predictable width for captured output.
func OutputWidth(out io.Writer) int {
	if file, ok := out.(*os.File); ok {
		if width, _, err := term.GetSize(file.Fd()); err == nil && width > 0 {
			return width
		}
	}
	return 100
}

// Only constrain tables that would overflow; short tables retain their natural size.
func fitTable(t *table.Table, width []int) string {
	rendered := t.Render()
	if len(width) > 0 && width[0] > 0 && lipgloss.Width(rendered) > width[0] {
		return t.Width(width[0]).Wrap(true).Render()
	}
	return rendered
}
