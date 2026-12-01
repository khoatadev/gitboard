// Package tui implements the interactive Bubble Tea dashboard for gitboard.
package tui

import "github.com/charmbracelet/lipgloss"

type styles struct {
	title        lipgloss.Style
	version      lipgloss.Style
	accent       lipgloss.Style
	muted        lipgloss.Style
	bold         lipgloss.Style
	branch       lipgloss.Style
	green        lipgloss.Style
	red          lipgloss.Style
	yellow       lipgloss.Style
	cyan         lipgloss.Style
	activeTab    lipgloss.Style
	inactiveTab  lipgloss.Style
	pane         lipgloss.Style
	focusedPane  lipgloss.Style
	tableHeader  lipgloss.Style
	selectedRow  lipgloss.Style
	sectionTitle lipgloss.Style
	footer       lipgloss.Style
	confirmBar   lipgloss.Style
	toastOK      lipgloss.Style
	toastErr     lipgloss.Style
	helpModal    lipgloss.Style
	keyBadge     lipgloss.Style
}

func defaultStyles() styles {
	cAccent := lipgloss.AdaptiveColor{Light: "#5A32A3", Dark: "#A78BFA"}
	cGreen := lipgloss.AdaptiveColor{Light: "#16A34A", Dark: "#4ADE80"}
	cRed := lipgloss.AdaptiveColor{Light: "#DC2626", Dark: "#F87171"}
	cYellow := lipgloss.AdaptiveColor{Light: "#D97706", Dark: "#FBBF24"}
	cCyan := lipgloss.AdaptiveColor{Light: "#0891B2", Dark: "#22D3EE"}
	cBlue := lipgloss.AdaptiveColor{Light: "#2563EB", Dark: "#60A5FA"}
	cMuted := lipgloss.AdaptiveColor{Light: "#6B7280", Dark: "#9CA3AF"}
	cBorder := lipgloss.AdaptiveColor{Light: "#D1D5DB", Dark: "#374151"}
	cSelBg := lipgloss.AdaptiveColor{Light: "#E5E7EB", Dark: "#1F2937"}
	cSelFg := lipgloss.AdaptiveColor{Light: "#111827", Dark: "#F9FAFB"}
	cTabBg := lipgloss.AdaptiveColor{Light: "#EDE9FE", Dark: "#2E1065"}

	return styles{
		title:        lipgloss.NewStyle().Bold(true).Foreground(cAccent),
		version:      lipgloss.NewStyle().Foreground(cMuted),
		accent:       lipgloss.NewStyle().Bold(true).Foreground(cAccent),
		muted:        lipgloss.NewStyle().Foreground(cMuted),
		bold:         lipgloss.NewStyle().Bold(true),
		branch:       lipgloss.NewStyle().Foreground(cBlue),
		green:        lipgloss.NewStyle().Foreground(cGreen),
		red:          lipgloss.NewStyle().Bold(true).Foreground(cRed),
		yellow:       lipgloss.NewStyle().Bold(true).Foreground(cYellow),
		cyan:         lipgloss.NewStyle().Bold(true).Foreground(cCyan),
		activeTab:    lipgloss.NewStyle().Bold(true).Foreground(cAccent).Background(cTabBg).Padding(0, 1),
		inactiveTab:  lipgloss.NewStyle().Foreground(cMuted).Padding(0, 1),
		pane:         lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cBorder).Padding(0, 1),
		focusedPane:  lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cAccent).Padding(0, 1),
		tableHeader:  lipgloss.NewStyle().Bold(true).Foreground(cMuted),
		selectedRow:  lipgloss.NewStyle().Background(cSelBg).Foreground(cSelFg).Bold(true),
		sectionTitle: lipgloss.NewStyle().Bold(true).Foreground(cAccent),
		footer:       lipgloss.NewStyle().Foreground(cMuted),
		confirmBar:   lipgloss.NewStyle().Bold(true).Foreground(cYellow),
		toastOK:      lipgloss.NewStyle().Foreground(cGreen),
		toastErr:     lipgloss.NewStyle().Bold(true).Foreground(cRed),
		helpModal: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(cAccent).
			Padding(1, 2),
		keyBadge: lipgloss.NewStyle().Bold(true).Foreground(cAccent),
	}
}
