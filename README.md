# gitboard

**English** · [Tiếng Việt](README.vi.md)

A fast terminal dashboard for monitoring local Git repositories — spot uncommitted changes, unpushed commits, diverged branches, stashes, and special Git states at a glance.

```text
gitboard  5 repos • 1 dirty • 2 unpushed • 1 behind • 2 clean
STATUS       REPO                  BRANCH            CHANGES         SYNC          UPDATED     LAST COMMIT
─────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
DIRTY+PUSH   api-server            main              +1 ~2 ?1        ↑2            18m ago     feat(auth): validate session expiry
DIRTY        web-client            feat/dashboard    ~3              synced        2h ago      ui: polish responsive header
UNPUSHED     dotfiles              main              -               ↑1            3d ago      chore: update neovim plugins
BEHIND       notes                 main              -               ↓2            5d ago      docs: add weekly study notes
CLEAN        cli-tools             main              -               synced        1w ago      release: v1.2.0
```

## Features

- **Fast parallel local scan**: discovers Git repositories across configured root directories and inspects status concurrently without network stalls.
- **Complete repository health**: tracks staged, modified, untracked, and conflicted files, `ahead ↑` / `behind ↓` counts, missing remotes or upstreams, stashes, detached `HEAD`, and in-progress operations (`merging`, `rebasing`, `cherry-picking`, `reverting`, `bisecting`).
- **Hybrid TUI + CLI workflow**:
  - Default interactive Bubble Tea dashboard with an adaptive split-pane layout (side-by-side on wide terminals, stacked on narrow ones) showing working tree changes, unpushed commits, and recent commits.
  - Non-interactive `--once` table and `--json` output modes for quick checks and scripting.
- **Safe on-demand Git & workspace actions**: fetch one or all repos non-interactively, push with inline `[y/N]` confirmation, pull with `--ff-only`, drop into `$SHELL` or `$EDITOR` directly in the selected repo, or open the remote repository in your browser.

## Installation

### With Go

Requires Go 1.25 or newer:

```bash
go install github.com/khoatadev/gitboard/cmd/gitboard@latest
```

### Build from source

```bash
git clone https://github.com/khoatadev/gitboard.git
cd gitboard
go build -ldflags "-X github.com/khoatadev/gitboard/internal/cli.Version=0.1.0" -o ~/.local/bin/gitboard ./cmd/gitboard
```

## Quick Start

Initialize a starter config file (auto-detects `~/Projects` if present, otherwise uses your current directory):

```bash
gitboard init
```

Launch the interactive dashboard:

```bash
gitboard
```

Or scan specific directories / repositories on the fly:

```bash
gitboard ~/Projects ~/work/solo-repo
```

## CLI Usage

```text
gitboard [flags] [paths...]
gitboard <command> [arguments]
```

### Subcommands

| Command | Description |
| --- | --- |
| `gitboard init [--force] [--config PATH]` | Create starter `~/.config/gitboard/config.toml` |
| `gitboard add <path> [--config PATH]` | Add a scan root directory or individual Git repository to config |
| `gitboard remove <path> [--config PATH]` | Remove a root directory or repository from config |
| `gitboard help` | Show CLI help |

### Flags

| Flag | Description |
| --- | --- |
| `--once`, `-1` | Print status table once and exit |
| `--json` | Output status summary and repository array as JSON |
| `--fetch`, `-f` | Run `git fetch --all --prune` before displaying |
| `--attention`, `-a` | Show only repositories needing attention (dirty, unpushed, behind, special, or error) |
| `--dirty`, `-d` | Show only repositories with uncommitted changes |
| `--unpushed`, `-u` | Show only repositories with unpushed commits or missing upstream/remote |
| `--sort <mode>` | Sort order: `attention` (default), `recent`, or `name` |
| `--depth <n>` | Override maximum directory scan depth |
| `--config <path>` | Override config file path |
| `--no-color` | Disable ANSI colors in `--once` output |
| `--version`, `-v` | Print version and exit |
| `--help`, `-h` | Show help and exit |

### Examples

```bash
# Quick snapshot of repos that need attention
gitboard --once --attention

# Fetch all repos non-interactively before printing the snapshot
gitboard --once --fetch

# Export JSON for scripting with jq
gitboard --json | jq '.repos[] | select(.ahead > 0) | .name'

# Pin a standalone repository outside ~/Projects
gitboard add ~/.dotfiles
```

## TUI Keybindings

| Key | Action |
| --- | --- |
| `j` / `↓`, `k` / `↑` | Move cursor down / up |
| `g` / `Home`, `G` / `End` | Jump to top / bottom |
| `PgUp` / `PgDn` | Scroll page up / down |
| `1`..`5` | Filter: All / Attention / Dirty / Unpushed / Clean |
| `Tab` / `Shift+Tab` | Cycle filter tabs |
| `/` | Search by repository name, branch, or path (`Enter` keeps filter, `Esc` clears) |
| `s` | Cycle sort order (`Attention` → `Recent` → `Name`) |
| `d` | Toggle detail panel |
| `r` | Refresh all repositories (local scan) |
| `f` / `F` | Fetch selected repository / Fetch all repositories |
| `p` | Push selected repository (prompts `[y/N]` confirmation; runs `push -u` if no upstream) |
| `P` | Pull selected repository (`git pull --ff-only`) |
| `Enter` | Open `$SHELL` in selected repository directory and refresh on exit |
| `e` | Open selected repository in `$VISUAL` / `$EDITOR` / `nvim` and refresh on exit |
| `o` | Open remote repository URL in browser |
| `?` | Toggle help overlay |
| `q` / `Ctrl+C` | Quit |

## Configuration

`gitboard` reads `~/.config/gitboard/config.toml` (or `$XDG_CONFIG_HOME/gitboard/config.toml`):

```toml
# Parent directories scanned recursively (up to max_depth)
roots = ["~/Projects"]

# Individual repositories outside root directories
repos = ["~/.dotfiles"]

# Maximum recursion depth when scanning roots
max_depth = 3

# Directory names skipped during discovery
ignore = [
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
]
```

If no config file exists and no CLI paths are given, `gitboard` falls back to scanning `~/Projects` (if it exists) or the current working directory.

## License

[MIT](LICENSE)
