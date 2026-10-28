package main

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/rhettg/tank/share"
	"github.com/rhettg/tank/ui"
)

type initLayer struct{ name, directory, description, setup, path, source, envExample string }

func catalogLayers(catalog share.Catalog) []initLayer {
	layers := make([]initLayer, 0, len(catalog.Layers))
	for _, layer := range catalog.Layers {
		layers = append(layers, initLayer{layer.Name, layer.Directory, layer.Description, layer.Setup, layer.Path, layer.Source, layer.EnvExample})
	}
	return layers
}

type initPlan struct {
	base   string
	layers []initLayer
}
type initWizard struct {
	step, cursor, baseChoice int
	selected                 []bool
	bases                    []share.Base
	layers                   []initLayer
	input                    textinput.Model
	plan                     initPlan
	confirmed, cancelled     bool
	dir, validation          string
	width                    int
	height                   int
}

func newInitWizard(dir string, catalog share.Catalog) initWizard {
	input := textinput.New()
	input.Placeholder = "https://…/image.img or /path/to/image.qcow2"
	input.CharLimit = 4096
	input.Width = 62
	layers := catalogLayers(catalog)
	selected := make([]bool, len(layers))
	for i, layer := range layers {
		selected[i] = layer.name == "user-ssh"
	}
	cursor := 0
	for i, base := range catalog.Bases {
		if base.Name == "ubuntu-24.04" {
			cursor = i
		}
	}
	return initWizard{dir: dir, selected: selected, bases: catalog.Bases, layers: layers, input: input, width: 76, height: 24, cursor: cursor, baseChoice: cursor}
}

func (m initWizard) Init() tea.Cmd { return nil }
func (m initWizard) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		m.width = max(24, min(76, size.Width-4))
		m.height = size.Height
		m.input.Width = max(10, m.width-8)
		return m, nil
	}
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		if m.step == 1 {
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			return m, cmd
		}
		return m, nil
	}
	switch key.String() {
	case "ctrl+c":
		m.cancelled = true
		return m, tea.Quit
	case "esc":
		m.validation = ""
		switch m.step {
		case 0:
			m.cancelled = true
			return m, tea.Quit
		case 1:
			m.step = 0
			m.cursor = m.baseChoice
		case 2:
			if m.baseChoice == len(m.bases) {
				m.step = 1
				return m, m.input.Focus()
			}
			m.step = 0
			m.cursor = m.baseChoice
		case 3:
			m.step = 2
			m.cursor = 0
		}
		return m, nil
	}
	if m.step == 1 {
		if key.String() == "enter" {
			base := strings.TrimSpace(m.input.Value())
			if base == "" || strings.ContainsAny(base, "\r\n") {
				m.validation = "Enter a single image URL or local path."
				return m, nil
			}
			m.plan.base = base
			m.step = 2
			m.cursor = 0
			m.validation = ""
			m.input.Blur()
			return m, nil
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}
	switch key.String() {
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		limit := len(m.bases)
		if m.step == 2 {
			limit = len(m.layers)
		}
		if m.step != 3 && m.cursor < limit {
			m.cursor++
		}
	case " ":
		if m.step == 2 && m.cursor < len(m.layers) {
			m.selected[m.cursor] = !m.selected[m.cursor]
		}
	case "enter":
		switch m.step {
		case 0:
			m.baseChoice = m.cursor
			if m.cursor == len(m.bases) {
				m.step = 1
				return m, m.input.Focus()
			}
			m.plan.base = m.bases[m.cursor].Image
			m.step = 2
			m.cursor = 0
		case 2:
			if m.cursor < len(m.layers) {
				m.selected[m.cursor] = !m.selected[m.cursor]
				return m, nil
			}
			m.plan.layers = nil
			for i, layer := range m.layers {
				if m.selected[i] {
					m.plan.layers = append(m.plan.layers, layer)
				}
			}
			m.step = 3
			m.cursor = 0
		case 3:
			m.confirmed = true
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m initWizard) View() string {
	if m.cancelled || m.confirmed {
		return ""
	}
	var b strings.Builder
	b.WriteString(ui.Title.Render("TANK / NEW PROJECT") + "\n")
	b.WriteString(ui.Subtitle.Render("A disposable machine. A project you can keep.") + "\n\n")
	current := 0
	if m.step == 2 {
		current = 1
	}
	if m.step == 3 {
		current = 2
	}
	for i, label := range []string{"01 Base image", "02 Layers", "03 Review"} {
		if i > 0 {
			b.WriteString("  ·  ")
		}
		if i == current {
			b.WriteString(ui.Highlight.Render(label))
		} else {
			b.WriteString(ui.MutedStyle.Render(label))
		}
	}
	b.WriteString("\n\n")
	switch m.step {
	case 0:
		b.WriteString(ui.Bold.Render("Choose your starting point") + "\n\n")
		start, end := m.visibleRows(len(m.bases) + 1)
		if start > 0 {
			b.WriteString(ui.MutedStyle.Render("  ↑ more") + "\n")
		}
		for i := start; i < end; i++ {
			label := "Custom image URL or local path"
			if i < len(m.bases) {
				base := m.bases[i]
				label = base.Name + "  ·  " + base.Source
			}
			b.WriteString(wizardRow(m.cursor == i, label) + "\n")
		}
		if end < len(m.bases)+1 {
			b.WriteString(ui.MutedStyle.Render("  ↓ more") + "\n")
		}

		if m.cursor < len(m.bases) {
			base := m.bases[m.cursor]
			b.WriteString("\n" + ui.Highlight.Render(base.Description) + "\n" + ui.Subtitle.Render(base.Image))
		}
		b.WriteString("\n\n" + ui.Subtitle.Render("Downloads happen at build time. Release URLs may change."))
	case 1:
		b.WriteString(ui.Bold.Render("Where is your base image?") + "\n\n" + m.input.View() + "\n")
	case 2:
		b.WriteString(ui.Bold.Render("Make it yours") + "\n" + ui.Subtitle.Render("Space or Enter toggles a layer. Choose Done to continue.") + "\n\n")
		start, end := m.visibleRows(len(m.layers) + 1)
		if start > 0 {
			b.WriteString(ui.MutedStyle.Render("  ↑ more") + "\n")
		}
		for i := start; i < end; i++ {
			label := "Done — review project →"
			if i < len(m.layers) {
				layer := m.layers[i]
				check := "[ ] "
				if m.selected[i] {
					check = "[✓] "
				}
				label = check + layer.name + "  ·  " + layer.source
			}
			b.WriteString(wizardRow(m.cursor == i, label) + "\n")
		}
		if end < len(m.layers)+1 {
			b.WriteString(ui.MutedStyle.Render("  ↓ more") + "\n")
		}

		if m.cursor < len(m.layers) {
			layer := m.layers[m.cursor]
			b.WriteString("\n" + ui.Highlight.Render(layer.description) + "\n")
			if layer.setup != "" {
				b.WriteString(ui.Subtitle.Render(layer.setup) + "\n")
			}
		} else {
			b.WriteString("\n" + ui.Subtitle.Render("Review your choices before creating any files.") + "\n")
		}
	case 3:
		b.WriteString(ui.Bold.Render("Ready to create your project") + "\n\n")
		b.WriteString(ui.RenderKeyValues([]ui.KeyValueRow{
			{Label: "Directory", Value: ui.MutedStyle.Render(m.dir)},
			{Label: "Base", Value: ui.Highlight.Render(m.plan.base)},
		}) + "\n")
		for _, layer := range m.plan.layers {
			b.WriteString(ui.SuccessStyle.Render("✓ ") + layer.name + "\n")
			if layer.setup != "" {
				b.WriteString("  " + layer.setup + "\n")
			}
		}
		b.WriteString("\nCreates BASE, cloud-init.yaml, and layers/.\n")
		if initEnvExample(m.plan) != "" {
			b.WriteString("Also creates .env.example with setup instructions.\n")
		}
		b.WriteString("\n" + ui.Highlight.Render("Enter to create project"))
	}
	if m.validation != "" {
		b.WriteString("\n" + ui.ErrorStyle.Render(m.validation))
	}
	b.WriteString("\n\n" + ui.MutedStyle.Render("↑/↓ navigate  ·  esc back  ·  ctrl+c cancel"))
	return lipgloss.NewStyle().Width(m.width).Padding(1, 2).Render(b.String()) + "\n"
}
func wizardRow(active bool, label string) string {
	if active {
		return ui.Highlight.Render("› " + label)
	}
	return "  " + label
}

func initEnvExample(plan initPlan) string {
	var b strings.Builder
	for _, layer := range plan.layers {
		if layer.envExample != "" {
			b.WriteString("# " + layer.name + "\n" + layer.envExample + "\n\n")
		}
	}
	return b.String()
}

// Keep the focused choice visible when personal catalogs outgrow the terminal.
func (m initWizard) visibleRows(total int) (int, int) {
	count := max(3, m.height-18)
	start := max(0, m.cursor-count+1)
	return start, min(total, start+count)
}
