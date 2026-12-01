package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/khoatadev/gitboard/internal/config"
	"github.com/khoatadev/gitboard/internal/git"
)

func runGitForTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func makeTempRepo(t *testing.T, dir string, dirty bool) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	runGitForTest(t, dir, "init", "-b", "main")
	runGitForTest(t, dir, "config", "user.name", "Tester")
	runGitForTest(t, dir, "config", "user.email", "tester@example.com")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# test\n"), 0o644); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGitForTest(t, dir, "add", "README.md")
	runGitForTest(t, dir, "commit", "-m", "init")
	if dirty {
		if err := os.WriteFile(filepath.Join(dir, "dirty.txt"), []byte("wip\n"), 0o644); err != nil {
			t.Fatalf("write dirty: %v", err)
		}
	}
}

func TestVersionAndHelp(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := Run(context.Background(), []string{"--version"}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "gitboard ") {
		t.Fatalf("unexpected --version output: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = Run(context.Background(), []string{"--help"}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "Usage:") {
		t.Fatalf("unexpected --help output: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
}

func TestInitAddRemoveSubcommands(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.toml")
	extraDir := filepath.Join(tmp, "extra-root")
	if err := os.MkdirAll(extraDir, 0o755); err != nil {
		t.Fatalf("mkdir extraDir: %v", err)
	}

	var out, errBuf bytes.Buffer
	if code := Run(context.Background(), []string{"init", "--config", cfgPath}, &out, &errBuf); code != 0 {
		t.Fatalf("init failed: code=%d err=%s", code, errBuf.String())
	}
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("expected config file to exist: %v", err)
	}

	out.Reset()
	errBuf.Reset()
	if code := Run(context.Background(), []string{"add", extraDir, "--config", cfgPath}, &out, &errBuf); code != 0 {
		t.Fatalf("add failed: code=%d err=%s", code, errBuf.String())
	}
	cfg, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if len(cfg.Roots) < 2 {
		t.Fatalf("expected extraDir in roots, got %v", cfg.Roots)
	}

	out.Reset()
	errBuf.Reset()
	if code := Run(context.Background(), []string{"remove", extraDir, "--config", cfgPath}, &out, &errBuf); code != 0 {
		t.Fatalf("remove failed: code=%d err=%s", code, errBuf.String())
	}
	cfg, _, err = config.Load(cfgPath)
	if err != nil {
		t.Fatalf("config.Load after remove: %v", err)
	}
	for _, r := range cfg.Roots {
		if r == extraDir {
			t.Fatalf("expected %s to be removed from roots %v", extraDir, cfg.Roots)
		}
	}
}

func TestOnceAndJSONModes(t *testing.T) {
	tmp := t.TempDir()
	workspace := filepath.Join(tmp, "ws")
	repoDirty := filepath.Join(workspace, "app-dirty")
	repoCleanRemote := filepath.Join(workspace, "app-synced")
	bare := filepath.Join(tmp, "synced.git")

	makeTempRepo(t, repoDirty, true)
	makeTempRepo(t, repoCleanRemote, false)
	if err := os.MkdirAll(bare, 0o755); err != nil {
		t.Fatalf("mkdir bare: %v", err)
	}
	runGitForTest(t, bare, "init", "--bare", "-b", "main")
	runGitForTest(t, repoCleanRemote, "remote", "add", "origin", bare)
	runGitForTest(t, repoCleanRemote, "push", "-u", "origin", "main")

	cfgPath := filepath.Join(tmp, "missing-config.toml")

	// --once --no-color
	var out, errBuf bytes.Buffer
	code := Run(context.Background(), []string{workspace, "--once", "--no-color", "--config", cfgPath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("--once failed: code=%d err=%s", code, errBuf.String())
	}
	text := out.String()
	if !strings.Contains(text, "2 repos") || !strings.Contains(text, "app-dirty") || !strings.Contains(text, "app-synced") {
		t.Fatalf("unexpected --once output:\n%s", text)
	}
	if strings.Contains(text, "\x1b[") {
		t.Fatalf("expected no ANSI codes with --no-color, got:\n%s", text)
	}

	// --json --dirty
	out.Reset()
	errBuf.Reset()
	code = Run(context.Background(), []string{"--json", "--dirty", "--config", cfgPath, workspace}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("--json --dirty failed: code=%d err=%s", code, errBuf.String())
	}
	var report jsonReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, out.String())
	}
	if report.Summary.Total != 2 || report.Summary.Dirty != 1 {
		t.Fatalf("unexpected summary: %+v", report.Summary)
	}
	if len(report.Repos) != 1 || report.Repos[0].Name != "app-dirty" {
		t.Fatalf("expected only app-dirty in filtered JSON repos, got %+v", report.Repos)
	}

	// Conflicting flags & invalid sort
	out.Reset()
	errBuf.Reset()
	if code := Run(context.Background(), []string{"--once", "--dirty", "--unpushed"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 on conflicting filters, got %d", code)
	}
	if code := Run(context.Background(), []string{"--once", "--sort", "bogus"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 on invalid sort, got %d", code)
	}
}

func TestRunWithLauncher(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.toml")
	var called bool
	var captured TUIOptions

	launcher := func(ctx context.Context, opts TUIOptions) error {
		called = true
		captured = opts
		return nil
	}

	var out, errBuf bytes.Buffer
	code := RunWithLauncher(context.Background(), []string{tmp, "--attention", "--sort", "name", "--fetch", "--config", cfgPath}, &out, &errBuf, launcher)
	if code != 0 || !called {
		t.Fatalf("expected launcher to be called cleanly: code=%d called=%v err=%s", code, called, errBuf.String())
	}
	if captured.Filter != git.FilterAttention || captured.Sort != git.SortName || !captured.Fetch {
		t.Fatalf("unexpected TUIOptions: %+v", captured)
	}
}

func TestFormatRelativeTime(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	if got := FormatRelativeTime(time.Time{}, now); got != "-" {
		t.Fatalf("zero time = %q, want -", got)
	}
	if got := FormatRelativeTime(now.Add(-20*time.Second), now); got != "just now" {
		t.Fatalf("20s = %q, want just now", got)
	}
	if got := FormatRelativeTime(now.Add(-5*time.Minute), now); got != "5m ago" {
		t.Fatalf("5m = %q, want 5m ago", got)
	}
	if got := FormatRelativeTime(now.Add(-3*time.Hour), now); got != "3h ago" {
		t.Fatalf("3h = %q, want 3h ago", got)
	}
	if got := FormatRelativeTime(now.Add(-4*24*time.Hour), now); got != "4d ago" {
		t.Fatalf("4d = %q, want 4d ago", got)
	}
}
