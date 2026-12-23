# rokuosan/cli (`rk`)

The unified toolchain for rokuosan.

## Installation

```sh
go install github.com/rokuosan/rokuosan/cmd/rk@latest
```

## Global Behavior & Flags

`rk` automatically adapts its output and logging format based on whether the output stream is a terminal (TTY):

- **Interactive (TTY)**: human-readable text output (`stdout`) and text logs (`stderr`)
- **Non-interactive (non-TTY, e.g., pipes, scripts, coding agents)**: JSON output (`stdout`) and structured JSON logs (`stderr`)

Global flags on `rk`:

- `-v, --verbose`: enable verbose debug logging (`slog.LevelDebug`)

## Subcommands

### `rk setup-localproject`

Creates `<repoRoot>/.rokuosan` and adds `.rokuosan/` to `.git/info/exclude` if it is not already ignored.

```sh
rk setup-localproject
```

Flags:

- `--json`: force output in JSON format (default when stdout is not a TTY)
- `--text`: force output in human-readable text format (default when stdout is a TTY)

### `rk task`

Manage tasks across three scopes:

- `project` (default, alias `local`): stored in `<repoRoot>/.rokuosan/tasks.json`
- `user` (alias `global`): stored in `$XDG_CONFIG_HOME/rokuosan/tasks.json` (fallback: `~/.config/rokuosan/tasks.json`)
- `github` (aliases `issue`, `gh`): stored as GitHub Issues via `go-gh`

#### Global flags on `rk task`

- `-s, --scope <project|user|github>`: select task scope (or shorthand `--project`, `--user`, `--github`)
- `-R, --repo <owner/repo|url>`: target GitHub repository when using `github` scope
- `--json`: force output in JSON format (default when stdout is not a TTY)
- `--text`: force output in human-readable text format (default when stdout is a TTY)

#### Examples

```sh
# Create tasks
rk task new "Implement auth middleware" -l backend,auth -a alice
rk task new --user --title "Review team guidelines"
rk task new --github --repo owner/repo "Fix pagination bug" --body-file - < notes.md
rk task new -e                      # Open $EDITOR to write title and body (also automatic in interactive TTY without title)

# List tasks
rk task list
rk task list --all
rk task list --status in_progress --json
rk task list --all-scopes

# Inspect and transition tasks
rk task show 1
rk task start 1
rk task update 1 --title "Implement JWT auth middleware" --label security
rk task update 1 -e                 # Open $EDITOR pre-populated with existing title and body
rk task close 1
rk task reopen 1
rk task delete 1
```

#### Editor Support (`$EDITOR`)

`rk task new` and `rk task update` support editing the task title and Markdown body in your editor (similar to `git commit`):

- Pass `-e` / `--editor` to open the editor explicitly (pre-populated with any supplied `--title` / `--body` or existing task content when updating).
- In an interactive terminal (TTY), running `rk task new` without a title or `rk task update <id>` without update flags opens the editor automatically.
- Editor resolution order: `RK_EDITOR`, `VISUAL`, `EDITOR`, falling back to `vi`.
