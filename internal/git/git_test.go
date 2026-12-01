package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func runTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = nonInteractiveGitEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func initTestRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	runTestGit(t, dir, "init", "-b", "main")
	runTestGit(t, dir, "config", "user.name", "Test User")
	runTestGit(t, dir, "config", "user.email", "test@example.com")
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir parent %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestInspectEmptyAndDirtyRepoWithSpaces(t *testing.T) {
	ctx := context.Background()
	repo := filepath.Join(t.TempDir(), "empty-repo")
	initTestRepo(t, repo)

	st := InspectRepo(ctx, repo)
	if st.Error != "" {
		t.Fatalf("unexpected error: %s", st.Error)
	}
	if st.HasCommits {
		t.Fatalf("expected HasCommits=false for empty repo")
	}
	if st.Branch != "main" {
		t.Fatalf("expected branch main, got %q", st.Branch)
	}
	if !st.IsClean() {
		t.Fatalf("expected empty repo to be clean, got %+v", st)
	}

	// Create commit, then create staged, modified, and untracked files (including spaces).
	writeTestFile(t, filepath.Join(repo, "README.md"), "hello\n")
	runTestGit(t, repo, "add", "README.md")
	runTestGit(t, repo, "commit", "-m", "initial commit")

	writeTestFile(t, filepath.Join(repo, "staged file.txt"), "staged\n")
	runTestGit(t, repo, "add", "staged file.txt")
	writeTestFile(t, filepath.Join(repo, "README.md"), "modified\n")
	writeTestFile(t, filepath.Join(repo, "untracked note.md"), "new\n")

	st = InspectRepo(ctx, repo)
	if !st.HasCommits || st.LastCommitMsg != "initial commit" || st.LastCommitAuthor != "Test User" {
		t.Fatalf("unexpected commit info: %+v", st)
	}
	if st.Staged != 1 || st.Modified != 1 || st.Untracked != 1 {
		t.Fatalf("expected staged=1 modified=1 untracked=1, got %+v", st)
	}
	if !st.IsDirty() || !st.IsUnpushed() || !st.NeedsAttention() {
		t.Fatalf("expected dirty + unpushed (no remote) + needs attention")
	}

	detail := InspectDetail(ctx, st, 5)
	if detail.Error != "" {
		t.Fatalf("InspectDetail error: %s", detail.Error)
	}
	if len(detail.Files) != 3 {
		t.Fatalf("expected 3 changed files, got %d: %+v", len(detail.Files), detail.Files)
	}
	paths := map[string]bool{}
	for _, f := range detail.Files {
		paths[f.Path] = true
	}
	for _, want := range []string{"staged file.txt", "README.md", "untracked note.md"} {
		if !paths[want] {
			t.Fatalf("missing expected file %q in %+v", want, detail.Files)
		}
	}
	if len(detail.Unpushed) != 1 || len(detail.Recent) != 1 {
		t.Fatalf("expected 1 unpushed and 1 recent commit, got unpushed=%d recent=%d", len(detail.Unpushed), len(detail.Recent))
	}
}

func TestInspectRemoteAheadBehindFetchPushPullAndStash(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()

	bare := filepath.Join(tmp, "remote.git")
	if err := os.MkdirAll(bare, 0o755); err != nil {
		t.Fatalf("mkdir bare: %v", err)
	}
	runTestGit(t, bare, "init", "--bare", "-b", "main")

	localA := filepath.Join(tmp, "repo-a")
	initTestRepo(t, localA)
	runTestGit(t, localA, "remote", "add", "origin", bare)
	writeTestFile(t, filepath.Join(localA, "a.txt"), "v1\n")
	runTestGit(t, localA, "add", "a.txt")
	runTestGit(t, localA, "commit", "-m", "c1")

	// Before setting upstream, Push should run `git push -u origin HEAD`.
	st := InspectRepo(ctx, localA)
	if !st.HasRemote || st.HasUpstream || !st.IsUnpushed() {
		t.Fatalf("expected remote without upstream, got %+v", st)
	}
	res := Push(ctx, st)
	if res.Err != nil {
		t.Fatalf("initial Push -u failed: %v (%s)", res.Err, res.Output)
	}

	st = InspectRepo(ctx, localA)
	if !st.HasUpstream || st.Ahead != 0 || st.Behind != 0 || !st.IsClean() {
		t.Fatalf("expected clean synced repo after push, got %+v", st)
	}

	// Create local unpushed commit + stash.
	writeTestFile(t, filepath.Join(localA, "a.txt"), "v2\n")
	runTestGit(t, localA, "add", "a.txt")
	runTestGit(t, localA, "commit", "-m", "local ahead commit")

	writeTestFile(t, filepath.Join(localA, "a.txt"), "wip\n")
	runTestGit(t, localA, "stash", "push", "-m", "wip")

	st = InspectRepo(ctx, localA)
	if st.Ahead != 1 || st.StashCount != 1 || !st.IsUnpushed() || st.IsDirty() {
		t.Fatalf("expected ahead=1 stash=1 clean tree, got %+v", st)
	}
	detail := InspectDetail(ctx, st, 10)
	if len(detail.Unpushed) != 1 || detail.Unpushed[0].Subject != "local ahead commit" {
		t.Fatalf("unexpected unpushed detail: %+v", detail.Unpushed)
	}

	// Push ahead commit.
	if res := Push(ctx, st); res.Err != nil {
		t.Fatalf("Push failed: %v", res.Err)
	}

	// Clone a second repo and push a commit to bare remote so localA becomes behind.
	localB := filepath.Join(tmp, "repo-b")
	runTestGit(t, tmp, "clone", bare, localB)
	runTestGit(t, localB, "config", "user.name", "Peer")
	runTestGit(t, localB, "config", "user.email", "peer@example.com")
	writeTestFile(t, filepath.Join(localB, "b.txt"), "remote change\n")
	runTestGit(t, localB, "add", "b.txt")
	runTestGit(t, localB, "commit", "-m", "remote commit")
	runTestGit(t, localB, "push")

	// Fetch in localA and confirm Behind == 1.
	if res := Fetch(ctx, localA); res.Err != nil {
		t.Fatalf("Fetch failed: %v", res.Err)
	}
	st = InspectRepo(ctx, localA)
	if st.Behind != 1 || !st.IsBehind() {
		t.Fatalf("expected behind=1 after fetch, got %+v", st)
	}

	// Pull --ff-only should succeed and sync localA.
	if res := PullFFOnly(ctx, st); res.Err != nil {
		t.Fatalf("PullFFOnly failed: %v", res.Err)
	}
	st = InspectRepo(ctx, localA)
	if st.Behind != 0 || st.Ahead != 0 || !st.IsClean() {
		t.Fatalf("expected clean after pull, got %+v", st)
	}

	// Diverge localA and localB -> PullFFOnly must fail cleanly without merging.
	writeTestFile(t, filepath.Join(localA, "divA.txt"), "A\n")
	runTestGit(t, localA, "add", "divA.txt")
	runTestGit(t, localA, "commit", "-m", "diverge A")

	writeTestFile(t, filepath.Join(localB, "divB.txt"), "B\n")
	runTestGit(t, localB, "add", "divB.txt")
	runTestGit(t, localB, "commit", "-m", "diverge B")
	runTestGit(t, localB, "push")

	if res := Fetch(ctx, localA); res.Err != nil {
		t.Fatalf("Fetch diverged failed: %v", res.Err)
	}
	st = InspectRepo(ctx, localA)
	if st.Ahead != 1 || st.Behind != 1 {
		t.Fatalf("expected ahead=1 behind=1, got %+v", st)
	}
	if res := PullFFOnly(ctx, st); res.Err == nil {
		t.Fatalf("expected PullFFOnly to fail on diverged branch")
	}
}

func TestInspectDetachedHeadAndInspectAll(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	r1 := filepath.Join(tmp, "r1")
	r2 := filepath.Join(tmp, "r2")
	initTestRepo(t, r1)
	initTestRepo(t, r2)

	writeTestFile(t, filepath.Join(r1, "f.txt"), "1\n")
	runTestGit(t, r1, "add", "f.txt")
	runTestGit(t, r1, "commit", "-m", "c1")
	runTestGit(t, r1, "checkout", "--detach", "HEAD")

	statuses := InspectAll(ctx, []string{r1, r2}, 2)
	if len(statuses) != 2 {
		t.Fatalf("expected 2 statuses, got %d", len(statuses))
	}
	if !statuses[0].Detached || !statuses[0].HasSpecialState() || statuses[0].Branch != "HEAD" {
		t.Fatalf("expected detached HEAD for r1, got %+v", statuses[0])
	}
	if statuses[1].Name != "r2" || statuses[1].HasCommits {
		t.Fatalf("unexpected r2 status: %+v", statuses[1])
	}
}

func TestRemoteToWebURL(t *testing.T) {
	cases := []struct {
		remote string
		want   string
	}{
		{"git@github.com:khoatadev/gitboard.git", "https://github.com/khoatadev/gitboard"},
		{"git@gitlab.com:group/sub/repo.git", "https://gitlab.com/group/sub/repo"},
		{"ssh://git@github.com/khoatadev/gitboard.git", "https://github.com/khoatadev/gitboard"},
		{"ssh://git@github.com:2222/khoatadev/gitboard.git", "https://github.com/khoatadev/gitboard"},
		{"https://github.com/khoatadev/gitboard.git", "https://github.com/khoatadev/gitboard"},
		{"https://token@github.com/khoatadev/gitboard/", "https://github.com/khoatadev/gitboard"},
		{"http://git.internal:8080/team/app.git", "http://git.internal:8080/team/app"},
		{"/tmp/bare-repo.git", ""},
		{"file:///tmp/bare-repo.git", ""},
		{"../relative.git", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := RemoteToWebURL(tc.remote); got != tc.want {
			t.Errorf("RemoteToWebURL(%q) = %q, want %q", tc.remote, got, tc.want)
		}
	}
}

func TestFilterSortAndSummarize(t *testing.T) {
	repos := []RepoStatus{
		{Name: "clean-z", Path: "/z"},
		{Name: "dirty-b", Path: "/b", Modified: 2},
		{Name: "unpushed-a", Path: "/a", HasCommits: true, HasRemote: true, HasUpstream: true, Ahead: 1},
		{Name: "error-e", Path: "/e", Error: "broken"},
		{Name: "behind-c", Path: "/c", Behind: 3},
	}

	sum := Summarize(repos)
	wantSum := Summary{Total: 5, Attention: 4, Dirty: 1, Unpushed: 1, Behind: 1, Clean: 1, Errors: 1}
	if sum != wantSum {
		t.Fatalf("Summarize = %+v, want %+v", sum, wantSum)
	}

	if got := len(FilterRepos(repos, FilterDirty)); got != 1 {
		t.Fatalf("FilterDirty count = %d, want 1", got)
	}
	if got := len(FilterRepos(repos, FilterUnpushed)); got != 1 {
		t.Fatalf("FilterUnpushed count = %d, want 1", got)
	}
	if got := len(FilterRepos(repos, FilterClean)); got != 1 {
		t.Fatalf("FilterClean count = %d, want 1", got)
	}
	if got := len(FilterRepos(repos, FilterAttention)); got != 4 {
		t.Fatalf("FilterAttention count = %d, want 4", got)
	}

	SortRepos(repos, SortAttention)
	gotOrder := []string{repos[0].Name, repos[1].Name, repos[2].Name, repos[3].Name, repos[4].Name}
	wantOrder := []string{"error-e", "dirty-b", "unpushed-a", "behind-c", "clean-z"}
	if !reflect.DeepEqual(gotOrder, wantOrder) {
		t.Fatalf("SortAttention order = %v, want %v", gotOrder, wantOrder)
	}

	SortRepos(repos, SortName)
	if repos[0].Name != "behind-c" || repos[4].Name != "unpushed-a" {
		t.Fatalf("SortName unexpected: %v", repos)
	}
}
