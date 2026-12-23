package subcommands

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/rokuosan/rokuosan/cmd/rk/internal/logger"
	"github.com/rokuosan/rokuosan/pkg/gitw"
	"github.com/rokuosan/rokuosan/pkg/task"
	"github.com/spf13/cobra"
)

type taskEnv struct {
	git           *gitw.Client
	ghClient      *api.RESTClient
	editor        editorFunc
	isInteractive func(cmd *cobra.Command) bool
}

func (env taskEnv) checkInteractive(cmd *cobra.Command) bool {
	if env.isInteractive != nil {
		return env.isInteractive(cmd)
	}
	return defaultIsInteractive(cmd)
}

func (env taskEnv) runEditor(cmd *cobra.Command, initialContent string) (string, error) {
	if env.editor != nil {
		return env.editor(cmd.Context(), initialContent)
	}
	return openEditor(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr(), initialContent)
}

type taskGlobalFlags struct {
	scope       string
	flagProject bool
	flagUser    bool
	flagGitHub  bool
	repo        string
	jsonOutput  bool
	textOutput  bool
}

func shouldOutputJSON(cmd *cobra.Command, jsonFlag bool, textFlag bool) (bool, error) {
	if jsonFlag && textFlag {
		return false, fmt.Errorf("conflicting output flags: specify only one of --json or --text")
	}
	if jsonFlag {
		return true, nil
	}
	if textFlag {
		return false, nil
	}
	return !logger.IsTerminal(cmd.OutOrStdout()), nil
}

// NewTaskCommand creates the `rk task` command tree.
func NewTaskCommand() *cobra.Command {
	return newTaskCommand(taskEnv{})
}

func newTaskCommand(env taskEnv) *cobra.Command {
	gf := &taskGlobalFlags{}

	cmd := &cobra.Command{
		Use:   "task",
		Short: "Manage tasks across project, user, and GitHub scopes",
	}

	pf := cmd.PersistentFlags()
	pf.StringVarP(&gf.scope, "scope", "s", string(task.ScopeProject), "Task scope: project, user, or github")
	pf.BoolVar(&gf.flagProject, "project", false, "Shorthand for --scope project")
	pf.BoolVar(&gf.flagUser, "user", false, "Shorthand for --scope user")
	pf.BoolVar(&gf.flagGitHub, "github", false, "Shorthand for --scope github")
	pf.StringVarP(&gf.repo, "repo", "R", "", "Target GitHub repository (owner/repo or URL) when --scope github")
	pf.BoolVar(&gf.jsonOutput, "json", false, "Force output in JSON format (default when stdout is not a TTY)")
	pf.BoolVar(&gf.textOutput, "text", false, "Force output in human-readable text format (default when stdout is a TTY)")

	cmd.AddCommand(
		newTaskNewCommand(env, gf),
		newTaskListCommand(env, gf),
		newTaskShowCommand(env, gf),
		newTaskUpdateCommand(env, gf),
		newTaskStatusCommand(env, gf, "start", "Mark a task as in_progress", nil, task.StatusInProgress),
		newTaskStatusCommand(env, gf, "close", "Close a task", []string{"done", "complete"}, task.StatusClosed),
		newTaskStatusCommand(env, gf, "reopen", "Reopen a closed task", nil, task.StatusOpen),
		newTaskDeleteCommand(env, gf),
	)

	return cmd
}

func (gf *taskGlobalFlags) resolveScope(cmd *cobra.Command) (task.Scope, error) {
	var selected []task.Scope
	if gf.flagProject {
		selected = append(selected, task.ScopeProject)
	}
	if gf.flagUser {
		selected = append(selected, task.ScopeUser)
	}
	if gf.flagGitHub {
		selected = append(selected, task.ScopeGitHub)
	}
	if len(selected) > 1 {
		return "", fmt.Errorf("conflicting scope flags: specify only one of --project, --user, or --github")
	}

	scopeChanged := cmd.Flags().Changed("scope")
	if len(selected) == 1 {
		if scopeChanged {
			parsed, err := task.ParseScope(gf.scope)
			if err != nil {
				return "", err
			}
			if parsed != selected[0] {
				return "", fmt.Errorf("conflicting scope flags: --scope %s and --%s", gf.scope, selected[0])
			}
		}
		return selected[0], nil
	}

	return task.ParseScope(gf.scope)
}

func (env taskEnv) openStore(ctx context.Context, scope task.Scope, repoFlag string) (task.Store, error) {
	logger.FromContext(ctx).Debug("Opening task store", "scope", scope, "repo", repoFlag)
	switch scope {
	case task.ScopeProject:
		return task.NewProjectStore(ctx, env.git)
	case task.ScopeUser:
		return task.NewUserStore()
	case task.ScopeGitHub:
		repo, err := task.ResolveGitHubRepo(ctx, env.git, repoFlag)
		if err != nil {
			return nil, err
		}
		return task.NewGitHubStore(repo, env.ghClient)
	default:
		return nil, fmt.Errorf("unsupported scope %q", scope)
	}
}

func newTaskNewCommand(env taskEnv, gf *taskGlobalFlags) *cobra.Command {
	var (
		title     string
		body      string
		bodyFile  string
		labels    []string
		assignee  string
		useEditor bool
	)

	cmd := &cobra.Command{
		Use:     "new [title]",
		Aliases: []string{"create", "add"},
		Short:   "Create a new task",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonOut, err := shouldOutputJSON(cmd, gf.jsonOutput, gf.textOutput)
			if err != nil {
				return err
			}
			if len(args) == 1 {
				if cmd.Flags().Changed("title") && strings.TrimSpace(title) != strings.TrimSpace(args[0]) {
					return fmt.Errorf("title specified both as positional argument and --title flag")
				}
				title = args[0]
			}

			resolvedBody, err := readBodyFlags(cmd, body, bodyFile)
			if err != nil {
				return err
			}

			scope, err := gf.resolveScope(cmd)
			if err != nil {
				return err
			}

			openInEditor := useEditor
			if !openInEditor && strings.TrimSpace(title) == "" {
				if env.checkInteractive(cmd) {
					openInEditor = true
				} else {
					return fmt.Errorf("task title is required (pass as argument, --title, or --editor)")
				}
			}

			if openInEditor {
				initial := formatEditorTemplate(title, resolvedBody, scope)
				edited, err := env.runEditor(cmd, initial)
				if err != nil {
					return err
				}
				parsedTitle, parsedBody, err := parseEditorContent(edited)
				if err != nil {
					return err
				}
				title = parsedTitle
				resolvedBody = parsedBody
			}

			log := logger.FromContext(cmd.Context())
			log.Debug("Resolved task scope", "scope", scope)
			store, err := env.openStore(cmd.Context(), scope, gf.repo)
			if err != nil {
				return err
			}

			created, err := store.Create(cmd.Context(), task.CreateInput{
				Title:    title,
				Body:     resolvedBody,
				Labels:   labels,
				Assignee: assignee,
			})
			if err != nil {
				return err
			}
			log.Debug("Created task", "scope", created.Scope, "id", created.ID)

			if jsonOut {
				return writeJSON(cmd.OutOrStdout(), created)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Created %s task #%s: %s\n", created.Scope, created.ID, created.Title)
			return err
		},
	}

	f := cmd.Flags()
	f.StringVarP(&title, "title", "t", "", "Task title")
	f.StringVarP(&body, "body", "b", "", "Task body")
	f.StringVar(&bodyFile, "body-file", "", "Read task body from file (or - for stdin)")
	f.StringSliceVarP(&labels, "label", "l", nil, "Labels to attach to the task")
	f.StringVarP(&assignee, "assignee", "a", "", "Assignee for the task")
	f.BoolVarP(&useEditor, "editor", "e", false, "Open $EDITOR to write task title and body")

	return cmd
}

func newTaskListCommand(env taskEnv, gf *taskGlobalFlags) *cobra.Command {
	var (
		statusFlag string
		all        bool
		labels     []string
		assignee   string
		allScopes  bool
	)

	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List tasks",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			jsonOut, err := shouldOutputJSON(cmd, gf.jsonOutput, gf.textOutput)
			if err != nil {
				return err
			}
			var parsedStatus task.Status
			if strings.TrimSpace(statusFlag) != "" {
				var err error
				parsedStatus, err = task.ParseStatus(statusFlag)
				if err != nil {
					return err
				}
			}

			filter := task.ListFilter{
				Status:   parsedStatus,
				All:      all,
				Labels:   labels,
				Assignee: assignee,
			}

			log := logger.FromContext(cmd.Context())
			var tasks []task.Task
			if allScopes {
				log.Debug("Listing tasks across all scopes")
				tasks = make([]task.Task, 0)
				if projStore, err := env.openStore(cmd.Context(), task.ScopeProject, ""); err == nil {
					items, err := projStore.List(cmd.Context(), filter)
					if err != nil {
						return err
					}
					tasks = append(tasks, items...)
				}
				userStore, err := env.openStore(cmd.Context(), task.ScopeUser, "")
				if err != nil {
					return err
				}
				items, err := userStore.List(cmd.Context(), filter)
				if err != nil {
					return err
				}
				tasks = append(tasks, items...)

				if strings.TrimSpace(gf.repo) != "" {
					ghStore, err := env.openStore(cmd.Context(), task.ScopeGitHub, gf.repo)
					if err != nil {
						return err
					}
					items, err := ghStore.List(cmd.Context(), filter)
					if err != nil {
						return err
					}
					tasks = append(tasks, items...)
				}
			} else {
				scope, err := gf.resolveScope(cmd)
				if err != nil {
					return err
				}
				log.Debug("Resolved task scope", "scope", scope)
				store, err := env.openStore(cmd.Context(), scope, gf.repo)
				if err != nil {
					return err
				}
				tasks, err = store.List(cmd.Context(), filter)
				if err != nil {
					return err
				}
			}

			if tasks == nil {
				tasks = []task.Task{}
			}
			log.Debug("Listed tasks", "count", len(tasks), "all_scopes", allScopes)
			if jsonOut {
				return writeJSON(cmd.OutOrStdout(), tasks)
			}
			return printTaskList(cmd.OutOrStdout(), tasks, allScopes)
		},
	}

	f := cmd.Flags()
	f.StringVar(&statusFlag, "status", "", "Filter by status: open, in_progress, or closed")
	f.BoolVar(&all, "all", false, "Include closed tasks")
	f.StringSliceVarP(&labels, "label", "l", nil, "Filter by label")
	f.StringVarP(&assignee, "assignee", "a", "", "Filter by assignee")
	f.BoolVar(&allScopes, "all-scopes", false, "List tasks across project and user scopes (and github if --repo is set)")

	return cmd
}

func newTaskShowCommand(env taskEnv, gf *taskGlobalFlags) *cobra.Command {
	return &cobra.Command{
		Use:     "show <id>",
		Aliases: []string{"view", "get"},
		Short:   "Show details for a task",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonOut, err := shouldOutputJSON(cmd, gf.jsonOutput, gf.textOutput)
			if err != nil {
				return err
			}
			scope, err := gf.resolveScope(cmd)
			if err != nil {
				return err
			}
			log := logger.FromContext(cmd.Context())
			log.Debug("Resolved task scope", "scope", scope)
			store, err := env.openStore(cmd.Context(), scope, gf.repo)
			if err != nil {
				return err
			}
			t, err := store.Get(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			log.Debug("Fetched task", "scope", t.Scope, "id", t.ID)
			if jsonOut {
				return writeJSON(cmd.OutOrStdout(), t)
			}
			return printTaskDetail(cmd.OutOrStdout(), t)
		},
	}
}

func newTaskUpdateCommand(env taskEnv, gf *taskGlobalFlags) *cobra.Command {
	var (
		title      string
		body       string
		bodyFile   string
		statusFlag string
		labels     []string
		assignee   string
		useEditor  bool
	)

	cmd := &cobra.Command{
		Use:     "update <id>",
		Aliases: []string{"edit"},
		Short:   "Update an existing task",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonOut, err := shouldOutputJSON(cmd, gf.jsonOutput, gf.textOutput)
			if err != nil {
				return err
			}
			f := cmd.Flags()
			var in task.UpdateInput
			var anyChanged bool

			if f.Changed("title") {
				in.Title = &title
				anyChanged = true
			}
			if f.Changed("body") || f.Changed("body-file") {
				resolvedBody, err := readBodyFlags(cmd, body, bodyFile)
				if err != nil {
					return err
				}
				in.Body = &resolvedBody
				anyChanged = true
			}
			if f.Changed("status") {
				parsed, err := task.ParseStatus(statusFlag)
				if err != nil {
					return err
				}
				in.Status = &parsed
				anyChanged = true
			}
			if f.Changed("label") {
				in.Labels = &labels
				anyChanged = true
			}
			if f.Changed("assignee") {
				in.Assignee = &assignee
				anyChanged = true
			}

			openInEditor := useEditor || (!anyChanged && env.checkInteractive(cmd))
			if !anyChanged && !openInEditor {
				return fmt.Errorf("no fields specified to update")
			}

			scope, err := gf.resolveScope(cmd)
			if err != nil {
				return err
			}
			log := logger.FromContext(cmd.Context())
			log.Debug("Resolved task scope", "scope", scope)
			store, err := env.openStore(cmd.Context(), scope, gf.repo)
			if err != nil {
				return err
			}

			if openInEditor {
				current, err := store.Get(cmd.Context(), args[0])
				if err != nil {
					return err
				}
				initTitle := current.Title
				if f.Changed("title") {
					initTitle = title
				}
				initBody := current.Body
				if in.Body != nil {
					initBody = *in.Body
				}
				initial := formatEditorTemplate(initTitle, initBody, scope)
				edited, err := env.runEditor(cmd, initial)
				if err != nil {
					return err
				}
				editedTitle, editedBody, err := parseEditorContent(edited)
				if err != nil {
					return err
				}
				in.Title = &editedTitle
				in.Body = &editedBody
			}

			updated, err := store.Update(cmd.Context(), args[0], in)
			if err != nil {
				return err
			}
			log.Debug("Updated task", "scope", updated.Scope, "id", updated.ID, "status", updated.Status)
			if jsonOut {
				return writeJSON(cmd.OutOrStdout(), updated)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Updated %s task #%s (%s): %s\n", updated.Scope, updated.ID, updated.Status, updated.Title)
			return err
		},
	}

	f := cmd.Flags()
	f.StringVarP(&title, "title", "t", "", "New task title")
	f.StringVarP(&body, "body", "b", "", "New task body")
	f.StringVar(&bodyFile, "body-file", "", "Read new task body from file (or - for stdin)")
	f.StringVar(&statusFlag, "status", "", "New status: open, in_progress, or closed")
	f.StringSliceVarP(&labels, "label", "l", nil, "Replace task labels")
	f.StringVarP(&assignee, "assignee", "a", "", "New assignee")
	f.BoolVarP(&useEditor, "editor", "e", false, "Open $EDITOR to edit task title and body")

	return cmd
}

func newTaskStatusCommand(env taskEnv, gf *taskGlobalFlags, use, short string, aliases []string, targetStatus task.Status) *cobra.Command {
	return &cobra.Command{
		Use:     use + " <id>",
		Aliases: aliases,
		Short:   short,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonOut, err := shouldOutputJSON(cmd, gf.jsonOutput, gf.textOutput)
			if err != nil {
				return err
			}
			scope, err := gf.resolveScope(cmd)
			if err != nil {
				return err
			}
			log := logger.FromContext(cmd.Context())
			log.Debug("Resolved task scope", "scope", scope)
			store, err := env.openStore(cmd.Context(), scope, gf.repo)
			if err != nil {
				return err
			}

			updated, err := store.Update(cmd.Context(), args[0], task.UpdateInput{Status: &targetStatus})
			if err != nil {
				return err
			}
			log.Debug("Updated task status", "scope", updated.Scope, "id", updated.ID, "status", updated.Status)
			if jsonOut {
				return writeJSON(cmd.OutOrStdout(), updated)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Updated %s task #%s -> %s: %s\n", updated.Scope, updated.ID, updated.Status, updated.Title)
			return err
		},
	}
}

func newTaskDeleteCommand(env taskEnv, gf *taskGlobalFlags) *cobra.Command {
	return &cobra.Command{
		Use:     "delete <id>",
		Aliases: []string{"rm", "remove"},
		Short:   "Delete a task",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jsonOut, err := shouldOutputJSON(cmd, gf.jsonOutput, gf.textOutput)
			if err != nil {
				return err
			}
			scope, err := gf.resolveScope(cmd)
			if err != nil {
				return err
			}
			log := logger.FromContext(cmd.Context())
			log.Debug("Resolved task scope", "scope", scope)
			store, err := env.openStore(cmd.Context(), scope, gf.repo)
			if err != nil {
				return err
			}
			if err := store.Delete(cmd.Context(), args[0]); err != nil {
				return err
			}
			normalizedID := task.NormalizeID(args[0])
			log.Debug("Deleted task", "scope", scope, "id", normalizedID)
			if jsonOut {
				return writeJSON(cmd.OutOrStdout(), map[string]any{
					"deleted": normalizedID,
					"scope":   scope,
				})
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Deleted %s task #%s\n", scope, normalizedID)
			return err
		},
	}
}

func readBodyFlags(cmd *cobra.Command, body, bodyFile string) (string, error) {
	if cmd.Flags().Changed("body") && cmd.Flags().Changed("body-file") {
		return "", fmt.Errorf("cannot specify both --body and --body-file")
	}
	if !cmd.Flags().Changed("body-file") {
		return body, nil
	}
	if bodyFile == "-" {
		raw, err := io.ReadAll(cmd.InOrStdin())
		if err != nil {
			return "", fmt.Errorf("read body from stdin: %w", err)
		}
		return string(raw), nil
	}
	raw, err := os.ReadFile(bodyFile)
	if err != nil {
		return "", fmt.Errorf("read body file %q: %w", bodyFile, err)
	}
	return string(raw), nil
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func printTaskList(w io.Writer, tasks []task.Task, showScope bool) error {
	if len(tasks) == 0 {
		_, err := fmt.Fprintln(w, "No tasks found.")
		return err
	}

	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	if showScope {
		_, _ = fmt.Fprintln(tw, "ID\tSCOPE\tSTATUS\tTITLE\tLABELS\tASSIGNEE")
	} else {
		_, _ = fmt.Fprintln(tw, "ID\tSTATUS\tTITLE\tLABELS\tASSIGNEE")
	}
	for _, t := range tasks {
		labels := strings.Join(t.Labels, ",")
		if showScope {
			_, _ = fmt.Fprintf(tw, "#%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.Scope, t.Status, t.Title, labels, t.Assignee)
		} else {
			_, _ = fmt.Fprintf(tw, "#%s\t%s\t%s\t%s\t%s\n", t.ID, t.Status, t.Title, labels, t.Assignee)
		}
	}
	return tw.Flush()
}

func printTaskDetail(w io.Writer, t task.Task) error {
	var b strings.Builder
	fmt.Fprintf(&b, "ID:       #%s\n", t.ID)
	fmt.Fprintf(&b, "Scope:    %s\n", t.Scope)
	fmt.Fprintf(&b, "Title:    %s\n", t.Title)
	fmt.Fprintf(&b, "Status:   %s\n", t.Status)
	if t.Repo != "" {
		fmt.Fprintf(&b, "Repo:     %s\n", t.Repo)
	}
	if t.URL != "" {
		fmt.Fprintf(&b, "URL:      %s\n", t.URL)
	}
	if len(t.Labels) > 0 {
		fmt.Fprintf(&b, "Labels:   %s\n", strings.Join(t.Labels, ", "))
	}
	if t.Assignee != "" {
		fmt.Fprintf(&b, "Assignee: %s\n", t.Assignee)
	}
	if !t.CreatedAt.IsZero() {
		fmt.Fprintf(&b, "Created:  %s\n", t.CreatedAt.Format(time.RFC3339))
	}
	if !t.UpdatedAt.IsZero() {
		fmt.Fprintf(&b, "Updated:  %s\n", t.UpdatedAt.Format(time.RFC3339))
	}
	if t.Body != "" {
		fmt.Fprintf(&b, "\n%s\n", strings.TrimRight(t.Body, "\n"))
	}
	_, err := io.WriteString(w, b.String())
	return err
}
