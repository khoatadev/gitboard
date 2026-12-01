// Package cli implements command-line parsing, subcommands, and non-interactive output modes.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/khoatadev/gitboard/internal/config"
	"github.com/khoatadev/gitboard/internal/git"
	"github.com/khoatadev/gitboard/internal/scanner"
	"github.com/khoatadev/gitboard/internal/tui"
)

// Version is overridden at build time via -ldflags.
var Version = "dev"

// TUIOptions carries resolved scan configuration and initial display preferences into the TUI.
type TUIOptions struct {
	Roots      []string
	Repos      []string
	MaxDepth   int
	Ignore     []string
	Fetch      bool
	Filter     git.FilterMode
	Sort       git.SortMode
	ConfigPath string
	Version    string
}

// TUILauncher starts the interactive TUI dashboard.
type TUILauncher func(ctx context.Context, opts TUIOptions) error

// DefaultTUILauncher launches the Bubble Tea interactive dashboard.
var DefaultTUILauncher TUILauncher = func(ctx context.Context, opts TUIOptions) error {
	return tui.Run(ctx, tui.Options{
		Roots:      opts.Roots,
		Repos:      opts.Repos,
		MaxDepth:   opts.MaxDepth,
		Ignore:     opts.Ignore,
		Fetch:      opts.Fetch,
		Filter:     opts.Filter,
		Sort:       opts.Sort,
		ConfigPath: opts.ConfigPath,
		Version:    opts.Version,
	})
}

// Run executes gitboard using DefaultTUILauncher for interactive mode and returns an exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return RunWithLauncher(ctx, args, stdout, stderr, DefaultTUILauncher)
}

// RunWithLauncher executes gitboard with an explicit TUI launcher (useful for testing).
func RunWithLauncher(ctx context.Context, args []string, stdout, stderr io.Writer, launcher TUILauncher) int {
	if len(args) > 0 {
		switch args[0] {
		case "init":
			return runInit(args[1:], stdout, stderr)
		case "add":
			return runAdd(args[1:], stdout, stderr)
		case "remove", "rm":
			return runRemove(args[1:], stdout, stderr)
		case "help":
			printUsage(stdout)
			return 0
		}
	}

	var (
		once       bool
		jsonOut    bool
		fetch      bool
		attention  bool
		dirty      bool
		unpushed   bool
		noColor    bool
		showVer    bool
		showHelp   bool
		sortRaw    string
		depth      int
		configPath string
	)

	fs := flag.NewFlagSet("gitboard", flag.ContinueOnError)
	fs.SetOutput(stderr)

	fs.BoolVar(&once, "once", false, "Print status table once and exit")
	fs.BoolVar(&once, "1", false, "Alias for --once")
	fs.BoolVar(&jsonOut, "json", false, "Output JSON status report and exit")
	fs.BoolVar(&fetch, "fetch", false, "Run git fetch --all --prune before displaying")
	fs.BoolVar(&fetch, "f", false, "Alias for --fetch")
	fs.BoolVar(&attention, "attention", false, "Show only repositories needing attention")
	fs.BoolVar(&attention, "a", false, "Alias for --attention")
	fs.BoolVar(&dirty, "dirty", false, "Show only repositories with uncommitted changes")
	fs.BoolVar(&dirty, "d", false, "Alias for --dirty")
	fs.BoolVar(&unpushed, "unpushed", false, "Show only repositories with unpushed commits")
	fs.BoolVar(&unpushed, "u", false, "Alias for --unpushed")
	fs.StringVar(&sortRaw, "sort", "attention", "Sort order: attention, recent, name")
	fs.IntVar(&depth, "depth", 0, "Maximum directory scan depth")
	fs.StringVar(&configPath, "config", "", "Path to config.toml")
	fs.BoolVar(&noColor, "no-color", false, "Disable ANSI colors in table output")
	fs.BoolVar(&showVer, "version", false, "Print version and exit")
	fs.BoolVar(&showVer, "v", false, "Alias for --version")
	fs.BoolVar(&showHelp, "help", false, "Print help and exit")
	fs.BoolVar(&showHelp, "h", false, "Alias for --help")

	valueFlags := map[string]bool{
		"sort":   true,
		"depth":  true,
		"config": true,
	}
	reordered := reorderFlags(args, valueFlags)
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(stdout)
			return 0
		}
		return 2
	}

	if showHelp {
		printUsage(stdout)
		return 0
	}
	if showVer {
		fmt.Fprintf(stdout, "gitboard %s\n", Version)
		return 0
	}

	filterCount := 0
	if attention {
		filterCount++
	}
	if dirty {
		filterCount++
	}
	if unpushed {
		filterCount++
	}
	if filterCount > 1 {
		fmt.Fprintln(stderr, "error: only one of --attention, --dirty, --unpushed may be specified")
		return 2
	}

	filter := git.FilterAll
	switch {
	case attention:
		filter = git.FilterAttention
	case dirty:
		filter = git.FilterDirty
	case unpushed:
		filter = git.FilterUnpushed
	}

	sortMode, err := git.ParseSortMode(sortRaw)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	resolvedConfigPath, cfg, err := loadResolvedConfig(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if depth < 0 {
		fmt.Fprintln(stderr, "error: --depth must be >= 0")
		return 2
	}
	if depth > 0 {
		cfg.MaxDepth = depth
	}

	roots, repos, err := config.ResolveRootsAndRepos(cfg, fs.Args())
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if once || jsonOut {
		paths, err := scanner.Discover(ctx, scanner.Options{
			Roots:    roots,
			Repos:    repos,
			MaxDepth: cfg.MaxDepth,
			Ignore:   cfg.Ignore,
		})
		if err != nil {
			fmt.Fprintf(stderr, "error: discover repositories: %v\n", err)
			return 1
		}

		if fetch && len(paths) > 0 {
			results := git.FetchAll(ctx, paths, 6)
			for _, res := range results {
				if res.Err != nil {
					fmt.Fprintf(stderr, "warning: fetch %s: %v\n", res.RepoPath, res.Err)
				}
			}
		}

		statuses := git.InspectAll(ctx, paths, 0)
		summary := git.Summarize(statuses)
		filtered := git.FilterRepos(statuses, filter)
		git.SortRepos(filtered, sortMode)

		if jsonOut {
			if err := RenderJSON(stdout, filtered, summary); err != nil {
				fmt.Fprintf(stderr, "error: write JSON: %v\n", err)
				return 1
			}
			return 0
		}

		RenderTable(stdout, filtered, summary, noColor)
		return 0
	}

	if launcher == nil {
		fmt.Fprintln(stderr, "error: interactive TUI is not wired; run with --once or --json")
		return 1
	}

	err = launcher(ctx, TUIOptions{
		Roots:      roots,
		Repos:      repos,
		MaxDepth:   cfg.MaxDepth,
		Ignore:     cfg.Ignore,
		Fetch:      fetch,
		Filter:     filter,
		Sort:       sortMode,
		ConfigPath: resolvedConfigPath,
		Version:    Version,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func runInit(args []string, stdout, stderr io.Writer) int {
	var (
		force      bool
		configPath string
	)
	fs := flag.NewFlagSet("gitboard init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.BoolVar(&force, "force", false, "Overwrite existing config file")
	fs.StringVar(&configPath, "config", "", "Path to config.toml")

	reordered := reorderFlags(args, map[string]bool{"config": true})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(stdout, "Usage: gitboard init [--force] [--config PATH]")
			return 0
		}
		return 2
	}

	path, err := resolveConfigPath(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	cfg, err := config.Init(path, force)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Initialized config at %s\n", config.ShortenHome(path))
	if len(cfg.Roots) > 0 {
		fmt.Fprintf(stdout, "Default root: %s\n", strings.Join(cfg.Roots, ", "))
	}
	return 0
}

func runAdd(args []string, stdout, stderr io.Writer) int {
	var configPath string
	fs := flag.NewFlagSet("gitboard add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&configPath, "config", "", "Path to config.toml")

	reordered := reorderFlags(args, map[string]bool{"config": true})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(stdout, "Usage: gitboard add <path> [--config PATH]")
			return 0
		}
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "Usage: gitboard add <path> [--config PATH]")
		return 2
	}

	path, cfg, err := loadResolvedConfig(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	kind, resolved, added, err := cfg.AddPath(fs.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if !added {
		fmt.Fprintf(stdout, "Already configured (%s): %s\n", kind, config.ShortenHome(resolved))
		return 0
	}

	if err := config.Save(path, cfg); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Added %s %s to %s\n", kind, config.ShortenHome(resolved), config.ShortenHome(path))
	return 0
}

func runRemove(args []string, stdout, stderr io.Writer) int {
	var configPath string
	fs := flag.NewFlagSet("gitboard remove", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&configPath, "config", "", "Path to config.toml")

	reordered := reorderFlags(args, map[string]bool{"config": true})
	if err := fs.Parse(reordered); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(stdout, "Usage: gitboard remove <path> [--config PATH]")
			return 0
		}
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "Usage: gitboard remove <path> [--config PATH]")
		return 2
	}

	path, cfg, err := loadResolvedConfig(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	removed, err := cfg.RemovePath(fs.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if !removed {
		fmt.Fprintf(stdout, "Path not found in config: %s\n", fs.Arg(0))
		return 0
	}

	if err := config.Save(path, cfg); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Removed %s from %s\n", fs.Arg(0), config.ShortenHome(path))
	return 0
}

func resolveConfigPath(raw string) (string, error) {
	if strings.TrimSpace(raw) != "" {
		return config.ExpandPath(raw)
	}
	return config.DefaultConfigPath()
}

func loadResolvedConfig(rawPath string) (string, config.Config, error) {
	path, err := resolveConfigPath(rawPath)
	if err != nil {
		return "", config.Config{}, err
	}
	cfg, _, err := config.Load(path)
	if err != nil {
		return "", config.Config{}, err
	}
	return path, cfg, nil
}

// reorderFlags moves flag tokens before positional arguments so Go's flag.FlagSet parses both orders.
func reorderFlags(args []string, valueFlags map[string]bool) []string {
	var flags []string
	var positionals []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positionals = append(positionals, args[i:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && len(arg) > 1 {
			flags = append(flags, arg)
			if !strings.Contains(arg, "=") {
				name := strings.TrimLeft(arg, "-")
				if valueFlags[name] && i+1 < len(args) {
					i++
					flags = append(flags, args[i])
				}
			}
			continue
		}
		positionals = append(positionals, arg)
	}

	return append(flags, positionals...)
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `gitboard - fast terminal dashboard for monitoring local Git repositories

Usage:
  gitboard [flags] [paths...]
  gitboard <command> [arguments]

Commands:
  init [--force]         Create a starter config at ~/.config/gitboard/config.toml
  add <path>             Add a root directory or repository to config
  remove <path>          Remove a root directory or repository from config
  help                   Show this help message

Flags:
  --once, -1             Print status table once and exit
  --json                 Output status report as JSON and exit
  --fetch, -f            Run git fetch --all --prune before displaying
  --attention, -a        Show only repositories needing attention
  --dirty, -d            Show only repositories with uncommitted changes
  --unpushed, -u         Show only repositories with unpushed commits
  --sort <mode>          Sort order: attention (default), recent, name
  --depth <n>            Override maximum directory scan depth
  --config <path>        Override config file path
  --no-color             Disable ANSI colors in table output
  --version, -v          Print version and exit
  --help, -h             Show this help message

Examples:
  gitboard
  gitboard ~/Projects --once
  gitboard --once --attention --fetch
  gitboard --json | jq '.summary'
  gitboard add ~/work/extra-repo
`)
}
