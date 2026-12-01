package git

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"
)

const remoteCmdTimeout = 25 * time.Second

// ActionResult captures the outcome of a Git operation such as fetch, push, or pull.
type ActionResult struct {
	RepoPath string
	Action   string
	Output   string
	Err      error
	Duration time.Duration
}

// Fetch runs `git fetch --all --prune` non-interactively in the repository at path.
func Fetch(ctx context.Context, path string) ActionResult {
	start := time.Now()
	out, err := runGit(ctx, remoteCmdTimeout, path, "fetch", "--all", "--prune")
	return ActionResult{
		RepoPath: path,
		Action:   "fetch",
		Output:   strings.TrimSpace(out),
		Err:      err,
		Duration: time.Since(start),
	}
}

// FetchAll runs Fetch concurrently across paths using a bounded worker pool.
func FetchAll(ctx context.Context, paths []string, workers int) []ActionResult {
	if len(paths) == 0 {
		return nil
	}
	if workers <= 0 {
		workers = 6
	}
	if workers > len(paths) {
		workers = len(paths)
	}

	results := make([]ActionResult, len(paths))
	jobs := make(chan int, len(paths))
	for i := range paths {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				if ctx.Err() != nil {
					results[idx] = ActionResult{
						RepoPath: paths[idx],
						Action:   "fetch",
						Err:      ctx.Err(),
					}
					continue
				}
				results[idx] = Fetch(ctx, paths[idx])
			}
		}()
	}
	wg.Wait()
	return results
}

// Push pushes the current branch to its upstream or sets upstream when missing.
func Push(ctx context.Context, status RepoStatus) ActionResult {
	start := time.Now()
	if !status.HasRemote {
		return ActionResult{
			RepoPath: status.Path,
			Action:   "push",
			Err:      errors.New("no remote configured"),
		}
	}
	if status.Detached {
		return ActionResult{
			RepoPath: status.Path,
			Action:   "push",
			Err:      errors.New("cannot push detached HEAD"),
		}
	}

	var args []string
	if !status.HasUpstream {
		remote := status.RemoteName
		if remote == "" {
			remote = "origin"
		}
		args = []string{"push", "-u", remote, "HEAD"}
	} else {
		args = []string{"push"}
	}

	out, err := runGit(ctx, remoteCmdTimeout, status.Path, args...)
	return ActionResult{
		RepoPath: status.Path,
		Action:   "push",
		Output:   strings.TrimSpace(out),
		Err:      err,
		Duration: time.Since(start),
	}
}

// PullFFOnly fast-forwards the current branch from its tracked upstream.
func PullFFOnly(ctx context.Context, status RepoStatus) ActionResult {
	start := time.Now()
	if !status.HasRemote {
		return ActionResult{
			RepoPath: status.Path,
			Action:   "pull",
			Err:      errors.New("no remote configured"),
		}
	}
	if !status.HasUpstream {
		return ActionResult{
			RepoPath: status.Path,
			Action:   "pull",
			Err:      errors.New("no upstream tracking branch configured"),
		}
	}

	out, err := runGit(ctx, remoteCmdTimeout, status.Path, "pull", "--ff-only")
	return ActionResult{
		RepoPath: status.Path,
		Action:   "pull",
		Output:   strings.TrimSpace(out),
		Err:      err,
		Duration: time.Since(start),
	}
}

// RemoteToWebURL converts common Git SSH/HTTPS remote URLs into a clean browser HTTPS/HTTP URL.
// It returns an empty string for local filesystem paths or unparseable URLs.
func RemoteToWebURL(remote string) string {
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return ""
	}

	// Ignore local filesystem paths and file:// URLs.
	if strings.HasPrefix(remote, "/") || strings.HasPrefix(remote, "./") ||
		strings.HasPrefix(remote, "../") || strings.HasPrefix(remote, "file://") {
		return ""
	}

	// SCP-like SSH syntax: [user@]host:owner/repo(.git)
	if !strings.Contains(remote, "://") {
		colonIdx := strings.IndexByte(remote, ':')
		if colonIdx <= 0 {
			return ""
		}
		hostPart := remote[:colonIdx]
		pathPart := remote[colonIdx+1:]
		if strings.ContainsAny(hostPart, `/\`) {
			return ""
		}
		if atIdx := strings.LastIndexByte(hostPart, '@'); atIdx >= 0 {
			hostPart = hostPart[atIdx+1:]
		}
		if hostPart == "" || pathPart == "" {
			return ""
		}
		pathPart = strings.TrimPrefix(pathPart, "/")
		pathPart = strings.TrimSuffix(pathPart, ".git")
		pathPart = strings.TrimSuffix(pathPart, "/")
		if pathPart == "" {
			return ""
		}
		return "https://" + hostPart + "/" + pathPart
	}

	parsed, err := url.Parse(remote)
	if err != nil || parsed.Hostname() == "" {
		return ""
	}

	origScheme := strings.ToLower(parsed.Scheme)
	scheme := origScheme
	switch origScheme {
	case "http", "https":
	case "ssh", "git":
		scheme = "https"
	default:
		return ""
	}

	host := parsed.Hostname()
	if (origScheme == "http" || origScheme == "https") && parsed.Port() != "" {
		host = host + ":" + parsed.Port()
	}

	cleanPath := strings.TrimSuffix(parsed.Path, "/")
	cleanPath = strings.TrimSuffix(cleanPath, ".git")
	if cleanPath == "" || cleanPath == "/" {
		return ""
	}
	return scheme + "://" + host + cleanPath
}
