package subcommands

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/rokuosan/rokuosan/pkg/gitw"
	"github.com/rokuosan/rokuosan/pkg/task"
	"github.com/spf13/cobra"
)

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command("git", "init", dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v: %s", err, out)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	return resolved
}

func runTaskCLI(t *testing.T, env taskEnv, stdin string, args ...string) (string, error) {
	t.Helper()
	cmd := newTaskCommand(env)
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if stdin != "" {
		cmd.SetIn(strings.NewReader(stdin))
	}
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(context.Background())
	return stdout.String(), err
}

func TestTaskCLIProjectAndUserFlow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repoDir := initTestRepo(t)
	env := taskEnv{git: gitw.New(repoDir)}

	// Empty list in non-TTY (*bytes.Buffer) defaults to JSON output ([]).
	out, err := runTaskCLI(t, env, "", "list")
	if err != nil {
		t.Fatalf("list failed: %v", err)
	}
	if strings.TrimSpace(out) != "[]" {
		t.Fatalf("expected [], got %q", out)
	}

	// Create project task with positional title and stdin body (auto-JSON in non-TTY).
	out, err = runTaskCLI(t, env, "Body from stdin\n", "new", "First task", "--body-file", "-", "-l", "cli,agent", "-a", "alice")
	if err != nil {
		t.Fatalf("new failed: %v", err)
	}
	var created task.Task
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("unmarshal created task: %v (%q)", err, out)
	}
	if created.ID != "1" || created.Scope != task.ScopeProject || created.Body != "Body from stdin\n" {
		t.Fatalf("unexpected created task: %+v", created)
	}

	// Create user task using --user shorthand.
	out, err = runTaskCLI(t, env, "", "new", "--user", "--title", "User note", "--json")
	if err != nil {
		t.Fatalf("new --user failed: %v", err)
	}
	var userTask task.Task
	if err := json.Unmarshal([]byte(out), &userTask); err != nil {
		t.Fatalf("unmarshal user task: %v", err)
	}
	if userTask.Scope != task.ScopeUser || userTask.ID != "1" {
		t.Fatalf("unexpected user task: %+v", userTask)
	}

	// List --all-scopes --json returns both project and user tasks.
	out, err = runTaskCLI(t, env, "", "list", "--all-scopes", "--json")
	if err != nil {
		t.Fatalf("list --all-scopes failed: %v", err)
	}
	var allScoped []task.Task
	if err := json.Unmarshal([]byte(out), &allScoped); err != nil {
		t.Fatalf("unmarshal all-scopes: %v", err)
	}
	if len(allScoped) != 2 {
		t.Fatalf("expected 2 tasks across scopes, got %d", len(allScoped))
	}

	// start -> show -> close -> reopen -> delete.
	if _, err := runTaskCLI(t, env, "", "start", "1"); err != nil {
		t.Fatalf("start failed: %v", err)
	}
	out, err = runTaskCLI(t, env, "", "show", "#1", "--text")
	if err != nil {
		t.Fatalf("show failed: %v", err)
	}
	if !strings.Contains(out, "Status:   in_progress") {
		t.Fatalf("expected in_progress in show output, got:\n%s", out)
	}

	// Conflicting --json and --text flags should error.
	if _, err := runTaskCLI(t, env, "", "list", "--json", "--text"); err == nil {
		t.Fatalf("expected error for conflicting --json and --text flags")
	}

	if _, err := runTaskCLI(t, env, "", "close", "1"); err != nil {
		t.Fatalf("close failed: %v", err)
	}
	// Default list should now be empty.
	out, err = runTaskCLI(t, env, "", "list", "--json")
	if err != nil {
		t.Fatalf("list after close failed: %v", err)
	}
	if strings.TrimSpace(out) != "[]" {
		t.Fatalf("expected [] after closing task, got %q", out)
	}

	// Reopen and update title.
	if _, err := runTaskCLI(t, env, "", "reopen", "1"); err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	if _, err := runTaskCLI(t, env, "", "update", "1", "--title", "Renamed task"); err != nil {
		t.Fatalf("update failed: %v", err)
	}

	// Update with no flags should error.
	if _, err := runTaskCLI(t, env, "", "update", "1"); err == nil {
		t.Fatalf("expected error when no update flags given")
	}

	// Conflicting scope flags should error.
	if _, err := runTaskCLI(t, env, "", "list", "--project", "--user"); err == nil {
		t.Fatalf("expected error for conflicting scope flags")
	}

	// Delete task.
	if _, err := runTaskCLI(t, env, "", "delete", "1"); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
}

type rewriteTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (rt *rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = rt.target.Scheme
	clone.URL.Host = rt.target.Host
	return rt.base.RoundTrip(clone)
}

func TestTaskCLIGitHubScope(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	var issueLabels []string
	issueState := "open"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		rawBody, _ := io.ReadAll(r.Body)
		var parsedBody map[string]any
		if len(rawBody) > 0 {
			_ = json.Unmarshal(rawBody, &parsedBody)
		}

		labelObjects := func(names []string) []map[string]string {
			out := make([]map[string]string, 0, len(names))
			for _, name := range names {
				out = append(out, map[string]string{"name": name})
			}
			return out
		}

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/repos/rokuosan/cli/issues":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":     7,
				"title":      "GH Task",
				"state":      issueState,
				"labels":     labelObjects(issueLabels),
				"html_url":   "https://github.com/rokuosan/cli/issues/7",
				"created_at": now,
				"updated_at": now,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/rokuosan/cli/issues/7":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":     7,
				"title":      "GH Task",
				"state":      issueState,
				"labels":     labelObjects(issueLabels),
				"html_url":   "https://github.com/rokuosan/cli/issues/7",
				"created_at": now,
				"updated_at": now,
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/rokuosan/cli/issues/7":
			if s, ok := parsedBody["state"].(string); ok && s != "" {
				issueState = s
			}
			if rawLabels, ok := parsedBody["labels"].([]any); ok {
				issueLabels = make([]string, 0, len(rawLabels))
				for _, l := range rawLabels {
					if name, ok := l.(string); ok {
						issueLabels = append(issueLabels, name)
					}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":     7,
				"title":      "GH Task",
				"state":      issueState,
				"labels":     labelObjects(issueLabels),
				"html_url":   "https://github.com/rokuosan/cli/issues/7",
				"created_at": now,
				"updated_at": now,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	targetURL, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}
	client, err := api.NewRESTClient(api.ClientOptions{
		Host:         "github.com",
		AuthToken:    "test-token",
		LogIgnoreEnv: true,
		Transport:    &rewriteTransport{target: targetURL, base: srv.Client().Transport},
	})
	if err != nil {
		t.Fatalf("NewRESTClient: %v", err)
	}

	env := taskEnv{ghClient: client}

	out, err := runTaskCLI(t, env, "", "new", "GH Task", "--github", "--repo", "rokuosan/cli", "--json")
	if err != nil {
		t.Fatalf("github new failed: %v", err)
	}
	var created task.Task
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if created.ID != "7" || created.Scope != task.ScopeGitHub || created.Repo != "rokuosan/cli" {
		t.Fatalf("unexpected created task: %+v", created)
	}

	out, err = runTaskCLI(t, env, "", "start", "7", "-s", "gh", "-R", "rokuosan/cli", "--text")
	if err != nil {
		t.Fatalf("github start failed: %v", err)
	}
	if !strings.Contains(out, "Updated github task #7 -> in_progress") {
		t.Fatalf("unexpected start output: %q", out)
	}

	out, err = runTaskCLI(t, env, "", "close", "7", "-s", "gh", "-R", "rokuosan/cli", "--text")
	if err != nil {
		t.Fatalf("github close failed: %v", err)
	}
	if !strings.Contains(out, "Updated github task #7 -> closed") {
		t.Fatalf("unexpected close output: %q", out)
	}

	out, err = runTaskCLI(t, env, "", "reopen", "7", "-s", "gh", "-R", "rokuosan/cli", "--text")
	if err != nil {
		t.Fatalf("github reopen failed: %v", err)
	}
	if !strings.Contains(out, "Updated github task #7 -> open") {
		t.Fatalf("unexpected reopen output: %q", out)
	}

	if _, err := runTaskCLI(t, env, "", "delete", "7", "--github", "-R", "rokuosan/cli"); err == nil {
		t.Fatalf("expected error when deleting GitHub issue")
	}
}

func TestTaskCLIEditorSupport(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repoDir := initTestRepo(t)

	// 1. Non-interactive `rk task new` without title or -e fails without opening editor.
	editorCalled := false
	envNonInteractive := taskEnv{
		git:           gitw.New(repoDir),
		isInteractive: func(*cobra.Command) bool { return false },
		editor: func(context.Context, string) (string, error) {
			editorCalled = true
			return "", nil
		},
	}
	if _, err := runTaskCLI(t, envNonInteractive, "", "new"); err == nil {
		t.Fatalf("expected error in non-interactive mode without title or -e")
	}
	if editorCalled {
		t.Fatalf("editor should not be called in non-interactive mode without -e")
	}

	// 2. Interactive `rk task new` without args opens editor and creates task with markdown body.
	var capturedInitial string
	envInteractive := taskEnv{
		git:           gitw.New(repoDir),
		isInteractive: func(*cobra.Command) bool { return true },
		editor: func(_ context.Context, initial string) (string, error) {
			capturedInitial = initial
			return "Interactive Title\n\n## Details\nLine 1\n\nLine 2\n\n" + editorCutLine + "\n# ignored\n", nil
		},
	}
	out, err := runTaskCLI(t, envInteractive, "", "new", "--json")
	if err != nil {
		t.Fatalf("interactive new failed: %v", err)
	}
	if !strings.HasPrefix(capturedInitial, "\n\n"+editorCutLine) {
		t.Fatalf("expected empty template starting with \\n\\n<cutLine>, got:\n%q", capturedInitial)
	}
	var created task.Task
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("unmarshal created task: %v", err)
	}
	if created.Title != "Interactive Title" || created.Body != "## Details\nLine 1\n\nLine 2" {
		t.Fatalf("unexpected created task: %+v", created)
	}

	// 3. `rk task new -e` with pre-populated title and body passes them into the template.
	var prepopInitial string
	envWithPrepop := taskEnv{
		git:           gitw.New(repoDir),
		isInteractive: func(*cobra.Command) bool { return false },
		editor: func(_ context.Context, initial string) (string, error) {
			prepopInitial = initial
			return strings.Replace(initial, "Draft", "Final", 1), nil
		},
	}
	out, err = runTaskCLI(t, envWithPrepop, "", "new", "Draft Title", "--body", "Draft body", "-e", "--json")
	if err != nil {
		t.Fatalf("new -e failed: %v", err)
	}
	if !strings.HasPrefix(prepopInitial, "Draft Title\n\nDraft body\n\n"+editorCutLine) {
		t.Fatalf("expected pre-populated template, got:\n%q", prepopInitial)
	}
	var created2 task.Task
	if err := json.Unmarshal([]byte(out), &created2); err != nil {
		t.Fatalf("unmarshal created2: %v", err)
	}
	if created2.Title != "Final Title" || created2.Body != "Draft body" {
		t.Fatalf("unexpected created2: %+v", created2)
	}

	// 4. `rk task new -e` aborts when editor returns empty title.
	envAbort := taskEnv{
		git:           gitw.New(repoDir),
		isInteractive: func(*cobra.Command) bool { return false },
		editor: func(_ context.Context, initial string) (string, error) {
			return initial, nil
		},
	}
	if _, err := runTaskCLI(t, envAbort, "", "new", "-e"); err == nil {
		t.Fatalf("expected abort error when editor returns empty title")
	}

	// 5. `rk task update 1 --editor` loads existing title & body and saves edits.
	var updateInitial string
	envUpdate := taskEnv{
		git:           gitw.New(repoDir),
		isInteractive: func(*cobra.Command) bool { return false },
		editor: func(_ context.Context, initial string) (string, error) {
			updateInitial = initial
			return "Updated Interactive Title\n\nUpdated body\n", nil
		},
	}
	out, err = runTaskCLI(t, envUpdate, "", "update", "1", "--editor", "--json")
	if err != nil {
		t.Fatalf("update --editor failed: %v", err)
	}
	if !strings.HasPrefix(updateInitial, "Interactive Title\n\n## Details\nLine 1\n\nLine 2\n\n"+editorCutLine) {
		t.Fatalf("expected existing task in update template, got:\n%q", updateInitial)
	}
	var updated task.Task
	if err := json.Unmarshal([]byte(out), &updated); err != nil {
		t.Fatalf("unmarshal updated: %v", err)
	}
	if updated.Title != "Updated Interactive Title" || updated.Body != "Updated body" {
		t.Fatalf("unexpected updated task: %+v", updated)
	}

	// 6. Interactive `rk task update 1` without flags opens editor automatically.
	out, err = runTaskCLI(t, taskEnv{
		git:           gitw.New(repoDir),
		isInteractive: func(*cobra.Command) bool { return true },
		editor: func(_ context.Context, initial string) (string, error) {
			return "Auto Interactive Update\n\nNew body\n", nil
		},
	}, "", "update", "1", "--json")
	if err != nil {
		t.Fatalf("interactive update failed: %v", err)
	}
	if err := json.Unmarshal([]byte(out), &updated); err != nil {
		t.Fatalf("unmarshal interactive updated: %v", err)
	}
	if updated.Title != "Auto Interactive Update" || updated.Body != "New body" {
		t.Fatalf("unexpected interactive updated task: %+v", updated)
	}
}

func TestTaskCLIRealSubprocessEditor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script test")
	}

	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repoDir := initTestRepo(t)

	scriptPath := filepath.Join(t.TempDir(), "fake-editor.sh")
	script := `#!/bin/sh
set -eu
file="$1"
printf 'Subprocess Title\n\nSubprocess body\n' > "$file"
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake editor: %v", err)
	}
	t.Setenv("RK_EDITOR", scriptPath)

	env := taskEnv{git: gitw.New(repoDir)}
	out, err := runTaskCLI(t, env, "", "new", "-e", "--json")
	if err != nil {
		t.Fatalf("new -e with RK_EDITOR failed: %v", err)
	}
	var created task.Task
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("unmarshal created: %v", err)
	}
	if created.Title != "Subprocess Title" || created.Body != "Subprocess body" {
		t.Fatalf("unexpected created task: %+v", created)
	}
}
