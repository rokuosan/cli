package task

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/rokuosan/rokuosan/cmd/rk/internal/gitw"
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

func TestParseScopeAndStatus(t *testing.T) {
	t.Parallel()

	scopeCases := map[string]Scope{
		"":        ScopeProject,
		"project": ScopeProject,
		"local":   ScopeProject,
		"user":    ScopeUser,
		"global":  ScopeUser,
		"github":  ScopeGitHub,
		"issue":   ScopeGitHub,
		"gh":      ScopeGitHub,
	}
	for input, want := range scopeCases {
		got, err := ParseScope(input)
		if err != nil {
			t.Fatalf("ParseScope(%q) error: %v", input, err)
		}
		if got != want {
			t.Fatalf("ParseScope(%q) = %q, want %q", input, got, want)
		}
	}
	if _, err := ParseScope("unknown"); err == nil {
		t.Fatalf("expected error for invalid scope")
	}

	statusCases := map[string]Status{
		"open":        StatusOpen,
		"todo":        StatusOpen,
		"in_progress": StatusInProgress,
		"in-progress": StatusInProgress,
		"doing":       StatusInProgress,
		"closed":      StatusClosed,
		"done":        StatusClosed,
	}
	for input, want := range statusCases {
		got, err := ParseStatus(input)
		if err != nil {
			t.Fatalf("ParseStatus(%q) error: %v", input, err)
		}
		if got != want {
			t.Fatalf("ParseStatus(%q) = %q, want %q", input, got, want)
		}
	}
	if _, err := ParseStatus("unknown"); err == nil {
		t.Fatalf("expected error for invalid status")
	}

	if got := NormalizeID(" #42 "); got != "42" {
		t.Fatalf("NormalizeID = %q, want 42", got)
	}
}

func TestFileStoreCRUDAndFiltering(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repoDir := initTestRepo(t)
	git := gitw.New(repoDir)
	ctx := context.Background()

	store, err := NewProjectStore(ctx, git)
	if err != nil {
		t.Fatalf("NewProjectStore failed: %v", err)
	}

	// Empty list before any file exists.
	initial, err := store.List(ctx, ListFilter{})
	if err != nil {
		t.Fatalf("initial List failed: %v", err)
	}
	if len(initial) != 0 {
		t.Fatalf("expected 0 tasks, got %d", len(initial))
	}

	// Create tasks.
	t1, err := store.Create(ctx, CreateInput{
		Title:    "Implement task store",
		Body:     "Support project and user scopes",
		Labels:   []string{"cli", "task", "cli"},
		Assignee: "alice",
	})
	if err != nil {
		t.Fatalf("Create t1 failed: %v", err)
	}
	if t1.ID != "1" || t1.Scope != ScopeProject || t1.Status != StatusOpen {
		t.Fatalf("unexpected t1: %+v", t1)
	}
	if len(t1.Labels) != 2 {
		t.Fatalf("expected deduplicated labels, got %+v", t1.Labels)
	}

	// Verify .git/info/exclude was configured.
	excludeBytes, err := os.ReadFile(filepath.Join(repoDir, ".git", "info", "exclude"))
	if err != nil {
		t.Fatalf("read info/exclude: %v", err)
	}
	if !strings.Contains(string(excludeBytes), ".rokuosan/") {
		t.Fatalf("expected .rokuosan/ in info/exclude, got %q", string(excludeBytes))
	}

	t2, err := store.Create(ctx, CreateInput{
		Title:    "Write docs",
		Labels:   []string{"docs"},
		Assignee: "bob",
	})
	if err != nil {
		t.Fatalf("Create t2 failed: %v", err)
	}
	if t2.ID != "2" {
		t.Fatalf("expected ID 2, got %q", t2.ID)
	}

	// Empty title rejected.
	if _, err := store.Create(ctx, CreateInput{Title: "   "}); err == nil {
		t.Fatalf("expected error for empty title")
	}

	// Get with and without '#' prefix.
	got1, err := store.Get(ctx, "#1")
	if err != nil {
		t.Fatalf("Get #1 failed: %v", err)
	}
	if got1.Title != "Implement task store" {
		t.Fatalf("unexpected got1: %+v", got1)
	}

	// Update t1 -> in_progress, t2 -> closed.
	inProg := StatusInProgress
	if _, err := store.Update(ctx, "1", UpdateInput{Status: &inProg}); err != nil {
		t.Fatalf("Update t1 failed: %v", err)
	}
	closed := StatusClosed
	if _, err := store.Update(ctx, "2", UpdateInput{Status: &closed}); err != nil {
		t.Fatalf("Update t2 failed: %v", err)
	}

	// Default List returns active (open + in_progress).
	active, err := store.List(ctx, ListFilter{})
	if err != nil {
		t.Fatalf("List active failed: %v", err)
	}
	if len(active) != 1 || active[0].ID != "1" {
		t.Fatalf("expected only task 1 active, got %+v", active)
	}

	// List --all returns both.
	all, err := store.List(ctx, ListFilter{All: true})
	if err != nil {
		t.Fatalf("List all failed: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("expected 2 tasks, got %d", len(all))
	}

	// List --status closed returns task 2.
	closedList, err := store.List(ctx, ListFilter{Status: StatusClosed})
	if err != nil {
		t.Fatalf("List closed failed: %v", err)
	}
	if len(closedList) != 1 || closedList[0].ID != "2" {
		t.Fatalf("expected only task 2 closed, got %+v", closedList)
	}

	// Filter by label and assignee.
	filtered, err := store.List(ctx, ListFilter{All: true, Labels: []string{"cli"}, Assignee: "alice"})
	if err != nil {
		t.Fatalf("List filtered failed: %v", err)
	}
	if len(filtered) != 1 || filtered[0].ID != "1" {
		t.Fatalf("unexpected filtered result: %+v", filtered)
	}

	// Delete task 1, then ensure next Create gets ID 3.
	if err := store.Delete(ctx, "#1"); err != nil {
		t.Fatalf("Delete #1 failed: %v", err)
	}
	if _, err := store.Get(ctx, "1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
	t3, err := store.Create(ctx, CreateInput{Title: "Third task"})
	if err != nil {
		t.Fatalf("Create t3 failed: %v", err)
	}
	if t3.ID != "3" {
		t.Fatalf("expected ID 3 after deleting 1, got %q", t3.ID)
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

func TestGitHubStore(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	type recordedRequest struct {
		Method string
		Path   string
		Query  string
		Body   map[string]any
	}
	var lastReq recordedRequest

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rawBody, _ := io.ReadAll(r.Body)
		var parsedBody map[string]any
		if len(rawBody) > 0 {
			_ = json.Unmarshal(rawBody, &parsedBody)
		}
		lastReq = recordedRequest{
			Method: r.Method,
			Path:   r.URL.Path,
			Query:  r.URL.RawQuery,
			Body:   parsedBody,
		}

		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/repos/rokuosan/cli/issues":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":     42,
				"title":      parsedBody["title"],
				"body":       parsedBody["body"],
				"state":      "open",
				"html_url":   "https://github.com/rokuosan/cli/issues/42",
				"labels":     []map[string]string{{"name": "bug"}},
				"assignee":   map[string]string{"login": "rokuosan"},
				"created_at": now,
				"updated_at": now,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/rokuosan/cli/issues":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"number":     42,
					"title":      "Issue task",
					"state":      "open",
					"html_url":   "https://github.com/rokuosan/cli/issues/42",
					"labels":     []map[string]string{{"name": "bug"}},
					"created_at": now,
					"updated_at": now,
				},
				{
					"number":     44,
					"title":      "In progress issue",
					"state":      "open",
					"html_url":   "https://github.com/rokuosan/cli/issues/44",
					"labels":     []map[string]string{{"name": "In-Progress"}},
					"created_at": now,
					"updated_at": now,
				},
				{
					"number":       43,
					"title":        "PR should be filtered",
					"state":        "open",
					"html_url":     "https://github.com/rokuosan/cli/pull/43",
					"pull_request": map[string]string{"url": "https://api.github.com/repos/rokuosan/cli/pulls/43"},
					"created_at":   now,
					"updated_at":   now,
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/rokuosan/cli/issues/42":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":     42,
				"title":      "Issue task",
				"body":       "Details",
				"state":      "open",
				"labels":     []map[string]string{{"name": "bug"}},
				"html_url":   "https://github.com/rokuosan/cli/issues/42",
				"created_at": now,
				"updated_at": now,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/rokuosan/cli/issues/44":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":     44,
				"title":      "In progress issue",
				"state":      "open",
				"labels":     []map[string]string{{"name": "bug"}, {"name": "in_progress"}},
				"html_url":   "https://github.com/rokuosan/cli/issues/44",
				"created_at": now,
				"updated_at": now,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/rokuosan/cli/issues/404":
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "Not Found"})
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/rokuosan/cli/issues/42":
			respState := "open"
			if s, ok := parsedBody["state"].(string); ok && s != "" {
				respState = s
			}
			respTitle := "Issue task"
			if title, ok := parsedBody["title"].(string); ok && title != "" {
				respTitle = title
			}
			var respLabels []map[string]string
			if rawLabels, ok := parsedBody["labels"].([]any); ok {
				for _, l := range rawLabels {
					if name, ok := l.(string); ok {
						respLabels = append(respLabels, map[string]string{"name": name})
					}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":     42,
				"title":      respTitle,
				"state":      respState,
				"labels":     respLabels,
				"html_url":   "https://github.com/rokuosan/cli/issues/42",
				"created_at": now,
				"updated_at": now,
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/rokuosan/cli/issues/44":
			var respLabels []map[string]string
			if rawLabels, ok := parsedBody["labels"].([]any); ok {
				for _, l := range rawLabels {
					if name, ok := l.(string); ok {
						respLabels = append(respLabels, map[string]string{"name": name})
					}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":     44,
				"title":      "In progress issue",
				"state":      "open",
				"labels":     respLabels,
				"html_url":   "https://github.com/rokuosan/cli/issues/44",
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

	store, err := NewGitHubStore(gitw.GitHubRepo{Host: "github.com", Owner: "rokuosan", Name: "cli"}, client)
	if err != nil {
		t.Fatalf("NewGitHubStore: %v", err)
	}

	ctx := context.Background()

	created, err := store.Create(ctx, CreateInput{
		Title:    "New issue",
		Body:     "Body text",
		Labels:   []string{"bug"},
		Assignee: "rokuosan",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if created.ID != "42" || created.Scope != ScopeGitHub || created.Repo != "rokuosan/cli" {
		t.Fatalf("unexpected created task: %+v", created)
	}
	if lastReq.Method != http.MethodPost || lastReq.Body["title"] != "New issue" {
		t.Fatalf("unexpected create request: %+v", lastReq)
	}

	listed, err := store.List(ctx, ListFilter{Labels: []string{"bug"}, Assignee: "rokuosan"})
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(listed) != 2 || listed[0].ID != "42" || listed[1].ID != "44" || listed[1].Status != StatusInProgress {
		t.Fatalf("expected issues 42 and 44 (PR filtered out), got %+v", listed)
	}
	if !strings.Contains(lastReq.Query, "state=open") || !strings.Contains(lastReq.Query, "labels=bug") {
		t.Fatalf("unexpected list query: %q", lastReq.Query)
	}

	openOnly, err := store.List(ctx, ListFilter{Status: StatusOpen})
	if err != nil {
		t.Fatalf("List open failed: %v", err)
	}
	if len(openOnly) != 1 || openOnly[0].ID != "42" {
		t.Fatalf("expected only issue 42 for StatusOpen, got %+v", openOnly)
	}

	inProgOnly, err := store.List(ctx, ListFilter{Status: StatusInProgress})
	if err != nil {
		t.Fatalf("List in_progress failed: %v", err)
	}
	if len(inProgOnly) != 1 || inProgOnly[0].ID != "44" {
		t.Fatalf("expected only issue 44 for StatusInProgress, got %+v", inProgOnly)
	}

	got, err := store.Get(ctx, "#42")
	if err != nil {
		t.Fatalf("Get #42 failed: %v", err)
	}
	if got.ID != "42" || got.Body != "Details" {
		t.Fatalf("unexpected got task: %+v", got)
	}

	if _, err := store.Get(ctx, "404"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for 404, got %v", err)
	}

	inProg := StatusInProgress
	started, err := store.Update(ctx, "42", UpdateInput{Status: &inProg})
	if err != nil {
		t.Fatalf("Update to in_progress failed: %v", err)
	}
	if started.Status != StatusInProgress {
		t.Fatalf("expected StatusInProgress, got %+v", started)
	}
	if gotLabels, ok := lastReq.Body["labels"].([]any); !ok || len(gotLabels) != 2 || gotLabels[0] != "bug" || gotLabels[1] != "in-progress" {
		t.Fatalf("expected [bug, in-progress] in PATCH body, got %+v", lastReq.Body["labels"])
	}

	openStatus := StatusOpen
	reopened, err := store.Update(ctx, "44", UpdateInput{Status: &openStatus})
	if err != nil {
		t.Fatalf("Update to open failed: %v", err)
	}
	if reopened.Status != StatusOpen {
		t.Fatalf("expected StatusOpen, got %+v", reopened)
	}
	if gotLabels, ok := lastReq.Body["labels"].([]any); !ok || len(gotLabels) != 1 || gotLabels[0] != "bug" {
		t.Fatalf("expected [bug] after removing in_progress, got %+v", lastReq.Body["labels"])
	}

	newTitle := "Updated title"
	closed := StatusClosed
	emptyLabels := []string{}
	updated, err := store.Update(ctx, "42", UpdateInput{
		Title:  &newTitle,
		Status: &closed,
		Labels: &emptyLabels,
	})
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if updated.Title != "Updated title" || updated.Status != StatusClosed {
		t.Fatalf("unexpected updated task: %+v", updated)
	}
	if lastReq.Body["state"] != "closed" {
		t.Fatalf("expected state=closed in PATCH body, got %+v", lastReq.Body)
	}

	if err := store.Delete(ctx, "42"); !errors.Is(err, ErrDeleteNotSupported) {
		t.Fatalf("expected ErrDeleteNotSupported, got %v", err)
	}
}

func TestResolveGitHubRepoUsesGHHost(t *testing.T) {
	t.Setenv("GH_HOST", "github.example.com")

	repo, err := ResolveGitHubRepo(context.Background(), nil, "rokuosan/cli")
	if err != nil {
		t.Fatalf("ResolveGitHubRepo failed: %v", err)
	}
	if repo.Host != "github.example.com" || repo.Owner != "rokuosan" || repo.Name != "cli" {
		t.Fatalf("unexpected repo: %+v", repo)
	}
}
