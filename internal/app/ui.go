package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

type pickerItem struct {
	item     CatalogItem
	repoRoot string
}

func (i pickerItem) Title() string {
	if i.item.Target != nil {
		return i.item.Target.Title()
	}
	return i.item.Group.Title()
}

func (i pickerItem) Description() string {
	if i.item.Target != nil {
		target := i.item.Target
		relDir, _ := filepath.Rel(i.repoRoot, target.WorkingDir)
		parts := []string{string(target.Kind), filepath.ToSlash(relDir)}
		if target.Risk == RiskHigh {
			parts = append(parts, "HIGH RISK")
		}
		if target.Unavailable != "" {
			parts = append(parts, "UNAVAILABLE")
		}
		return strings.Join(parts, " · ")
	}
	parts := []string{"group", strings.Join(i.item.Group.Targets, " → ")}
	if i.item.Group.Risk == RiskHigh {
		parts = append(parts, "HIGH RISK")
	}
	return strings.Join(parts, " · ")
}

func (i pickerItem) FilterValue() string { return i.item.FilterValue() }

type pickerModel struct {
	list     list.Model
	selected *CatalogItem
	canceled bool
}

func newPicker(catalog *Catalog, query string, showHidden bool) pickerModel {
	items := make([]list.Item, 0)
	for _, item := range catalog.VisibleItems(showHidden) {
		items = append(items, pickerItem{item: item, repoRoot: catalog.Root})
	}
	delegate := list.NewDefaultDelegate()
	delegate.SetSpacing(0)
	model := list.New(items, delegate, 100, 24)
	model.Title = "Deployments (Enter: select · Esc: cancel)"
	model.SetStatusBarItemName("target", "targets")
	model.SetShowPagination(true)
	model.SetShowHelp(false)
	if query != "" {
		model.SetFilterText(query)
	}
	return pickerModel{list: model}
}

func (m pickerModel) Init() tea.Cmd { return nil }

func (m pickerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch message := msg.(type) {
	case tea.WindowSizeMsg:
		m.list.SetSize(message.Width, message.Height)
	case tea.KeyPressMsg:
		switch message.String() {
		case "ctrl+c", "esc":
			m.canceled = true
			return m, tea.Quit
		case "enter":
			if !m.list.SettingFilter() {
				if selected, ok := m.list.SelectedItem().(pickerItem); ok {
					item := selected.item
					m.selected = &item
					return m, tea.Quit
				}
			}
		}
	}
	updated, command := m.list.Update(msg)
	m.list = updated
	return m, command
}

func (m pickerModel) View() tea.View {
	view := tea.NewView(m.list.View())
	view.AltScreen = true
	view.WindowTitle = "Deploy"
	return view
}

func pickTarget(catalog *Catalog, query string, showHidden bool) (*CatalogItem, error) {
	model := newPicker(catalog, query, showHidden)
	program := tea.NewProgram(model)
	result, err := program.Run()
	if err != nil {
		return nil, err
	}
	final, ok := result.(pickerModel)
	if !ok {
		return nil, fmt.Errorf("unexpected picker result")
	}
	return final.selected, nil
}
