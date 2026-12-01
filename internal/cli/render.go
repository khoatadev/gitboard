package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"

	"github.com/khoatadev/gitboard/internal/git"
)

type jsonReport struct {
	Summary git.Summary      `json:"summary"`
	Repos   []git.RepoStatus `json:"repos"`
}

// RenderJSON writes a structured JSON snapshot of summary and repos to w.
func RenderJSON(w io.Writer, repos []git.RepoStatus, summary git.Summary) error {
	if repos == nil {
		repos = []git.RepoStatus{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(jsonReport{
		Summary: summary,
		Repos:   repos,
	})
}

// RenderTable writes an aligned terminal summary table of repos to w.
func RenderTable(w io.Writer, repos []git.RepoStatus, summary git.Summary, noColor bool) {
	palette := newTablePalette(noColor)

	fmt.Fprintln(w, formatSummaryHeader(summary, palette))
	if len(repos) == 0 {
		fmt.Fprintln(w, palette.muted("No repositories matched."))
		return
	}

	const (
		wStatus  = 11
		wRepo    = 20
		wBranch  = 16
		wChanges = 14
		wSync    = 12
		wUpdated = 10
		wCommit  = 42
	)

	header := strings.Join([]string{
		palette.header(padRight("STATUS", wStatus)),
		palette.header(padRight("REPO", wRepo)),
		palette.header(padRight("BRANCH", wBranch)),
		palette.header(padRight("CHANGES", wChanges)),
		palette.header(padRight("SYNC", wSync)),
		palette.header(padRight("UPDATED", wUpdated)),
		palette.header("LAST COMMIT"),
	}, "  ")
	fmt.Fprintln(w, header)

	dividerWidth := wStatus + wRepo + wBranch + wChanges + wSync + wUpdated + wCommit + 12
	fmt.Fprintln(w, palette.muted(strings.Repeat("─", dividerWidth)))

	for _, r := range repos {
		statusLabel, statusStyle := statusBadge(r, palette)
		branchText := r.Branch
		if r.Detached {
			branchText += " (detached)"
		} else if r.State != git.StateNormal {
			branchText += " (" + string(r.State) + ")"
		}
		changesText := formatChanges(r)
		syncText := formatSync(r)
		updatedText := FormatRelativeTime(r.LastCommitTime, time.Now())
		commitText := r.LastCommitMsg
		if r.Error != "" {
			commitText = "error: " + r.Error
		} else if commitText == "" && !r.HasCommits {
			commitText = "(no commits)"
		}

		row := strings.Join([]string{
			statusStyle(padRight(truncateText(statusLabel, wStatus), wStatus)),
			palette.bold(padRight(truncateText(r.Name, wRepo), wRepo)),
			palette.branch(padRight(truncateText(branchText, wBranch), wBranch)),
			styleChanges(padRight(truncateText(changesText, wChanges), wChanges), r, palette),
			styleSync(padRight(truncateText(syncText, wSync), wSync), r, palette),
			palette.muted(padRight(truncateText(updatedText, wUpdated), wUpdated)),
			palette.commit(truncateText(commitText, wCommit), r.Error != ""),
		}, "  ")
		fmt.Fprintln(w, row)
	}
}

// FormatRelativeTime formats t as a concise human-readable duration relative to now.
func FormatRelativeTime(t, now time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := now.Sub(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 14*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%dw ago", int(d.Hours()/(24*7)))
	default:
		if t.Year() == now.Year() {
			return t.Format("Jan 2")
		}
		return t.Format("2006-01-02")
	}
}

func formatSummaryHeader(s git.Summary, p tablePalette) string {
	parts := []string{
		fmt.Sprintf("%d repos", s.Total),
		p.redIf(s.Dirty > 0, fmt.Sprintf("%d dirty", s.Dirty)),
		p.yellowIf(s.Unpushed > 0, fmt.Sprintf("%d unpushed", s.Unpushed)),
		p.cyanIf(s.Behind > 0, fmt.Sprintf("%d behind", s.Behind)),
		p.greenIf(s.Clean > 0, fmt.Sprintf("%d clean", s.Clean)),
	}
	if s.Errors > 0 {
		parts = append(parts, p.red(fmt.Sprintf("%d errors", s.Errors)))
	}
	return p.title("gitboard") + "  " + strings.Join(parts, p.muted(" • "))
}

func statusBadge(r git.RepoStatus, p tablePalette) (string, func(string) string) {
	switch {
	case r.Error != "":
		return "ERROR", p.red
	case r.Conflicts > 0:
		return "CONFLICT", p.red
	case r.IsDirty() && r.IsUnpushed():
		return "DIRTY+PUSH", p.red
	case r.IsDirty():
		return "DIRTY", p.red
	case r.Ahead > 0 && r.Behind > 0:
		return "DIVERGED", p.yellow
	case r.IsUnpushed():
		return "UNPUSHED", p.yellow
	case r.IsBehind():
		return "BEHIND", p.cyan
	case r.Detached:
		return "DETACHED", p.yellow
	case r.State != git.StateNormal:
		return strings.ToUpper(string(r.State)), p.yellow
	default:
		return "CLEAN", p.green
	}
}

func formatChanges(r git.RepoStatus) string {
	var parts []string
	if r.Conflicts > 0 {
		parts = append(parts, fmt.Sprintf("!%d", r.Conflicts))
	}
	if r.Staged > 0 {
		parts = append(parts, fmt.Sprintf("+%d", r.Staged))
	}
	if r.Modified > 0 {
		parts = append(parts, fmt.Sprintf("~%d", r.Modified))
	}
	if r.Untracked > 0 {
		parts = append(parts, fmt.Sprintf("?%d", r.Untracked))
	}
	if r.StashCount > 0 {
		parts = append(parts, fmt.Sprintf("s%d", r.StashCount))
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, " ")
}

func formatSync(r git.RepoStatus) string {
	if r.Error != "" {
		return "-"
	}
	if !r.HasRemote {
		return "no remote"
	}
	if !r.HasUpstream {
		if r.Detached {
			return "detached"
		}
		if r.HasCommits {
			return "no upstream"
		}
		return "empty"
	}
	switch {
	case r.Ahead > 0 && r.Behind > 0:
		return fmt.Sprintf("↑%d ↓%d", r.Ahead, r.Behind)
	case r.Ahead > 0:
		return fmt.Sprintf("↑%d", r.Ahead)
	case r.Behind > 0:
		return fmt.Sprintf("↓%d", r.Behind)
	default:
		return "synced"
	}
}

func styleChanges(text string, r git.RepoStatus, p tablePalette) string {
	if r.IsDirty() {
		return p.red(text)
	}
	return p.muted(text)
}

func styleSync(text string, r git.RepoStatus, p tablePalette) string {
	switch {
	case r.IsUnpushed():
		return p.yellow(text)
	case r.IsBehind():
		return p.cyan(text)
	case r.HasRemote && r.HasUpstream:
		return p.green(text)
	default:
		return p.muted(text)
	}
}

func padRight(s string, width int) string {
	n := utf8.RuneCountInString(s)
	if n >= width {
		return s
	}
	return s + strings.Repeat(" ", width-n)
}

func truncateText(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	return string(runes[:max-1]) + "…"
}

type tablePalette struct {
	noColor bool
	title   func(string) string
	header  func(string) string
	bold    func(string) string
	branch  func(string) string
	muted   func(string) string
	red     func(string) string
	yellow  func(string) string
	cyan    func(string) string
	green   func(string) string
}

func newTablePalette(noColor bool) tablePalette {
	if noColor {
		plain := func(s string) string { return s }
		return tablePalette{
			noColor: true,
			title:   plain,
			header:  plain,
			bold:    plain,
			branch:  plain,
			muted:   plain,
			red:     plain,
			yellow:  plain,
			cyan:    plain,
			green:   plain,
		}
	}

	render := func(st lipgloss.Style) func(string) string {
		return func(s string) string { return st.Render(s) }
	}

	return tablePalette{
		title:  render(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#5A32A3", Dark: "#A78BFA"})),
		header: render(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#4B5563", Dark: "#9CA3AF"})),
		bold:   render(lipgloss.NewStyle().Bold(true)),
		branch: render(lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#2563EB", Dark: "#60A5FA"})),
		muted:  render(lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#6B7280", Dark: "#6B7280"})),
		red:    render(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#DC2626", Dark: "#F87171"})),
		yellow: render(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#D97706", Dark: "#FBBF24"})),
		cyan:   render(lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#0891B2", Dark: "#22D3EE"})),
		green:  render(lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#16A34A", Dark: "#4ADE80"})),
	}
}

func (p tablePalette) redIf(cond bool, s string) string {
	if cond {
		return p.red(s)
	}
	return p.muted(s)
}

func (p tablePalette) yellowIf(cond bool, s string) string {
	if cond {
		return p.yellow(s)
	}
	return p.muted(s)
}

func (p tablePalette) cyanIf(cond bool, s string) string {
	if cond {
		return p.cyan(s)
	}
	return p.muted(s)
}

func (p tablePalette) greenIf(cond bool, s string) string {
	if cond {
		return p.green(s)
	}
	return p.muted(s)
}

func (p tablePalette) commit(s string, isErr bool) string {
	if isErr {
		return p.red(s)
	}
	return p.muted(s)
}
