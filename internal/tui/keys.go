package tui

type helpItem struct {
	Key  string
	Desc string
}

var helpSections = []struct {
	Title string
	Items []helpItem
}{
	{
		Title: "Navigation",
		Items: []helpItem{
			{Key: "j / ↓, k / ↑", Desc: "Move cursor down / up"},
			{Key: "g / Home, G / End", Desc: "Jump to top / bottom"},
			{Key: "PgUp / PgDn", Desc: "Scroll page up / down"},
		},
	},
	{
		Title: "Filters & Layout",
		Items: []helpItem{
			{Key: "1..5", Desc: "Filter: All / Attention / Dirty / Unpushed / Clean"},
			{Key: "Tab / Shift+Tab", Desc: "Cycle filter tabs"},
			{Key: "/", Desc: "Search by repo name, branch, or path"},
			{Key: "s", Desc: "Cycle sort: Attention / Recent / Name"},
			{Key: "d", Desc: "Toggle detail side panel"},
		},
	},
	{
		Title: "Git & Workspace Actions",
		Items: []helpItem{
			{Key: "r", Desc: "Refresh all repositories (local)"},
			{Key: "f / F", Desc: "Fetch selected repo / Fetch all repos"},
			{Key: "p", Desc: "Push selected repo (with confirmation)"},
			{Key: "P", Desc: "Pull selected repo (git pull --ff-only)"},
			{Key: "Enter", Desc: "Open shell ($SHELL) in repository directory"},
			{Key: "e", Desc: "Open repository in $EDITOR / nvim"},
			{Key: "o", Desc: "Open remote repository URL in browser"},
			{Key: "? / q", Desc: "Toggle help / Quit"},
		},
	},
}
