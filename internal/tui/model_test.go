package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/khoatadev/gitboard/internal/git"
)

func sampleRepos() []git.RepoStatus {
	now := time.Now()
	return []git.RepoStatus{
		{
			Name:           "api-dirty",
			Path:           "/tmp/api-dirty",
			Branch:         "main",
			RemoteName:     "origin",
			HasRemote:      true,
			HasUpstream:    true,
			Upstream:       "origin/main",
			HasCommits:     true,
			Modified:       2,
			LastCommitHash: "abc1234",
			LastCommitTime: now.Add(-2 * time.Hour),
			LastCommitMsg:  "fix handler",
		},
		{
			Name:           "cli-ahead",
			Path:           "/tmp/cli-ahead",
			Branch:         "feat/ui",
			RemoteName:     "origin",
			HasRemote:      true,
			HasUpstream:    true,
			Upstream:       "origin/feat/ui",
			HasCommits:     true,
			Ahead:          2,
			LastCommitHash: "def5678",
			LastCommitTime: now.Add(-30 * time.Minute),
			LastCommitMsg:  "add table view",
		},
		{
			Name:           "local-only",
			Path:           "/tmp/local-only",
			Branch:         "main",
			HasRemote:      false,
			HasCommits:     true,
			LastCommitHash: "1112223",
			LastCommitTime: now.Add(-5 * time.Hour),
			LastCommitMsg:  "initial local",
		},
		{
			Name:           "synced-clean",
			Path:           "/tmp/synced-clean",
			Branch:         "main",
			RemoteName:     "origin",
			HasRemote:      true,
			HasUpstream:    true,
			Upstream:       "origin/main",
			HasCommits:     true,
			WebURL:         "https://github.com/khoatadev/synced-clean",
			LastCommitHash: "999aaaa",
			LastCommitTime: now.Add(-24 * time.Hour),
			LastCommitMsg:  "docs update",
		},
	}
}

func sendKey(m Model, s string) (Model, tea.Cmd) {
	var msg tea.KeyMsg
	switch s {
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		msg = tea.KeyMsg{Type: tea.KeyTab}
	case "shift+tab":
		msg = tea.KeyMsg{Type: tea.KeyShiftTab}
	case "up":
		msg = tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		msg = tea.KeyMsg{Type: tea.KeyDown}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

func loadedModel(t *testing.T) Model {
	t.Helper()
	m := newModel(context.Background(), Options{Version: "test"})
	next, _ := m.Update(reposLoadedMsg{repos: sampleRepos()})
	return next.(Model)
}

func TestModelNavigationFiltersSearchSortAndHelp(t *testing.T) {
	m := loadedModel(t)
	if len(m.visible) != 4 {
		t.Fatalf("expected 4 visible repos, got %d", len(m.visible))
	}

	// Cursor navigation: j, G, g
	m, _ = sendKey(m, "j")
	if m.cursor != 1 {
		t.Fatalf("expected cursor 1 after j, got %d", m.cursor)
	}
	m, _ = sendKey(m, "G")
	if m.cursor != 3 {
		t.Fatalf("expected cursor 3 after G, got %d", m.cursor)
	}
	m, _ = sendKey(m, "g")
	if m.cursor != 0 {
		t.Fatalf("expected cursor 0 after g, got %d", m.cursor)
	}

	// Filters: 3=Dirty, 4=Unpushed, 5=Clean, 1=All, Tab
	m, _ = sendKey(m, "3")
	if m.filter != git.FilterDirty || len(m.visible) != 1 || m.visible[0].Name != "api-dirty" {
		t.Fatalf("FilterDirty unexpected: filter=%v visible=%+v", m.filter, m.visible)
	}
	m, _ = sendKey(m, "5")
	if m.filter != git.FilterClean || len(m.visible) != 1 || m.visible[0].Name != "synced-clean" {
		t.Fatalf("FilterClean unexpected: filter=%v visible=%+v", m.filter, m.visible)
	}
	m, _ = sendKey(m, "1")
	if m.filter != git.FilterAll || len(m.visible) != 4 {
		t.Fatalf("FilterAll unexpected: filter=%v visible=%d", m.filter, len(m.visible))
	}
	m, _ = sendKey(m, "tab")
	if m.filter != git.FilterAttention {
		t.Fatalf("expected FilterAttention after Tab, got %v", m.filter)
	}
	m, _ = sendKey(m, "1")

	// Search mode: /, type "cli", enter, esc clears
	m, _ = sendKey(m, "/")
	if !m.searching {
		t.Fatalf("expected searching=true after /")
	}
	for _, ch := range []string{"c", "l", "i"} {
		m, _ = sendKey(m, ch)
	}
	if len(m.visible) != 1 || m.visible[0].Name != "cli-ahead" {
		t.Fatalf("search 'cli' unexpected visible: %+v", m.visible)
	}
	m, _ = sendKey(m, "enter")
	if m.searching || len(m.visible) != 1 {
		t.Fatalf("expected locked search filter after Enter")
	}
	m, _ = sendKey(m, "esc")
	if len(m.visible) != 4 {
		t.Fatalf("expected Esc to clear search query, got %d visible", len(m.visible))
	}

	// Sort cycling: s -> Recent -> Name
	m, _ = sendKey(m, "s")
	if m.sortMode != git.SortRecent {
		t.Fatalf("expected SortRecent, got %v", m.sortMode)
	}
	m, _ = sendKey(m, "s")
	if m.sortMode != git.SortName || m.visible[0].Name != "api-dirty" {
		t.Fatalf("expected SortName with api-dirty first, got %v / %+v", m.sortMode, m.visible)
	}

	// Detail toggle & Help modal
	m, _ = sendKey(m, "d")
	if m.showDetail {
		t.Fatalf("expected showDetail=false after d")
	}
	m, _ = sendKey(m, "?")
	if !m.showHelp {
		t.Fatalf("expected showHelp=true after ?")
	}
	if !strings.Contains(m.View(), "gitboard Keybindings") {
		t.Fatalf("expected help modal text in View()")
	}
	m, _ = sendKey(m, "esc")
	if m.showHelp {
		t.Fatalf("expected showHelp=false after Esc")
	}
}

func TestPushConfirmationFlow(t *testing.T) {
	m := loadedModel(t)

	// Move to cli-ahead (index 1 under SortAttention).
	m, _ = sendKey(m, "j")
	if sel, ok := m.selectedRepo(); !ok || sel.Name != "cli-ahead" {
		t.Fatalf("expected cli-ahead selected, got %+v", sel)
	}

	// Press p -> opens confirm prompt; n cancels without running cmd.
	m, cmd := sendKey(m, "p")
	if m.pendingConfirm == nil || cmd != nil {
		t.Fatalf("expected pendingConfirm without immediate cmd, got confirm=%v cmd=%v", m.pendingConfirm, cmd)
	}
	m, cmd = sendKey(m, "n")
	if m.pendingConfirm != nil || cmd != nil || m.busy {
		t.Fatalf("expected cancel on 'n'")
	}

	// Press p then y -> triggers busy push cmd.
	m, _ = sendKey(m, "p")
	m, cmd = sendKey(m, "y")
	if m.pendingConfirm != nil || !m.busy || cmd == nil {
		t.Fatalf("expected push execution on 'y': confirm=%v busy=%v cmd=%v", m.pendingConfirm, m.busy, cmd)
	}

	// No remote repo shows error toast instead of confirm prompt.
	m2 := loadedModel(t)
	m2, _ = sendKey(m2, "j")
	m2, _ = sendKey(m2, "j") // local-only
	m2, _ = sendKey(m2, "p")
	if m2.pendingConfirm != nil || !m2.statusIsErr {
		t.Fatalf("expected error status for repo with no remote, got confirm=%v err=%v msg=%q", m2.pendingConfirm, m2.statusIsErr, m2.statusMsg)
	}
}

func TestViewDimensionsAndEmptyState(t *testing.T) {
	m := loadedModel(t)
	m, _ = sendKey(m, "j")
	mNext, _ := m.Update(detailLoadedMsg{
		detail: git.RepoDetail{
			Path: "/tmp/cli-ahead",
			Files: []git.FileChange{
				{Code: " M", Path: "main.go", Unstaged: true},
			},
			Unpushed: []git.CommitInfo{
				{ShortHash: "def5678", Subject: "add table view", Time: time.Now()},
			},
			Recent: []git.CommitInfo{
				{ShortHash: "def5678", Subject: "add table view", Time: time.Now()},
			},
		},
	})
	m = mNext.(Model)

	for _, dims := range [][2]int{{140, 40}, {100, 30}, {75, 24}, {50, 18}} {
		sized, _ := m.Update(tea.WindowSizeMsg{Width: dims[0], Height: dims[1]})
		out := sized.(Model).View()
		if !strings.Contains(out, "gitboard") || !strings.Contains(out, "cli-ahead") {
			t.Fatalf("View(%dx%d) missing expected content:\n%s", dims[0], dims[1], out)
		}
	}

	empty := newModel(context.Background(), Options{})
	emptyNext, _ := empty.Update(reposLoadedMsg{repos: nil})
	out := emptyNext.(Model).View()
	if !strings.Contains(out, "No Git repositories found") {
		t.Fatalf("expected empty state message, got:\n%s", out)
	}
}
