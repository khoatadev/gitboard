// Package git inspects local Git repositories and executes safe remote operations.
package git

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// SpecialState represents an in-progress multi-step Git operation.
type SpecialState string

const (
	StateNormal        SpecialState = ""
	StateMerging       SpecialState = "merging"
	StateRebasing      SpecialState = "rebasing"
	StateCherryPicking SpecialState = "cherry-picking"
	StateReverting     SpecialState = "reverting"
	StateBisecting     SpecialState = "bisecting"
)

// RepoStatus summarizes the Git state of a single local repository.
type RepoStatus struct {
	Name             string       `json:"name"`
	Path             string       `json:"path"`
	Branch           string       `json:"branch"`
	Upstream         string       `json:"upstream,omitempty"`
	RemoteName       string       `json:"remote_name,omitempty"`
	RemoteURL        string       `json:"remote_url,omitempty"`
	WebURL           string       `json:"web_url,omitempty"`
	HasCommits       bool         `json:"has_commits"`
	Detached         bool         `json:"detached"`
	HasRemote        bool         `json:"has_remote"`
	HasUpstream      bool         `json:"has_upstream"`
	Staged           int          `json:"staged"`
	Modified         int          `json:"modified"`
	Untracked        int          `json:"untracked"`
	Conflicts        int          `json:"conflicts"`
	StashCount       int          `json:"stash_count"`
	Ahead            int          `json:"ahead"`
	Behind           int          `json:"behind"`
	State            SpecialState `json:"state,omitempty"`
	LastCommitHash   string       `json:"last_commit_hash,omitempty"`
	LastCommitTime   time.Time    `json:"last_commit_time,omitzero"`
	LastCommitAuthor string       `json:"last_commit_author,omitempty"`
	LastCommitMsg    string       `json:"last_commit_msg,omitempty"`
	Error            string       `json:"error,omitempty"`
}

// IsDirty reports whether the working tree or index has uncommitted changes.
func (r RepoStatus) IsDirty() bool {
	return r.Staged > 0 || r.Modified > 0 || r.Untracked > 0 || r.Conflicts > 0
}

// IsUnpushed reports whether the repository has local commits not pushed to an upstream branch.
func (r RepoStatus) IsUnpushed() bool {
	if r.Ahead > 0 {
		return true
	}
	return r.HasCommits && !r.Detached && (!r.HasUpstream || !r.HasRemote)
}

// IsBehind reports whether the local branch is behind its tracked upstream.
func (r RepoStatus) IsBehind() bool {
	return r.Behind > 0
}

// HasSpecialState reports whether the repository is detached, conflicted, or mid-operation.
func (r RepoStatus) HasSpecialState() bool {
	return r.Detached || r.State != StateNormal || r.Conflicts > 0
}

// NeedsAttention reports whether the repository is dirty, unpushed, behind, or in a special/error state.
func (r RepoStatus) NeedsAttention() bool {
	return r.Error != "" || r.IsDirty() || r.IsUnpushed() || r.IsBehind() || r.HasSpecialState()
}

// IsClean reports whether the repository requires no attention.
func (r RepoStatus) IsClean() bool {
	return !r.NeedsAttention()
}

// ChangedCount returns the total number of changed, untracked, and conflicted paths.
func (r RepoStatus) ChangedCount() int {
	return r.Staged + r.Modified + r.Untracked + r.Conflicts
}

// FileChange represents an uncommitted entry from git status.
type FileChange struct {
	Code      string `json:"code"`
	Path      string `json:"path"`
	OrigPath  string `json:"orig_path,omitempty"`
	Staged    bool   `json:"staged"`
	Unstaged  bool   `json:"unstaged"`
	Untracked bool   `json:"untracked"`
	Conflict  bool   `json:"conflict"`
}

// CommitInfo describes a Git commit for detail views.
type CommitInfo struct {
	Hash      string    `json:"hash"`
	ShortHash string    `json:"short_hash"`
	Time      time.Time `json:"time"`
	Author    string    `json:"author"`
	Subject   string    `json:"subject"`
}

// RepoDetail contains detailed file changes and commit lists for one repository.
type RepoDetail struct {
	Path      string       `json:"path"`
	Files     []FileChange `json:"files"`
	Unpushed  []CommitInfo `json:"unpushed"`
	Recent    []CommitInfo `json:"recent"`
	FetchedAt time.Time    `json:"fetched_at"`
	Error     string       `json:"error,omitempty"`
}

// Summary aggregates repository counts across status categories.
type Summary struct {
	Total     int `json:"total"`
	Attention int `json:"attention"`
	Dirty     int `json:"dirty"`
	Unpushed  int `json:"unpushed"`
	Behind    int `json:"behind"`
	Clean     int `json:"clean"`
	Errors    int `json:"errors"`
}

// Summarize computes aggregate repository counts for repos.
func Summarize(repos []RepoStatus) Summary {
	s := Summary{Total: len(repos)}
	for _, r := range repos {
		if r.Error != "" {
			s.Errors++
		}
		if r.NeedsAttention() {
			s.Attention++
		} else {
			s.Clean++
		}
		if r.IsDirty() {
			s.Dirty++
		}
		if r.IsUnpushed() {
			s.Unpushed++
		}
		if r.IsBehind() {
			s.Behind++
		}
	}
	return s
}

// FilterMode selects which repositories are visible.
type FilterMode int

const (
	FilterAll FilterMode = iota
	FilterAttention
	FilterDirty
	FilterUnpushed
	FilterClean
)

// String returns the human-readable label for a FilterMode.
func (f FilterMode) String() string {
	switch f {
	case FilterAll:
		return "All"
	case FilterAttention:
		return "Attention"
	case FilterDirty:
		return "Dirty"
	case FilterUnpushed:
		return "Unpushed"
	case FilterClean:
		return "Clean"
	default:
		return "All"
	}
}

// FilterRepos returns the subset of repos matching mode.
func FilterRepos(repos []RepoStatus, mode FilterMode) []RepoStatus {
	if mode == FilterAll {
		out := make([]RepoStatus, len(repos))
		copy(out, repos)
		return out
	}
	out := make([]RepoStatus, 0, len(repos))
	for _, r := range repos {
		switch mode {
		case FilterAttention:
			if r.NeedsAttention() {
				out = append(out, r)
			}
		case FilterDirty:
			if r.IsDirty() {
				out = append(out, r)
			}
		case FilterUnpushed:
			if r.IsUnpushed() {
				out = append(out, r)
			}
		case FilterClean:
			if r.IsClean() {
				out = append(out, r)
			}
		}
	}
	return out
}

// SortMode controls repository ordering.
type SortMode int

const (
	SortAttention SortMode = iota
	SortRecent
	SortName
)

// String returns the human-readable label for a SortMode.
func (s SortMode) String() string {
	switch s {
	case SortAttention:
		return "Attention"
	case SortRecent:
		return "Recent"
	case SortName:
		return "Name"
	default:
		return "Attention"
	}
}

// ParseSortMode parses a sort mode string ("attention", "recent", or "name").
func ParseSortMode(raw string) (SortMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "attention":
		return SortAttention, nil
	case "recent":
		return SortRecent, nil
	case "name":
		return SortName, nil
	default:
		return SortAttention, fmt.Errorf("invalid sort mode %q (expected attention, recent, or name)", raw)
	}
}

// SortRepos sorts repos in place according to mode.
func SortRepos(repos []RepoStatus, mode SortMode) {
	sort.SliceStable(repos, func(i, j int) bool {
		a, b := repos[i], repos[j]
		switch mode {
		case SortRecent:
			return compareRecentThenName(a, b)
		case SortName:
			return compareName(a, b)
		default:
			ra, rb := attentionRank(a), attentionRank(b)
			if ra != rb {
				return ra < rb
			}
			return compareRecentThenName(a, b)
		}
	})
}

func attentionRank(r RepoStatus) int {
	switch {
	case r.Error != "" || r.Conflicts > 0:
		return 0
	case r.IsDirty():
		return 1
	case r.IsUnpushed():
		return 2
	case r.IsBehind():
		return 3
	case r.HasSpecialState():
		return 4
	default:
		return 5
	}
}

func compareRecentThenName(a, b RepoStatus) bool {
	ta, tb := a.LastCommitTime, b.LastCommitTime
	if !ta.Equal(tb) {
		if ta.IsZero() {
			return false
		}
		if tb.IsZero() {
			return true
		}
		return ta.After(tb)
	}
	return compareName(a, b)
}

func compareName(a, b RepoStatus) bool {
	na, nb := strings.ToLower(a.Name), strings.ToLower(b.Name)
	if na != nb {
		return na < nb
	}
	return a.Path < b.Path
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
