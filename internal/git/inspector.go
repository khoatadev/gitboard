package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const localCmdTimeout = 10 * time.Second

// InspectAll inspects all repository paths concurrently and returns their statuses in input order.
func InspectAll(ctx context.Context, paths []string, workers int) []RepoStatus {
	if len(paths) == 0 {
		return nil
	}
	if workers <= 0 {
		workers = runtime.NumCPU() * 2
		if workers < 4 {
			workers = 4
		}
		if workers > 16 {
			workers = 16
		}
	}
	if workers > len(paths) {
		workers = len(paths)
	}

	results := make([]RepoStatus, len(paths))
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
					results[idx] = RepoStatus{
						Name:  filepath.Base(paths[idx]),
						Path:  paths[idx],
						Error: ctx.Err().Error(),
					}
					continue
				}
				results[idx] = InspectRepo(ctx, paths[idx])
			}
		}()
	}
	wg.Wait()
	return results
}

// InspectRepo inspects a single Git repository at path and returns its RepoStatus.
func InspectRepo(ctx context.Context, path string) RepoStatus {
	status := RepoStatus{
		Name: filepath.Base(path),
		Path: path,
	}

	out, err := runGit(ctx, localCmdTimeout, path, "status", "--porcelain=v2", "--branch")
	if err != nil {
		status.Error = err.Error()
		return status
	}

	parsePorcelainStatus(out, &status)
	if status.Branch == "" {
		status.Branch = "HEAD"
	}

	if gitDir, commonDir, err := resolveGitDirs(path); err == nil {
		status.State = detectSpecialState(gitDir)
		status.StashCount = countStashes(gitDir, commonDir)
	}

	if status.HasCommits {
		if hash, ts, author, msg, err := readLastCommit(ctx, path); err == nil {
			status.LastCommitHash = hash
			status.LastCommitTime = ts
			status.LastCommitAuthor = author
			status.LastCommitMsg = msg
		}
	}

	if remoteName, remoteURL, ok := inspectPrimaryRemote(ctx, path, status.Upstream); ok {
		status.HasRemote = true
		status.RemoteName = remoteName
		status.RemoteURL = remoteURL
		status.WebURL = RemoteToWebURL(remoteURL)
	}

	return status
}

// InspectDetail collects file changes, unpushed commits, and recent commits for one repository.
func InspectDetail(ctx context.Context, status RepoStatus, maxCommits int) RepoDetail {
	if maxCommits <= 0 {
		maxCommits = 10
	}
	detail := RepoDetail{
		Path:      status.Path,
		FetchedAt: time.Now(),
	}

	out, err := runGit(ctx, localCmdTimeout, status.Path, "status", "--porcelain=v2")
	if err != nil {
		detail.Error = err.Error()
		return detail
	}
	detail.Files = parsePorcelainFiles(out)

	if status.HasCommits {
		if recent, err := readCommitLog(ctx, status.Path, maxCommits, ""); err == nil {
			detail.Recent = recent
		}

		if status.HasUpstream && status.Ahead > 0 {
			if unpushed, err := readCommitLog(ctx, status.Path, maxCommits, "@{u}..HEAD"); err == nil {
				detail.Unpushed = unpushed
			}
		} else if !status.HasUpstream && !status.Detached {
			if unpushed, err := readCommitLog(ctx, status.Path, maxCommits, ""); err == nil {
				detail.Unpushed = unpushed
			}
		}
	}

	return detail
}

func parsePorcelainStatus(out string, status *RepoStatus) {
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	for _, line := range lines {
		if line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "# branch.oid "):
			oid := strings.TrimPrefix(line, "# branch.oid ")
			status.HasCommits = oid != "(initial)"
		case strings.HasPrefix(line, "# branch.head "):
			head := strings.TrimPrefix(line, "# branch.head ")
			if head == "(detached)" {
				status.Detached = true
				status.Branch = "HEAD"
			} else {
				status.Branch = head
			}
		case strings.HasPrefix(line, "# branch.upstream "):
			status.HasUpstream = true
			status.Upstream = strings.TrimPrefix(line, "# branch.upstream ")
		case strings.HasPrefix(line, "# branch.ab "):
			ab := strings.Fields(strings.TrimPrefix(line, "# branch.ab "))
			for _, tok := range ab {
				if strings.HasPrefix(tok, "+") {
					if n, err := strconv.Atoi(tok[1:]); err == nil {
						status.Ahead = n
					}
				} else if strings.HasPrefix(tok, "-") {
					if n, err := strconv.Atoi(tok[1:]); err == nil {
						status.Behind = n
					}
				}
			}
		case strings.HasPrefix(line, "1 ") || strings.HasPrefix(line, "2 "):
			fields := strings.SplitN(line, " ", 3)
			if len(fields) >= 2 && len(fields[1]) >= 2 {
				xy := fields[1]
				if xy[0] != '.' {
					status.Staged++
				}
				if xy[1] != '.' {
					status.Modified++
				}
			}
		case strings.HasPrefix(line, "u "):
			status.Conflicts++
		case strings.HasPrefix(line, "? "):
			status.Untracked++
		}
	}
}

func parsePorcelainFiles(out string) []FileChange {
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	files := make([]FileChange, 0)
	for _, line := range lines {
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		switch {
		case strings.HasPrefix(line, "1 "):
			fields := strings.SplitN(line, " ", 9)
			if len(fields) < 9 || len(fields[1]) < 2 {
				continue
			}
			xy := fields[1]
			files = append(files, FileChange{
				Code:     formatXYCode(xy),
				Path:     fields[8],
				Staged:   xy[0] != '.',
				Unstaged: xy[1] != '.',
			})
		case strings.HasPrefix(line, "2 "):
			fields := strings.SplitN(line, " ", 10)
			if len(fields) < 10 || len(fields[1]) < 2 {
				continue
			}
			xy := fields[1]
			pathPart := fields[9]
			newPath, origPath, _ := strings.Cut(pathPart, "\t")
			files = append(files, FileChange{
				Code:     formatXYCode(xy),
				Path:     newPath,
				OrigPath: origPath,
				Staged:   xy[0] != '.',
				Unstaged: xy[1] != '.',
			})
		case strings.HasPrefix(line, "u "):
			fields := strings.SplitN(line, " ", 11)
			if len(fields) < 11 || len(fields[1]) < 2 {
				continue
			}
			files = append(files, FileChange{
				Code:     fields[1],
				Path:     fields[10],
				Conflict: true,
			})
		case strings.HasPrefix(line, "? "):
			files = append(files, FileChange{
				Code:      "??",
				Path:      line[2:],
				Untracked: true,
			})
		}
	}
	return files
}

func formatXYCode(xy string) string {
	return strings.ReplaceAll(xy, ".", " ")
}

func resolveGitDirs(repoPath string) (gitDir string, commonDir string, err error) {
	dotGit := filepath.Join(repoPath, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		return "", "", err
	}
	if info.IsDir() {
		return dotGit, dotGit, nil
	}

	raw, err := os.ReadFile(dotGit)
	if err != nil {
		return "", "", err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "gitdir:") {
			target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
			if !filepath.IsAbs(target) {
				target = filepath.Clean(filepath.Join(repoPath, target))
			}
			gitDir = target
			break
		}
	}
	if gitDir == "" {
		return "", "", errors.New("invalid .git file")
	}

	commonDir = gitDir
	if rawCommon, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		rel := strings.TrimSpace(string(rawCommon))
		if rel != "" {
			if filepath.IsAbs(rel) {
				commonDir = filepath.Clean(rel)
			} else {
				commonDir = filepath.Clean(filepath.Join(gitDir, rel))
			}
		}
	}
	return gitDir, commonDir, nil
}

func detectSpecialState(gitDir string) SpecialState {
	switch {
	case pathExists(filepath.Join(gitDir, "rebase-merge")) || pathExists(filepath.Join(gitDir, "rebase-apply")):
		return StateRebasing
	case pathExists(filepath.Join(gitDir, "MERGE_HEAD")):
		return StateMerging
	case pathExists(filepath.Join(gitDir, "CHERRY_PICK_HEAD")):
		return StateCherryPicking
	case pathExists(filepath.Join(gitDir, "REVERT_HEAD")):
		return StateReverting
	case pathExists(filepath.Join(gitDir, "BISECT_LOG")):
		return StateBisecting
	default:
		return StateNormal
	}
}

func countStashes(gitDir, commonDir string) int {
	candidates := []string{filepath.Join(gitDir, "logs", "refs", "stash")}
	if commonDir != "" && commonDir != gitDir {
		candidates = append(candidates, filepath.Join(commonDir, "logs", "refs", "stash"))
	}
	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		count := 0
		for _, line := range strings.Split(string(data), "\n") {
			if strings.TrimSpace(line) != "" {
				count++
			}
		}
		return count
	}
	return 0
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func readLastCommit(ctx context.Context, repoPath string) (hash string, ts time.Time, author string, msg string, err error) {
	out, err := runGit(ctx, localCmdTimeout, repoPath, "log", "-1", "--format=%h%x1f%ct%x1f%an%x1f%s")
	if err != nil {
		return "", time.Time{}, "", "", err
	}
	parts := strings.Split(strings.TrimSpace(out), "\x1f")
	if len(parts) < 4 {
		return "", time.Time{}, "", "", fmt.Errorf("unexpected git log format: %q", out)
	}
	sec, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return "", time.Time{}, "", "", err
	}
	return parts[0], time.Unix(sec, 0), parts[2], parts[3], nil
}

func readCommitLog(ctx context.Context, repoPath string, maxCommits int, revRange string) ([]CommitInfo, error) {
	args := []string{"log", fmt.Sprintf("-n%d", maxCommits), "--format=%H%x1f%h%x1f%ct%x1f%an%x1f%s"}
	if revRange != "" {
		args = append(args, revRange)
	}
	out, err := runGit(ctx, localCmdTimeout, repoPath, args...)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	commits := make([]CommitInfo, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\x1f")
		if len(parts) < 5 {
			continue
		}
		sec, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil {
			continue
		}
		commits = append(commits, CommitInfo{
			Hash:      parts[0],
			ShortHash: parts[1],
			Time:      time.Unix(sec, 0),
			Author:    parts[3],
			Subject:   parts[4],
		})
	}
	return commits, nil
}

func inspectPrimaryRemote(ctx context.Context, repoPath, upstream string) (string, string, bool) {
	out, err := runGit(ctx, localCmdTimeout, repoPath, "remote", "-v")
	if err != nil || strings.TrimSpace(out) == "" {
		return "", "", false
	}

	remotes := make(map[string]string)
	var order []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		tabIdx := strings.IndexByte(line, '\t')
		if tabIdx <= 0 {
			continue
		}
		name := line[:tabIdx]
		rest := strings.TrimSpace(line[tabIdx+1:])
		urlPart := rest
		if spIdx := strings.LastIndexByte(rest, ' '); spIdx > 0 {
			urlPart = rest[:spIdx]
		}
		if _, exists := remotes[name]; !exists {
			order = append(order, name)
			remotes[name] = urlPart
		} else if strings.HasSuffix(rest, "(push)") {
			remotes[name] = urlPart
		}
	}
	if len(order) == 0 {
		return "", "", false
	}

	if upstream != "" {
		// Match longest remote prefix in case a remote name contains '/'.
		bestRemote := ""
		for _, name := range order {
			if strings.HasPrefix(upstream, name+"/") && len(name) > len(bestRemote) {
				bestRemote = name
			}
		}
		if bestRemote != "" {
			return bestRemote, remotes[bestRemote], true
		}
	}

	if u, ok := remotes["origin"]; ok {
		return "origin", u, true
	}
	return order[0], remotes[order[0]], true
}

func runGit(parentCtx context.Context, timeout time.Duration, repoPath string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(parentCtx, timeout)
	defer cancel()

	fullArgs := make([]string, 0, len(args)+4)
	fullArgs = append(fullArgs, "-C", repoPath, "-c", "core.quotepath=false")
	fullArgs = append(fullArgs, args...)

	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	cmd.Env = nonInteractiveGitEnv()

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("git %s timed out", strings.Join(args, " "))
		}
		return "", errors.New(msg)
	}
	return stdout.String(), nil
}

func nonInteractiveGitEnv() []string {
	base := os.Environ()
	env := make([]string, 0, len(base)+4)
	for _, entry := range base {
		k, _, _ := strings.Cut(entry, "=")
		switch k {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
			"GIT_TERMINAL_PROMPT", "GCM_INTERACTIVE", "SSH_ASKPASS_REQUIRE":
			continue
		default:
			env = append(env, entry)
		}
	}
	env = append(env,
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=never",
		"SSH_ASKPASS_REQUIRE=never",
	)
	return env
}
