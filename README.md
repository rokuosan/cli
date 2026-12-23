# rokuosan/cli (`rk`)

`rk` is a CLI for coding agent collaboration and task management across local projects, user-level notes, and GitHub Issues.

## Installation

```sh
go install github.com/rokuosan/rokuosan/cmd/rk@latest
```

## Subcommands

### `rk setup-localproject`

Creates `<repoRoot>/.rokuosan` and adds `.rokuosan/` to `.git/info/exclude` if it is not already ignored.

```sh
rk setup-localproject
```

### `rk task`

Manage tasks across three scopes:

- `project` (default, alias `local`): stored in `<repoRoot>/.rokuosan/tasks.json`
- `user` (alias `global`): stored in `$XDG_CONFIG_HOME/rokuosan/tasks.json` (fallback: `~/.config/rokuosan/tasks.json`)
- `github` (aliases `issue`, `gh`): stored as GitHub Issues via `go-gh`

#### Global flags on `rk task`

- `-s, --scope <project|user|github>`: select task scope (or shorthand `--project`, `--user`, `--github`)
- `-R, --repo <owner/repo|url>`: target GitHub repository when using `github` scope
- `--json`: output JSON for scripts and coding agents

#### Examples

```sh
# Create tasks
rk task new "Implement auth middleware" -l backend,auth -a alice
rk task new --user --title "Review team guidelines"
rk task new --github --repo owner/repo "Fix pagination bug" --body-file - < notes.md

# List tasks
rk task list
rk task list --all
rk task list --status in_progress --json
rk task list --all-scopes

# Inspect and transition tasks
rk task show 1
rk task start 1
rk task update 1 --title "Implement JWT auth middleware" --label security
rk task close 1
rk task reopen 1
rk task delete 1
```
