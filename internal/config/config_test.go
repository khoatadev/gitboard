package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDefaultConfig(t *testing.T) {
	cfg := Default()
	if cfg.MaxDepth != DefaultMaxDepth {
		t.Fatalf("expected MaxDepth %d, got %d", DefaultMaxDepth, cfg.MaxDepth)
	}
	if !reflect.DeepEqual(cfg.Ignore, DefaultIgnore) {
		t.Fatalf("expected DefaultIgnore %v, got %v", DefaultIgnore, cfg.Ignore)
	}
	if len(cfg.Roots) != 0 || len(cfg.Repos) != 0 {
		t.Fatalf("expected empty roots and repos, got roots=%v repos=%v", cfg.Roots, cfg.Repos)
	}
}

func TestDefaultConfigPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/tmp/custom-xdg")
	p, err := DefaultConfigPath()
	if err != nil {
		t.Fatalf("DefaultConfigPath failed: %v", err)
	}
	want := filepath.Join("/tmp/custom-xdg", "gitboard", "config.toml")
	if p != want {
		t.Fatalf("got %q, want %q", p, want)
	}
}

func TestExpandPathAndShortenHome(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}

	gotHome, err := ExpandPath("~")
	if err != nil {
		t.Fatalf("ExpandPath(~): %v", err)
	}
	if gotHome != filepath.Clean(home) {
		t.Fatalf("got %q, want %q", gotHome, home)
	}

	gotSub, err := ExpandPath("~/Projects/demo/../app")
	if err != nil {
		t.Fatalf("ExpandPath(~/...): %v", err)
	}
	wantSub := filepath.Join(home, "Projects", "app")
	if gotSub != wantSub {
		t.Fatalf("got %q, want %q", gotSub, wantSub)
	}

	if ShortenHome(home) != "~" {
		t.Fatalf("ShortenHome(home) = %q, want ~", ShortenHome(home))
	}
	if ShortenHome(wantSub) != "~/Projects/app" {
		t.Fatalf("ShortenHome(sub) = %q, want ~/Projects/app", ShortenHome(wantSub))
	}
	// Prefix trap: /home/user2 should not shorten when home is /home/user.
	sibling := home + "2/test"
	if ShortenHome(sibling) != sibling {
		t.Fatalf("ShortenHome(sibling) = %q, want %q", ShortenHome(sibling), sibling)
	}
}

func TestLoadMissingAndRoundTripSave(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "nested", "config.toml")

	cfg, exists, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load missing failed: %v", err)
	}
	if exists {
		t.Fatalf("expected exists=false for missing file")
	}
	if cfg.MaxDepth != DefaultMaxDepth {
		t.Fatalf("expected default MaxDepth, got %d", cfg.MaxDepth)
	}

	want := Config{
		Roots:    []string{"~/Projects", "/tmp/work"},
		Repos:    []string{"~/.dotfiles"},
		MaxDepth: 4,
		Ignore:   []string{"node_modules", "dist"},
	}
	if err := Save(cfgPath, want); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	got, exists, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load saved failed: %v", err)
	}
	if !exists {
		t.Fatalf("expected exists=true for saved file")
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round-trip mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
}

func TestLoadPartialFillsDefaults(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.toml")
	if err := os.WriteFile(cfgPath, []byte("roots = [\"/tmp/code\"]\n"), 0o644); err != nil {
		t.Fatalf("write partial config: %v", err)
	}

	got, exists, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load partial failed: %v", err)
	}
	if !exists {
		t.Fatalf("expected exists=true")
	}
	if got.MaxDepth != DefaultMaxDepth {
		t.Fatalf("expected default MaxDepth %d, got %d", DefaultMaxDepth, got.MaxDepth)
	}
	if !reflect.DeepEqual(got.Ignore, DefaultIgnore) {
		t.Fatalf("expected default Ignore, got %v", got.Ignore)
	}
	if !reflect.DeepEqual(got.Roots, []string{"/tmp/code"}) {
		t.Fatalf("unexpected roots: %v", got.Roots)
	}
}

func TestInit(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "gitboard", "config.toml")

	cfg, err := Init(cfgPath, false)
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if len(cfg.Roots) != 1 {
		t.Fatalf("expected 1 default root, got %v", cfg.Roots)
	}

	if _, err := Init(cfgPath, false); err == nil {
		t.Fatalf("expected second Init without force to fail")
	}

	if _, err := Init(cfgPath, true); err != nil {
		t.Fatalf("Init with force failed: %v", err)
	}
}

func TestAddAndRemovePath(t *testing.T) {
	tmp := t.TempDir()
	rootDir := filepath.Join(tmp, "workspace")
	repoDir := filepath.Join(tmp, "solo-repo")
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}

	cfg := Default()

	kind, resolved, added, err := cfg.AddPath(rootDir)
	if err != nil || kind != "root" || resolved != rootDir || !added {
		t.Fatalf("AddPath root unexpected: kind=%s resolved=%s added=%v err=%v", kind, resolved, added, err)
	}

	// Duplicate root should not be added again.
	kind, _, added, err = cfg.AddPath(rootDir)
	if err != nil || kind != "root" || added {
		t.Fatalf("duplicate AddPath root unexpected: kind=%s added=%v err=%v", kind, added, err)
	}

	// Repo detection.
	kind, resolved, added, err = cfg.AddPath(repoDir)
	if err != nil || kind != "repo" || resolved != repoDir || !added {
		t.Fatalf("AddPath repo unexpected: kind=%s resolved=%s added=%v err=%v", kind, resolved, added, err)
	}

	removed, err := cfg.RemovePath(repoDir)
	if err != nil || !removed {
		t.Fatalf("RemovePath repo failed: removed=%v err=%v", removed, err)
	}
	if len(cfg.Repos) != 0 {
		t.Fatalf("expected empty Repos after remove, got %v", cfg.Repos)
	}

	removedAgain, err := cfg.RemovePath(repoDir)
	if err != nil || removedAgain {
		t.Fatalf("expected removedAgain=false, got removed=%v err=%v", removedAgain, err)
	}
}

func TestResolveRootsAndRepos(t *testing.T) {
	tmp := t.TempDir()
	cliRoot := filepath.Join(tmp, "cli-root")
	cliRepo := filepath.Join(tmp, "cli-repo")
	if err := os.MkdirAll(cliRoot, 0o755); err != nil {
		t.Fatalf("mkdir cliRoot: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(cliRepo, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir cliRepo: %v", err)
	}

	cfg := Config{
		Roots: []string{"/configured/root"},
		Repos: []string{"/configured/repo"},
	}

	// CLI paths take precedence over config.
	roots, repos, err := ResolveRootsAndRepos(cfg, []string{cliRoot, cliRepo})
	if err != nil {
		t.Fatalf("ResolveRootsAndRepos CLI failed: %v", err)
	}
	if !reflect.DeepEqual(roots, []string{cliRoot}) {
		t.Fatalf("roots = %v, want [%s]", roots, cliRoot)
	}
	if !reflect.DeepEqual(repos, []string{cliRepo}) {
		t.Fatalf("repos = %v, want [%s]", repos, cliRepo)
	}

	// Config used when no CLI paths supplied.
	roots, repos, err = ResolveRootsAndRepos(cfg, nil)
	if err != nil {
		t.Fatalf("ResolveRootsAndRepos config failed: %v", err)
	}
	if !reflect.DeepEqual(roots, []string{"/configured/root"}) || !reflect.DeepEqual(repos, []string{"/configured/repo"}) {
		t.Fatalf("unexpected config resolution: roots=%v repos=%v", roots, repos)
	}
}
