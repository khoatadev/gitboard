package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/khoatadev/gitboard/internal/config"
	"github.com/khoatadev/gitboard/internal/git"
	"github.com/khoatadev/gitboard/internal/scanner"
)

const (
	defaultWidth     = 120
	defaultHeight    = 36
	splitWideMin     = 100
	maxDetailCommits = 8
)

// Options configures the interactive Bubble Tea dashboard.
type Options struct {
	Roots      []string
	Repos      []string
	MaxDepth   int
	Ignore     []string
	Fetch      bool
	Filter     git.FilterMode
	Sort       git.SortMode
	ConfigPath string
	Version    string
}

// Run launches the interactive Bubble Tea dashboard in the alternate screen buffer.
func Run(ctx context.Context, opts Options) error {
	m := newModel(ctx, opts)
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

type reposLoadedMsg struct {
	repos      []git.RepoStatus
	statusNote string
	err        error
}

type detailLoadedMsg struct {
	detail git.RepoDetail
}

type singleRefreshedMsg struct {
	status git.RepoStatus
}

type actionFinishedMsg struct {
	result git.ActionResult
	status git.RepoStatus
}

type fetchAllFinishedMsg struct {
	repos   []git.RepoStatus
	fetched int
	failed  int
}

type execFinishedMsg struct {
	repoPath string
	action   string
	err      error
}

type browserOpenedMsg struct {
	url string
	err error
}

type confirmAction struct {
	kind   string
	status git.RepoStatus
	prompt string
}

// Model implements tea.Model for the gitboard dashboard.
type Model struct {
	ctx    context.Context
	opts   Options
	styles styles

	width  int
	height int

	allRepos []git.RepoStatus
	visible  []git.RepoStatus
	summary  git.Summary
	details  map[string]git.RepoDetail

	filter      git.FilterMode
	sortMode    git.SortMode
	cursor      int
	scrollOff   int
	showDetail  bool
	showHelp    bool
	searching   bool
	searchInput textinput.Model
	searchQuery string

	loading        bool
	busy           bool
	busyText       string
	spinner        spinner.Model
	pendingConfirm *confirmAction
	statusMsg      string
	statusIsErr    bool
}

func newModel(ctx context.Context, opts Options) Model {
	if ctx == nil {
		ctx = context.Background()
	}

	sp := spinner.New()
	sp.Spinner = spinner.Dot

	ti := textinput.New()
	ti.Placeholder = "filter by name, branch, or path..."
	ti.Prompt = "/ "
	ti.CharLimit = 80

	return Model{
		ctx:         ctx,
		opts:        opts,
		styles:      defaultStyles(),
		width:       defaultWidth,
		height:      defaultHeight,
		details:     make(map[string]git.RepoDetail),
		filter:      opts.Filter,
		sortMode:    opts.Sort,
		showDetail:  true,
		searching:   false,
		searchInput: ti,
		loading:     true,
		busy:        true,
		busyText:    startupBusyText(opts.Fetch),
		spinner:     sp,
	}
}

func startupBusyText(fetch bool) string {
	if fetch {
		return "Scanning and fetching repositories..."
	}
	return "Scanning repositories..."
}

// Init starts the spinner and initial repository discovery/inspection.
func (m Model) Init() tea.Cmd {
	return tea.Batch(
		m.spinner.Tick,
		loadReposCmd(m.ctx, m.opts, m.opts.Fetch),
	)
}

// Update handles Bubble Tea messages and user keyboard interactions.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.ensureCursorInView()
		return m, nil

	case spinner.TickMsg:
		if m.loading || m.busy {
			var cmd tea.Cmd
			m.spinner, cmd = m.spinner.Update(msg)
			return m, cmd
		}
		return m, nil

	case reposLoadedMsg:
		m.loading = false
		m.busy = false
		m.busyText = ""
		if msg.err != nil {
			m.setStatus(msg.err.Error(), true)
			return m, nil
		}
		m.allRepos = msg.repos
		m.details = make(map[string]git.RepoDetail)
		m.recomputeVisible("")
		if msg.statusNote != "" {
			m.setStatus(msg.statusNote, false)
		} else {
			m.setStatus(fmt.Sprintf("Loaded %d repositories", len(m.allRepos)), false)
		}
		if cmd := m.ensureDetailCmd(); cmd != nil {
			cmds = append(cmds, cmd)
		}
		return m, tea.Batch(cmds...)

	case detailLoadedMsg:
		m.details[msg.detail.Path] = msg.detail
		return m, nil

	case singleRefreshedMsg:
		m.replaceRepoStatus(msg.status)
		delete(m.details, msg.status.Path)
		if cmd := m.ensureDetailCmd(); cmd != nil {
			cmds = append(cmds, cmd)
		}
		return m, tea.Batch(cmds...)

	case actionFinishedMsg:
		m.busy = false
		m.busyText = ""
		m.replaceRepoStatus(msg.status)
		delete(m.details, msg.status.Path)
		if msg.result.Err != nil {
			m.setStatus(fmt.Sprintf("%s %s failed: %v", msg.result.Action, msg.status.Name, msg.result.Err), true)
		} else {
			m.setStatus(fmt.Sprintf("%s %s completed (%s)", msg.result.Action, msg.status.Name, msg.result.Duration.Round(time.Millisecond)), false)
		}
		if cmd := m.ensureDetailCmd(); cmd != nil {
			cmds = append(cmds, cmd)
		}
		return m, tea.Batch(cmds...)

	case fetchAllFinishedMsg:
		m.busy = false
		m.busyText = ""
		m.allRepos = msg.repos
		m.details = make(map[string]git.RepoDetail)
		m.recomputeVisible(m.selectedPath())
		if msg.failed > 0 {
			m.setStatus(fmt.Sprintf("Fetched %d repos (%d failed)", msg.fetched, msg.failed), true)
		} else {
			m.setStatus(fmt.Sprintf("Fetched %d repositories", msg.fetched), false)
		}
		if cmd := m.ensureDetailCmd(); cmd != nil {
			cmds = append(cmds, cmd)
		}
		return m, tea.Batch(cmds...)

	case execFinishedMsg:
		delete(m.details, msg.repoPath)
		if msg.err != nil {
			m.setStatus(fmt.Sprintf("%s exited: %v", msg.action, msg.err), true)
		} else {
			m.setStatus(fmt.Sprintf("Returned from %s; refreshed status", msg.action), false)
		}
		return m, refreshOneCmd(m.ctx, msg.repoPath)

	case browserOpenedMsg:
		if msg.err != nil {
			m.setStatus(fmt.Sprintf("Open browser failed: %v", msg.err), true)
		} else {
			m.setStatus(fmt.Sprintf("Opened %s", msg.url), false)
		}
		return m, nil

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	if m.searching {
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()

	if key == "ctrl+c" {
		return m, tea.Quit
	}

	if m.showHelp {
		switch key {
		case "?", "esc", "q":
			m.showHelp = false
		}
		return m, nil
	}

	if m.pendingConfirm != nil {
		pending := m.pendingConfirm
		m.pendingConfirm = nil
		if key == "y" || key == "Y" {
			m.busy = true
			m.busyText = fmt.Sprintf("Pushing %s...", pending.status.Name)
			return m, tea.Batch(m.spinner.Tick, pushRepoCmd(m.ctx, pending.status))
		}
		m.setStatus("Push canceled", false)
		return m, nil
	}

	if m.searching {
		switch key {
		case "esc":
			m.searching = false
			m.searchInput.Blur()
			m.searchInput.SetValue("")
			m.searchQuery = ""
			m.recomputeVisible(m.selectedPath())
			return m, m.ensureDetailCmd()
		case "enter":
			m.searching = false
			m.searchInput.Blur()
			return m, m.ensureDetailCmd()
		default:
			prev := m.searchInput.Value()
			var cmd tea.Cmd
			m.searchInput, cmd = m.searchInput.Update(msg)
			if m.searchInput.Value() != prev {
				m.searchQuery = m.searchInput.Value()
				m.recomputeVisible(m.selectedPath())
				return m, tea.Batch(cmd, m.ensureDetailCmd())
			}
			return m, cmd
		}
	}

	switch key {
	case "q":
		return m, tea.Quit
	case "?":
		m.showHelp = true
		return m, nil
	case "esc":
		if m.searchQuery != "" {
			m.searchQuery = ""
			m.searchInput.SetValue("")
			m.recomputeVisible(m.selectedPath())
			return m, m.ensureDetailCmd()
		}
		return m, nil
	case "/":
		m.searching = true
		m.searchInput.Focus()
		return m, textinput.Blink
	case "d":
		m.showDetail = !m.showDetail
		m.ensureCursorInView()
		return m, m.ensureDetailCmd()
	case "s":
		m.sortMode = (m.sortMode + 1) % 3
		m.recomputeVisible(m.selectedPath())
		m.setStatus("Sorted by "+m.sortMode.String(), false)
		return m, m.ensureDetailCmd()
	case "1":
		return m.setFilter(git.FilterAll)
	case "2":
		return m.setFilter(git.FilterAttention)
	case "3":
		return m.setFilter(git.FilterDirty)
	case "4":
		return m.setFilter(git.FilterUnpushed)
	case "5":
		return m.setFilter(git.FilterClean)
	case "tab":
		return m.setFilter((m.filter + 1) % 5)
	case "shift+tab":
		return m.setFilter((m.filter + 4) % 5)
	case "j", "down":
		return m.moveCursor(1)
	case "k", "up":
		return m.moveCursor(-1)
	case "g", "home":
		if len(m.visible) > 0 {
			m.cursor = 0
			m.ensureCursorInView()
			return m, m.ensureDetailCmd()
		}
		return m, nil
	case "G", "end":
		if len(m.visible) > 0 {
			m.cursor = len(m.visible) - 1
			m.ensureCursorInView()
			return m, m.ensureDetailCmd()
		}
		return m, nil
	case "pgdown":
		return m.moveCursor(m.listPageSize())
	case "pgup":
		return m.moveCursor(-m.listPageSize())
	case "r":
		if m.busy {
			return m, nil
		}
		m.busy = true
		m.busyText = "Refreshing repositories..."
		return m, tea.Batch(m.spinner.Tick, loadReposCmd(m.ctx, m.opts, false))
	case "F":
		if m.busy || len(m.allRepos) == 0 {
			return m, nil
		}
		m.busy = true
		m.busyText = fmt.Sprintf("Fetching %d repositories...", len(m.allRepos))
		return m, tea.Batch(m.spinner.Tick, fetchAllCmd(m.ctx, m.allRepos))
	case "f":
		if m.busy {
			return m, nil
		}
		sel, ok := m.selectedRepo()
		if !ok {
			return m, nil
		}
		m.busy = true
		m.busyText = fmt.Sprintf("Fetching %s...", sel.Name)
		return m, tea.Batch(m.spinner.Tick, fetchRepoCmd(m.ctx, sel.Path))
	case "p":
		if m.busy {
			return m, nil
		}
		sel, ok := m.selectedRepo()
		if !ok {
			return m, nil
		}
		if !sel.HasRemote {
			m.setStatus(fmt.Sprintf("%s has no remote configured", sel.Name), true)
			return m, nil
		}
		if sel.Detached {
			m.setStatus(fmt.Sprintf("%s is on detached HEAD; cannot push", sel.Name), true)
			return m, nil
		}
		m.pendingConfirm = &confirmAction{
			kind:   "push",
			status: sel,
			prompt: buildPushPrompt(sel),
		}
		return m, nil
	case "P":
		if m.busy {
			return m, nil
		}
		sel, ok := m.selectedRepo()
		if !ok {
			return m, nil
		}
		if !sel.HasRemote {
			m.setStatus(fmt.Sprintf("%s has no remote configured", sel.Name), true)
			return m, nil
		}
		if !sel.HasUpstream {
			m.setStatus(fmt.Sprintf("%s has no upstream branch configured", sel.Name), true)
			return m, nil
		}
		m.busy = true
		m.busyText = fmt.Sprintf("Pulling %s (--ff-only)...", sel.Name)
		return m, tea.Batch(m.spinner.Tick, pullRepoCmd(m.ctx, sel))
	case "enter":
		sel, ok := m.selectedRepo()
		if !ok {
			return m, nil
		}
		return m, openShellCmd(sel.Path)
	case "e":
		sel, ok := m.selectedRepo()
		if !ok {
			return m, nil
		}
		return m, openEditorCmd(sel.Path)
	case "o":
		sel, ok := m.selectedRepo()
		if !ok {
			return m, nil
		}
		if sel.WebURL == "" {
			m.setStatus(fmt.Sprintf("No browser-compatible remote URL for %s", sel.Name), true)
			return m, nil
		}
		return m, openBrowserCmd(sel.WebURL)
	}

	return m, nil
}

// View renders the complete TUI frame.
func (m Model) View() string {
	w := m.effectiveWidth()
	h := m.effectiveHeight()

	if m.showHelp {
		return m.renderHelpModal(w, h)
	}

	header := m.renderHeader(w)
	footer := m.renderFooter(w)
	headerH := lipgloss.Height(header)
	footerH := lipgloss.Height(footer)
	bodyH := h - headerH - footerH
	if bodyH < 6 {
		bodyH = 6
	}

	var body string
	switch {
	case m.showDetail && w >= splitWideMin:
		leftOuter := (w * 58) / 100
		rightOuter := w - leftOuter
		leftInnerW := maxInt(10, leftOuter-2)
		rightInnerW := maxInt(10, rightOuter-2)
		innerH := maxInt(3, bodyH-2)

		leftPane := m.styles.focusedPane.Width(leftInnerW).Height(innerH).Render(m.renderListPane(leftInnerW-2, innerH))
		rightPane := m.styles.pane.Width(rightInnerW).Height(innerH).Render(m.renderDetailPane(rightInnerW-2, innerH))
		body = lipgloss.JoinHorizontal(lipgloss.Top, leftPane, rightPane)

	case m.showDetail:
		topOuter := maxInt(6, (bodyH*55)/100)
		bottomOuter := maxInt(5, bodyH-topOuter)
		innerW := maxInt(10, w-2)
		topInnerH := maxInt(3, topOuter-2)
		bottomInnerH := maxInt(3, bottomOuter-2)

		topPane := m.styles.focusedPane.Width(innerW).Height(topInnerH).Render(m.renderListPane(innerW-2, topInnerH))
		bottomPane := m.styles.pane.Width(innerW).Height(bottomInnerH).Render(m.renderDetailPane(innerW-2, bottomInnerH))
		body = lipgloss.JoinVertical(lipgloss.Left, topPane, bottomPane)

	default:
		innerW := maxInt(10, w-2)
		innerH := maxInt(3, bodyH-2)
		body = m.styles.focusedPane.Width(innerW).Height(innerH).Render(m.renderListPane(innerW-2, innerH))
	}

	return lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
}

func (m Model) renderHeader(w int) string {
	ver := m.opts.Version
	if ver == "" {
		ver = "dev"
	}
	leftTitle := m.styles.title.Render("gitboard") + " " + m.styles.version.Render(ver)
	if m.busy {
		leftTitle += "  " + m.spinner.View()
	}

	sum := m.summary
	pills := []string{
		m.styles.bold.Render(fmt.Sprintf("%d total", sum.Total)),
		m.styleCount(sum.Dirty > 0, fmt.Sprintf("%d dirty", sum.Dirty), m.styles.red),
		m.styleCount(sum.Unpushed > 0, fmt.Sprintf("%d unpushed", sum.Unpushed), m.styles.yellow),
		m.styleCount(sum.Behind > 0, fmt.Sprintf("%d behind", sum.Behind), m.styles.cyan),
		m.styleCount(sum.Clean > 0, fmt.Sprintf("%d clean", sum.Clean), m.styles.green),
	}
	if sum.Errors > 0 {
		pills = append(pills, m.styles.red.Render(fmt.Sprintf("%d errors", sum.Errors)))
	}
	line1 := truncateANSIWidth(leftTitle+"   "+strings.Join(pills, m.styles.muted.Render(" • ")), w)

	tabs := []struct {
		num  string
		mode git.FilterMode
	}{
		{"1", git.FilterAll},
		{"2", git.FilterAttention},
		{"3", git.FilterDirty},
		{"4", git.FilterUnpushed},
		{"5", git.FilterClean},
	}

	renderedTabs := make([]string, 0, len(tabs))
	for _, tab := range tabs {
		label := fmt.Sprintf("[%s] %s", tab.num, tab.mode.String())
		if tab.mode == m.filter {
			renderedTabs = append(renderedTabs, m.styles.activeTab.Render(label))
		} else {
			renderedTabs = append(renderedTabs, m.styles.inactiveTab.Render(label))
		}
	}

	meta := m.styles.muted.Render("Sort: ") + m.styles.bold.Render(m.sortMode.String())
	if m.searching {
		meta += "   " + m.searchInput.View()
	} else if m.searchQuery != "" {
		meta += "   " + m.styles.accent.Render("Filter: "+m.searchQuery)
	}

	line2 := truncateANSIWidth(strings.Join(renderedTabs, " ")+"   "+meta, w)
	return line1 + "\n" + line2
}

func (m Model) renderListPane(contentW, contentH int) string {
	if contentW < 10 {
		contentW = 10
	}
	if m.loading {
		return m.spinner.View() + " " + m.busyText
	}
	if len(m.allRepos) == 0 {
		return m.styles.muted.Render("No Git repositories found.\nCheck ~/.config/gitboard/config.toml or pass paths as arguments.")
	}
	if len(m.visible) == 0 {
		return m.styles.muted.Render("No repositories match the current filter/search.")
	}

	// Column layout adapts to available width.
	showUpdated := contentW >= 66
	wStatus := 10
	wSync := 10
	wChanges := 10
	wUpdated := 0
	if showUpdated {
		wUpdated = 8
	}
	fixed := wStatus + wSync + wChanges + wUpdated + 8 // gaps
	if showUpdated {
		fixed += 2
	}
	rem := maxInt(16, contentW-fixed)
	wRepo := maxInt(10, (rem*55)/100)
	wBranch := maxInt(6, rem-wRepo)

	headerParts := []string{
		padRight("STATUS", wStatus),
		padRight("REPO", wRepo),
		padRight("BRANCH", wBranch),
		padRight("CHANGES", wChanges),
		padRight("SYNC", wSync),
	}
	if showUpdated {
		headerParts = append(headerParts, padRight("UPDATED", wUpdated))
	}
	lines := make([]string, 0, contentH)
	lines = append(lines, m.styles.tableHeader.Render(strings.Join(headerParts, "  ")))

	rowsAvail := maxInt(1, contentH-1)
	start := m.scrollOff
	if start >= len(m.visible) {
		start = 0
	}
	end := start + rowsAvail
	if end > len(m.visible) {
		end = len(m.visible)
	}

	now := time.Now()
	for idx := start; idx < end; idx++ {
		r := m.visible[idx]
		selected := idx == m.cursor

		statusLabel, statusStyle := m.repoBadge(r)
		branchLabel := r.Branch
		if r.Detached {
			branchLabel += "*"
		}
		changesLabel := formatChangesCompact(r)
		syncLabel := formatSyncCompact(r)
		updatedLabel := git.FormatRelativeTime(r.LastCommitTime, now)

		if selected {
			rowCols := []string{
				padRight(truncateText(statusLabel, wStatus), wStatus),
				padRight(truncateText(r.Name, wRepo), wRepo),
				padRight(truncateText(branchLabel, wBranch), wBranch),
				padRight(truncateText(changesLabel, wChanges), wChanges),
				padRight(truncateText(syncLabel, wSync), wSync),
			}
			if showUpdated {
				rowCols = append(rowCols, padRight(truncateText(updatedLabel, wUpdated), wUpdated))
			}
			line := padRight(truncateText(strings.Join(rowCols, "  "), contentW), contentW)
			lines = append(lines, m.styles.selectedRow.Render(line))
			continue
		}

		rowCols := []string{
			statusStyle.Render(padRight(truncateText(statusLabel, wStatus), wStatus)),
			m.styles.bold.Render(padRight(truncateText(r.Name, wRepo), wRepo)),
			m.styles.branch.Render(padRight(truncateText(branchLabel, wBranch), wBranch)),
			m.styleChangesCell(padRight(truncateText(changesLabel, wChanges), wChanges), r),
			m.styleSyncCell(padRight(truncateText(syncLabel, wSync), wSync), r),
		}
		if showUpdated {
			rowCols = append(rowCols, m.styles.muted.Render(padRight(truncateText(updatedLabel, wUpdated), wUpdated)))
		}
		lines = append(lines, strings.Join(rowCols, "  "))
	}

	return strings.Join(lines, "\n")
}

func (m Model) renderDetailPane(contentW, contentH int) string {
	if contentW < 12 {
		contentW = 12
	}
	sel, ok := m.selectedRepo()
	if !ok {
		return m.styles.muted.Render("Select a repository to inspect details.")
	}

	lines := make([]string, 0, contentH)
	appendLine := func(s string) {
		if len(lines) < contentH {
			lines = append(lines, truncateANSIWidth(s, contentW))
		}
	}

	appendLine(m.styles.sectionTitle.Render(sel.Name) + "  " + m.styles.muted.Render(config.ShortenHome(sel.Path)))

	branchInfo := m.styles.branch.Render(sel.Branch)
	if sel.Detached {
		branchInfo += " " + m.styles.yellow.Render("(detached)")
	}
	if sel.State != git.StateNormal {
		branchInfo += " " + m.styles.yellow.Render("["+string(sel.State)+"]")
	}
	if sel.Upstream != "" {
		branchInfo += m.styles.muted.Render(" -> ") + sel.Upstream
	} else if sel.HasRemote {
		branchInfo += m.styles.muted.Render(" (remote: " + sel.RemoteName + ", no upstream)")
	} else {
		branchInfo += m.styles.muted.Render(" (no remote)")
	}
	if sel.StashCount > 0 {
		branchInfo += m.styles.muted.Render(fmt.Sprintf(" • %d stash", sel.StashCount))
	}
	appendLine(branchInfo)

	if sel.Error != "" {
		appendLine(m.styles.red.Render("Error: " + sel.Error))
		return strings.Join(lines, "\n")
	}

	detail, hasDetail := m.details[sel.Path]
	if !hasDetail {
		appendLine("")
		appendLine(m.styles.muted.Render("Loading details..."))
		return strings.Join(lines, "\n")
	}
	if detail.Error != "" {
		appendLine("")
		appendLine(m.styles.red.Render("Detail error: " + detail.Error))
		return strings.Join(lines, "\n")
	}

	// Working tree section
	appendLine("")
	appendLine(m.styles.sectionTitle.Render(fmt.Sprintf("Working Tree (%d)", len(detail.Files))))
	if len(detail.Files) == 0 {
		appendLine(m.styles.green.Render("  ✓ Clean working tree"))
	} else {
		maxFiles := maxInt(2, (contentH-len(lines))/2)
		shown := 0
		for _, f := range detail.Files {
			if len(lines) >= contentH-1 || shown >= maxFiles {
				break
			}
			badge := m.styleFileBadge(f).Render(padRight(f.Code, 2))
			pathText := f.Path
			if f.OrigPath != "" {
				pathText = f.OrigPath + " -> " + f.Path
			}
			appendLine("  " + badge + " " + pathText)
			shown++
		}
		if remaining := len(detail.Files) - shown; remaining > 0 {
			appendLine(m.styles.muted.Render(fmt.Sprintf("  ... +%d more files", remaining)))
		}
	}

	// Unpushed commits section
	if len(detail.Unpushed) > 0 && len(lines) < contentH-2 {
		appendLine("")
		title := fmt.Sprintf("Unpushed Commits (%d)", len(detail.Unpushed))
		if !sel.HasUpstream && !sel.Detached {
			title = fmt.Sprintf("Local Commits (no upstream, %d)", len(detail.Unpushed))
		}
		appendLine(m.styles.sectionTitle.Render(title))
		for _, c := range detail.Unpushed {
			if len(lines) >= contentH-1 {
				break
			}
			appendLine(fmt.Sprintf("  %s %s", m.styles.yellow.Render(c.ShortHash), c.Subject))
		}
	}

	// Recent commits section
	if len(detail.Recent) > 0 && len(lines) < contentH-2 {
		appendLine("")
		appendLine(m.styles.sectionTitle.Render("Recent Commits"))
		for _, c := range detail.Recent {
			if len(lines) >= contentH {
				break
			}
			rel := git.FormatRelativeTime(c.Time, time.Now())
			appendLine(fmt.Sprintf("  %s %s %s",
				m.styles.muted.Render(c.ShortHash),
				c.Subject,
				m.styles.muted.Render("("+rel+")"),
			))
		}
	}

	return strings.Join(lines, "\n")
}

func (m Model) renderFooter(w int) string {
	var msg string
	switch {
	case m.pendingConfirm != nil:
		msg = m.styles.confirmBar.Render(m.pendingConfirm.prompt)
	case m.busy:
		msg = m.styles.accent.Render(m.spinner.View() + " " + m.busyText)
	case m.statusMsg != "":
		if m.statusIsErr {
			msg = m.styles.toastErr.Render("Error: " + m.statusMsg)
		} else {
			msg = m.styles.toastOK.Render(m.statusMsg)
		}
	default:
		msg = ""
	}

	legend := m.styles.footer.Render("j/k move • 1-5 filter • / search • s sort • r refresh • f/F fetch • p push • P pull • Enter shell • e editor • o web • ? help • q quit")
	if msg == "" {
		return truncateANSIWidth(legend, w)
	}
	return truncateANSIWidth(msg, w) + "\n" + truncateANSIWidth(legend, w)
}

func (m Model) renderHelpModal(w, h int) string {
	var b strings.Builder
	b.WriteString(m.styles.title.Render("gitboard Keybindings"))
	b.WriteString("\n\n")
	for _, sec := range helpSections {
		b.WriteString(m.styles.sectionTitle.Render(sec.Title))
		b.WriteString("\n")
		for _, item := range sec.Items {
			b.WriteString("  ")
			b.WriteString(m.styles.keyBadge.Render(padRight(item.Key, 20)))
			b.WriteString(" ")
			b.WriteString(item.Desc)
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	b.WriteString(m.styles.muted.Render("Press ?, Esc, or q to close help."))
	box := m.styles.helpModal.Render(strings.TrimSuffix(b.String(), "\n"))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, box)
}

func (m Model) setFilter(mode git.FilterMode) (Model, tea.Cmd) {
	m.filter = mode
	m.recomputeVisible(m.selectedPath())
	return m, m.ensureDetailCmd()
}

func (m Model) moveCursor(delta int) (Model, tea.Cmd) {
	if len(m.visible) == 0 {
		return m, nil
	}
	next := m.cursor + delta
	if next < 0 {
		next = 0
	}
	if next >= len(m.visible) {
		next = len(m.visible) - 1
	}
	if next == m.cursor {
		return m, nil
	}
	m.cursor = next
	m.ensureCursorInView()
	return m, m.ensureDetailCmd()
}

func (m *Model) recomputeVisible(preservePath string) {
	m.summary = git.Summarize(m.allRepos)
	filtered := git.FilterRepos(m.allRepos, m.filter)
	if q := strings.ToLower(strings.TrimSpace(m.searchQuery)); q != "" {
		matched := make([]git.RepoStatus, 0, len(filtered))
		for _, r := range filtered {
			if strings.Contains(strings.ToLower(r.Name), q) ||
				strings.Contains(strings.ToLower(r.Branch), q) ||
				strings.Contains(strings.ToLower(r.Path), q) {
				matched = append(matched, r)
			}
		}
		filtered = matched
	}
	git.SortRepos(filtered, m.sortMode)
	m.visible = filtered

	if len(m.visible) == 0 {
		m.cursor = 0
		m.scrollOff = 0
		return
	}
	if preservePath != "" {
		for i, r := range m.visible {
			if r.Path == preservePath {
				m.cursor = i
				m.ensureCursorInView()
				return
			}
		}
	}
	if m.cursor >= len(m.visible) {
		m.cursor = len(m.visible) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	m.ensureCursorInView()
}

func (m *Model) replaceRepoStatus(st git.RepoStatus) {
	for i, existing := range m.allRepos {
		if existing.Path == st.Path {
			m.allRepos[i] = st
			m.recomputeVisible(st.Path)
			return
		}
	}
	m.allRepos = append(m.allRepos, st)
	m.recomputeVisible(st.Path)
}

func (m *Model) ensureCursorInView() {
	rows := m.listPageSize()
	if rows <= 0 {
		rows = 1
	}
	if m.cursor < m.scrollOff {
		m.scrollOff = m.cursor
	}
	if m.cursor >= m.scrollOff+rows {
		m.scrollOff = m.cursor - rows + 1
	}
	if m.scrollOff < 0 {
		m.scrollOff = 0
	}
}

func (m Model) listPageSize() int {
	h := m.effectiveHeight()
	bodyH := h - 4 // conservative header+footer reservation
	if bodyH < 6 {
		bodyH = 6
	}
	paneInnerH := bodyH - 2
	if m.showDetail && m.effectiveWidth() < splitWideMin {
		topOuter := maxInt(6, (bodyH*55)/100)
		paneInnerH = maxInt(3, topOuter-2)
	}
	return maxInt(1, paneInnerH-1)
}

func (m Model) effectiveWidth() int {
	if m.width <= 0 {
		return defaultWidth
	}
	return m.width
}

func (m Model) effectiveHeight() int {
	if m.height <= 0 {
		return defaultHeight
	}
	return m.height
}

func (m Model) selectedRepo() (git.RepoStatus, bool) {
	if m.cursor < 0 || m.cursor >= len(m.visible) {
		return git.RepoStatus{}, false
	}
	return m.visible[m.cursor], true
}

func (m Model) selectedPath() string {
	if sel, ok := m.selectedRepo(); ok {
		return sel.Path
	}
	return ""
}

func (m *Model) setStatus(msg string, isErr bool) {
	m.statusMsg = msg
	m.statusIsErr = isErr
}

func (m Model) ensureDetailCmd() tea.Cmd {
	if !m.showDetail {
		return nil
	}
	sel, ok := m.selectedRepo()
	if !ok {
		return nil
	}
	if _, cached := m.details[sel.Path]; cached {
		return nil
	}
	return inspectDetailCmd(m.ctx, sel)
}

func (m Model) styleCount(active bool, s string, st lipgloss.Style) string {
	if active {
		return st.Render(s)
	}
	return m.styles.muted.Render(s)
}

func (m Model) repoBadge(r git.RepoStatus) (string, lipgloss.Style) {
	switch {
	case r.Error != "":
		return "ERROR", m.styles.red
	case r.Conflicts > 0:
		return "CONFLICT", m.styles.red
	case r.IsDirty() && r.IsUnpushed():
		return "DIRTY+PUSH", m.styles.red
	case r.IsDirty():
		return "DIRTY", m.styles.red
	case r.Ahead > 0 && r.Behind > 0:
		return "DIVERGED", m.styles.yellow
	case r.IsUnpushed():
		return "UNPUSHED", m.styles.yellow
	case r.IsBehind():
		return "BEHIND", m.styles.cyan
	case r.Detached:
		return "DETACHED", m.styles.yellow
	case r.State != git.StateNormal:
		return strings.ToUpper(string(r.State)), m.styles.yellow
	default:
		return "CLEAN", m.styles.green
	}
}

func (m Model) styleChangesCell(s string, r git.RepoStatus) string {
	if r.IsDirty() {
		return m.styles.red.Render(s)
	}
	return m.styles.muted.Render(s)
}

func (m Model) styleSyncCell(s string, r git.RepoStatus) string {
	switch {
	case r.IsUnpushed():
		return m.styles.yellow.Render(s)
	case r.IsBehind():
		return m.styles.cyan.Render(s)
	case r.HasRemote && r.HasUpstream:
		return m.styles.green.Render(s)
	default:
		return m.styles.muted.Render(s)
	}
}

func (m Model) styleFileBadge(f git.FileChange) lipgloss.Style {
	switch {
	case f.Conflict:
		return m.styles.red
	case f.Untracked:
		return m.styles.cyan
	case f.Staged && !f.Unstaged:
		return m.styles.green
	default:
		return m.styles.yellow
	}
}

func buildPushPrompt(sel git.RepoStatus) string {
	remote := sel.RemoteName
	if remote == "" {
		remote = "origin"
	}
	if !sel.HasUpstream {
		return fmt.Sprintf("Push new branch '%s' with -u %s? [y/N]", sel.Branch, remote)
	}
	if sel.Ahead > 0 {
		return fmt.Sprintf("Push '%s' to %s (%d commit(s))? [y/N]", sel.Branch, remote, sel.Ahead)
	}
	return fmt.Sprintf("Push '%s' to %s? [y/N]", sel.Branch, remote)
}

func loadReposCmd(ctx context.Context, opts Options, fetchFirst bool) tea.Cmd {
	return func() tea.Msg {
		paths, err := scanner.Discover(ctx, scanner.Options{
			Roots:    opts.Roots,
			Repos:    opts.Repos,
			MaxDepth: opts.MaxDepth,
			Ignore:   opts.Ignore,
		})
		if err != nil {
			return reposLoadedMsg{err: err}
		}

		note := ""
		if fetchFirst && len(paths) > 0 {
			results := git.FetchAll(ctx, paths, 6)
			failed := 0
			for _, res := range results {
				if res.Err != nil {
					failed++
				}
			}
			if failed > 0 {
				note = fmt.Sprintf("Loaded %d repos (fetch failed on %d)", len(paths), failed)
			} else {
				note = fmt.Sprintf("Fetched and loaded %d repositories", len(paths))
			}
		}

		statuses := git.InspectAll(ctx, paths, 0)
		return reposLoadedMsg{repos: statuses, statusNote: note}
	}
}

func inspectDetailCmd(ctx context.Context, status git.RepoStatus) tea.Cmd {
	return func() tea.Msg {
		return detailLoadedMsg{detail: git.InspectDetail(ctx, status, maxDetailCommits)}
	}
}

func refreshOneCmd(ctx context.Context, path string) tea.Cmd {
	return func() tea.Msg {
		return singleRefreshedMsg{status: git.InspectRepo(ctx, path)}
	}
}

func fetchRepoCmd(ctx context.Context, path string) tea.Cmd {
	return func() tea.Msg {
		res := git.Fetch(ctx, path)
		st := git.InspectRepo(ctx, path)
		return actionFinishedMsg{result: res, status: st}
	}
}

func fetchAllCmd(ctx context.Context, repos []git.RepoStatus) tea.Cmd {
	paths := make([]string, len(repos))
	for i, r := range repos {
		paths[i] = r.Path
	}
	return func() tea.Msg {
		results := git.FetchAll(ctx, paths, 6)
		failed := 0
		for _, res := range results {
			if res.Err != nil {
				failed++
			}
		}
		statuses := git.InspectAll(ctx, paths, 0)
		return fetchAllFinishedMsg{
			repos:   statuses,
			fetched: len(paths),
			failed:  failed,
		}
	}
}

func pushRepoCmd(ctx context.Context, status git.RepoStatus) tea.Cmd {
	return func() tea.Msg {
		res := git.Push(ctx, status)
		st := git.InspectRepo(ctx, status.Path)
		return actionFinishedMsg{result: res, status: st}
	}
}

func pullRepoCmd(ctx context.Context, status git.RepoStatus) tea.Cmd {
	return func() tea.Msg {
		res := git.PullFFOnly(ctx, status)
		st := git.InspectRepo(ctx, status.Path)
		return actionFinishedMsg{result: res, status: st}
	}
}

func openShellCmd(repoPath string) tea.Cmd {
	shell := strings.TrimSpace(os.Getenv("SHELL"))
	if shell == "" {
		shell = "/bin/sh"
	}
	cmd := exec.Command(shell)
	cmd.Dir = repoPath
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return execFinishedMsg{repoPath: repoPath, action: "shell", err: err}
	})
}

func openEditorCmd(repoPath string) tea.Cmd {
	parts := resolveEditorCommand()
	cmd := exec.Command(parts[0], append(parts[1:], ".")...)
	cmd.Dir = repoPath
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		return execFinishedMsg{repoPath: repoPath, action: parts[0], err: err}
	})
}

func resolveEditorCommand() []string {
	for _, envName := range []string{"VISUAL", "EDITOR"} {
		if val := strings.TrimSpace(os.Getenv(envName)); val != "" {
			if parts := strings.Fields(val); len(parts) > 0 {
				return parts
			}
		}
	}
	for _, bin := range []string{"nvim", "vim", "vi"} {
		if path, err := exec.LookPath(bin); err == nil {
			return []string{path}
		}
	}
	return []string{"vi"}
}

func openBrowserCmd(webURL string) tea.Cmd {
	return func() tea.Msg {
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			cmd = exec.Command("open", webURL)
		case "windows":
			cmd = exec.Command("cmd", "/c", "start", webURL)
		default:
			cmd = exec.Command("xdg-open", webURL)
		}
		err := cmd.Start()
		if err == nil {
			go func() { _ = cmd.Wait() }()
		}
		return browserOpenedMsg{url: webURL, err: err}
	}
}

func formatChangesCompact(r git.RepoStatus) string {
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
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, " ")
}

func formatSyncCompact(r git.RepoStatus) string {
	if r.Error != "" {
		return "-"
	}
	if !r.HasRemote {
		return "no remote"
	}
	if !r.HasUpstream {
		if r.HasCommits && !r.Detached {
			return "no upstr"
		}
		return "-"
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

func truncateANSIWidth(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= max {
		return s
	}
	// Strip or clip gently when plain width fits; lipgloss MaxWidth truncates cleanly across ANSI codes.
	return lipgloss.NewStyle().MaxWidth(max).Render(s)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
