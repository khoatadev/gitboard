// Package scanner concurrently discovers local Git repositories under configured root directories.
package scanner

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

const defaultMaxDepth = 3

// Options configures repository discovery behavior.
type Options struct {
	Roots    []string
	Repos    []string
	MaxDepth int
	Ignore   []string
}

// Discover finds unique Git repository paths across Roots (up to MaxDepth) and pinned Repos.
func Discover(ctx context.Context, opts Options) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	maxDepth := opts.MaxDepth
	if maxDepth <= 0 {
		maxDepth = defaultMaxDepth
	}

	ignoreSet := make(map[string]struct{}, len(opts.Ignore))
	for _, name := range opts.Ignore {
		trimmed := strings.TrimSpace(name)
		if trimmed != "" {
			ignoreSet[trimmed] = struct{}{}
		}
	}

	var (
		mu   sync.Mutex
		seen = make(map[string]struct{})
		out  []string
	)

	addRepo := func(path string) {
		canon := canonicalPath(path)
		mu.Lock()
		defer mu.Unlock()
		if _, ok := seen[canon]; ok {
			return
		}
		seen[canon] = struct{}{}
		out = append(out, canon)
	}

	var wg sync.WaitGroup
	// Concurrently inspect pinned repositories.
	for _, repo := range opts.Repos {
		repo := repo
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ctx.Err() != nil {
				return
			}
			if hasGitMarker(repo) {
				addRepo(repo)
			}
		}()
	}

	// Concurrently walk each root directory.
	for _, root := range opts.Roots {
		root := root
		wg.Add(1)
		go func() {
			defer wg.Done()
			walkRoot(ctx, root, 0, maxDepth, ignoreSet, addRepo)
		}()
	}

	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	sort.Slice(out, func(i, j int) bool {
		bi := strings.ToLower(filepath.Base(out[i]))
		bj := strings.ToLower(filepath.Base(out[j]))
		if bi != bj {
			return bi < bj
		}
		return out[i] < out[j]
	})

	return out, nil
}

func walkRoot(ctx context.Context, dir string, depth, maxDepth int, ignoreSet map[string]struct{}, addRepo func(string)) {
	if ctx.Err() != nil {
		return
	}

	if hasGitMarker(dir) {
		addRepo(dir)
		// Do not recurse inside an already discovered Git repository.
		return
	}

	if depth >= maxDepth {
		return
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		// Gracefully skip unreadable or missing directories.
		return
	}

	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if _, ignored := ignoreSet[name]; ignored {
			continue
		}
		walkRoot(ctx, filepath.Join(dir, name), depth+1, maxDepth, ignoreSet, addRepo)
	}
}

// hasGitMarker reports whether dir contains a .git directory or .git file (worktrees/submodules).
func hasGitMarker(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	_, err = os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

func canonicalPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(resolved)
}
