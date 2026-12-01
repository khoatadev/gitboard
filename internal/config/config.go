// Package config loads, stores, and resolves gitboard TOML configuration.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// DefaultMaxDepth is the default recursion depth when scanning root directories.
const DefaultMaxDepth = 3

// DefaultIgnore lists directory names skipped during repository discovery.
var DefaultIgnore = []string{
	"node_modules",
	".git",
	".cache",
	"vendor",
	"target",
	"dist",
	"build",
	".venv",
	"venv",
	"__pycache__",
	".idea",
	".vscode",
}

// Config represents the persisted gitboard configuration.
type Config struct {
	Roots    []string `toml:"roots"`
	Repos    []string `toml:"repos"`
	MaxDepth int      `toml:"max_depth"`
	Ignore   []string `toml:"ignore"`
}

// Default returns a Config populated with sensible defaults.
func Default() Config {
	ignore := make([]string, len(DefaultIgnore))
	copy(ignore, DefaultIgnore)
	return Config{
		Roots:    []string{},
		Repos:    []string{},
		MaxDepth: DefaultMaxDepth,
		Ignore:   ignore,
	}
}

// DefaultConfigPath returns the standard XDG configuration file path for gitboard.
func DefaultConfigPath() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		expanded, err := ExpandPath(xdg)
		if err != nil {
			return "", err
		}
		return filepath.Join(expanded, "gitboard", "config.toml"), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".config", "gitboard", "config.toml"), nil
}

// ExpandPath expands a leading "~" to the current user's home directory and returns an absolute path.
func ExpandPath(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("empty path")
	}

	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		if p == "~" {
			p = home
		} else {
			p = filepath.Join(home, p[2:])
		}
	}

	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("resolve absolute path for %q: %w", p, err)
	}
	return filepath.Clean(abs), nil
}

// ShortenHome replaces the user's home directory prefix with "~" for display and portable config storage.
func ShortenHome(p string) string {
	clean := filepath.Clean(p)
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return clean
	}
	home = filepath.Clean(home)
	if clean == home {
		return "~"
	}
	prefix := home + string(filepath.Separator)
	if strings.HasPrefix(clean, prefix) {
		return "~" + string(filepath.Separator) + strings.TrimPrefix(clean, prefix)
	}
	return clean
}

// Load reads a TOML config file from path. If the file does not exist, it returns (Default(), false, nil).
func Load(path string) (Config, bool, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, false, nil
		}
		return Config{}, false, fmt.Errorf("read config %s: %w", path, err)
	}

	var loaded Config
	if _, err := toml.Decode(string(data), &loaded); err != nil {
		return Config{}, true, fmt.Errorf("parse config %s: %w", path, err)
	}

	if loaded.MaxDepth > 0 {
		cfg.MaxDepth = loaded.MaxDepth
	}
	if len(loaded.Ignore) > 0 {
		cfg.Ignore = loaded.Ignore
	}
	if loaded.Roots != nil {
		cfg.Roots = loaded.Roots
	}
	if loaded.Repos != nil {
		cfg.Repos = loaded.Repos
	}
	return cfg, true, nil
}

// Save writes cfg to path in TOML format, creating parent directories if needed.
func Save(path string, cfg Config) error {
	if cfg.MaxDepth <= 0 {
		cfg.MaxDepth = DefaultMaxDepth
	}
	if cfg.Ignore == nil {
		cfg.Ignore = append([]string(nil), DefaultIgnore...)
	}
	if cfg.Roots == nil {
		cfg.Roots = []string{}
	}
	if cfg.Repos == nil {
		cfg.Repos = []string{}
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create config directory %s: %w", dir, err)
	}

	var buf bytes.Buffer
	buf.WriteString("# gitboard configuration\n")
	buf.WriteString("# roots: parent directories to scan recursively for git repositories\n")
	buf.WriteString("# repos: individual repositories outside root directories\n\n")

	enc := toml.NewEncoder(&buf)
	if err := enc.Encode(cfg); err != nil {
		return fmt.Errorf("encode config: %w", err)
	}

	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write config %s: %w", path, err)
	}
	return nil
}

// Init creates a starter configuration file at path. It detects ~/Projects if present, falling back to cwd.
func Init(path string, force bool) (Config, error) {
	if !force {
		if _, err := os.Stat(path); err == nil {
			return Config{}, fmt.Errorf("config already exists at %s (use --force to overwrite)", path)
		} else if !os.IsNotExist(err) {
			return Config{}, fmt.Errorf("check config %s: %w", path, err)
		}
	}

	cfg := Default()
	defaultRoot, err := detectDefaultRoot()
	if err != nil {
		return Config{}, err
	}
	cfg.Roots = []string{ShortenHome(defaultRoot)}

	if err := Save(path, cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// ResolveRootsAndRepos determines which scan roots and pinned repos to inspect.
// Explicit CLI paths override configured roots/repos; if neither is set, ~/Projects or cwd is used.
func ResolveRootsAndRepos(cfg Config, cliPaths []string) (roots []string, repos []string, err error) {
	if len(cliPaths) > 0 {
		for _, raw := range cliPaths {
			resolved, err := ExpandPath(raw)
			if err != nil {
				return nil, nil, err
			}
			info, err := os.Stat(resolved)
			if err != nil {
				return nil, nil, fmt.Errorf("stat path %s: %w", resolved, err)
			}
			if !info.IsDir() {
				return nil, nil, fmt.Errorf("%s is not a directory", resolved)
			}
			if isGitRepoDir(resolved) {
				repos = appendUnique(repos, resolved)
			} else {
				roots = appendUnique(roots, resolved)
			}
		}
		return roots, repos, nil
	}

	if len(cfg.Roots) > 0 || len(cfg.Repos) > 0 {
		for _, r := range cfg.Roots {
			resolved, err := ExpandPath(r)
			if err != nil {
				return nil, nil, err
			}
			roots = appendUnique(roots, resolved)
		}
		for _, r := range cfg.Repos {
			resolved, err := ExpandPath(r)
			if err != nil {
				return nil, nil, err
			}
			repos = appendUnique(repos, resolved)
		}
		return roots, repos, nil
	}

	fallback, err := detectDefaultRoot()
	if err != nil {
		return nil, nil, err
	}
	return []string{fallback}, nil, nil
}

// AddPath classifies rawPath as either a pinned git repository or a scan root and adds it to cfg.
func (c *Config) AddPath(rawPath string) (kind string, resolved string, added bool, err error) {
	resolved, err = ExpandPath(rawPath)
	if err != nil {
		return "", "", false, err
	}

	info, err := os.Stat(resolved)
	if err != nil {
		return "", "", false, fmt.Errorf("stat path %s: %w", resolved, err)
	}
	if !info.IsDir() {
		return "", "", false, fmt.Errorf("%s is not a directory", resolved)
	}

	portable := ShortenHome(resolved)
	if isGitRepoDir(resolved) {
		kind = "repo"
		if containsExpanded(c.Repos, resolved) {
			return kind, resolved, false, nil
		}
		c.Repos = append(c.Repos, portable)
		return kind, resolved, true, nil
	}

	kind = "root"
	if containsExpanded(c.Roots, resolved) {
		return kind, resolved, false, nil
	}
	c.Roots = append(c.Roots, portable)
	return kind, resolved, true, nil
}

// RemovePath removes rawPath from either Roots or Repos if present.
func (c *Config) RemovePath(rawPath string) (bool, error) {
	resolved, err := ExpandPath(rawPath)
	if err != nil {
		return false, err
	}

	var removed bool
	c.Roots, removed = filterOutExpanded(c.Roots, resolved)
	var removedRepo bool
	c.Repos, removedRepo = filterOutExpanded(c.Repos, resolved)
	return removed || removedRepo, nil
}

func detectDefaultRoot() (string, error) {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		projects := filepath.Join(home, "Projects")
		if info, err := os.Stat(projects); err == nil && info.IsDir() {
			return projects, nil
		}
	}

	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("get working directory: %w", err)
	}
	return cwd, nil
}

func isGitRepoDir(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

func appendUnique(items []string, val string) []string {
	for _, existing := range items {
		if existing == val {
			return items
		}
	}
	return append(items, val)
}

func containsExpanded(items []string, target string) bool {
	for _, item := range items {
		exp, err := ExpandPath(item)
		if err == nil && exp == target {
			return true
		}
	}
	return false
}

func filterOutExpanded(items []string, target string) ([]string, bool) {
	if len(items) == 0 {
		return items, false
	}
	out := make([]string, 0, len(items))
	removed := false
	for _, item := range items {
		exp, err := ExpandPath(item)
		if err == nil && exp == target {
			removed = true
			continue
		}
		out = append(out, item)
	}
	return out, removed
}
