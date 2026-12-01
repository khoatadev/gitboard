package scanner

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func makeRepoDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
}

func makeWorktreeRepo(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: ../.git/worktrees/wt\n"), 0o644); err != nil {
		t.Fatalf("write .git file %s: %v", dir, err)
	}
}

func TestDiscoverDepthIgnoreNestedAndWorktree(t *testing.T) {
	root := t.TempDir()

	// Depth 1 normal repo (should find, and NOT recurse into nested sub-repo).
	alpha := filepath.Join(root, "alpha")
	makeRepoDir(t, alpha)
	makeRepoDir(t, filepath.Join(alpha, "nested-submodule"))

	// Depth 2 repo (should find).
	beta := filepath.Join(root, "group", "beta")
	makeRepoDir(t, beta)

	// Depth 3 worktree repo with .git file (should find when MaxDepth=3).
	gamma := filepath.Join(root, "group", "sub", "gamma")
	makeWorktreeRepo(t, gamma)

	// Depth 4 repo (beyond MaxDepth=3, should be excluded).
	tooDeep := filepath.Join(root, "group", "sub", "deep", "delta")
	makeRepoDir(t, tooDeep)

	// Ignored directory containing a repo (should be excluded).
	ignored := filepath.Join(root, "node_modules", "ignored-pkg")
	makeRepoDir(t, ignored)

	// Hidden directory containing a repo (should be excluded during walk).
	hidden := filepath.Join(root, ".hidden", "secret-repo")
	makeRepoDir(t, hidden)

	// Pinned hidden repo outside root (should be included via Repos).
	pinnedParent := t.TempDir()
	pinnedDotfiles := filepath.Join(pinnedParent, ".dotfiles")
	makeRepoDir(t, pinnedDotfiles)

	got, err := Discover(context.Background(), Options{
		Roots:    []string{root, root}, // duplicate root should deduplicate
		Repos:    []string{pinnedDotfiles, alpha},
		MaxDepth: 3,
		Ignore:   []string{"node_modules", "vendor"},
	})
	if err != nil {
		t.Fatalf("Discover failed: %v", err)
	}

	want := []string{
		canonicalPath(pinnedDotfiles),
		canonicalPath(alpha),
		canonicalPath(beta),
		canonicalPath(gamma),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Discover mismatch:\ngot:  %v\nwant: %v", got, want)
	}
}

func TestDiscoverDeduplicatesSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test requires privileges on Windows")
	}

	base := t.TempDir()
	realRepo := filepath.Join(base, "real-repo")
	makeRepoDir(t, realRepo)

	symlinkRepo := filepath.Join(base, "link-repo")
	if err := os.Symlink(realRepo, symlinkRepo); err != nil {
		t.Fatalf("symlink failed: %v", err)
	}

	got, err := Discover(context.Background(), Options{
		Roots: []string{base},
		Repos: []string{symlinkRepo},
	})
	if err != nil {
		t.Fatalf("Discover failed: %v", err)
	}

	want := []string{canonicalPath(realRepo)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected deduplicated symlink result %v, got %v", want, got)
	}
}

func TestDiscoverPermissionErrorAndCancel(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}

	root := t.TempDir()
	okRepo := filepath.Join(root, "ok-repo")
	makeRepoDir(t, okRepo)

	locked := filepath.Join(root, "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatalf("mkdir locked: %v", err)
	}
	makeRepoDir(t, filepath.Join(locked, "inside"))
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatalf("chmod locked: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	got, err := Discover(context.Background(), Options{Roots: []string{root}})
	if err != nil {
		t.Fatalf("Discover should ignore permission error, got: %v", err)
	}
	want := []string{canonicalPath(okRepo)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Discover(ctx, Options{Roots: []string{root}}); err == nil {
		t.Fatalf("expected error on canceled context")
	}
}
