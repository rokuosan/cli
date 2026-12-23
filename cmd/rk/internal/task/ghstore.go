package task

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
	"github.com/cli/go-gh/v2/pkg/repository"
	"github.com/rokuosan/rokuosan/cmd/rk/internal/gitw"
)

const inProgressLabel = "in-progress"

func isInProgressLabel(label string) bool {
	return strings.EqualFold(label, inProgressLabel) || strings.EqualFold(label, "in_progress")
}

// GitHubStore stores tasks as GitHub Issues using go-gh's RESTClient.
type GitHubStore struct {
	repo   gitw.GitHubRepo
	client *api.RESTClient
}

// ResolveGitHubRepo resolves the target GitHub repository from:
// 1. explicit --repo flag
// 2. local git remote
// 3. go-gh repository.Current()
func ResolveGitHubRepo(ctx context.Context, git *gitw.Client, repoFlag string) (gitw.GitHubRepo, error) {
	ghHost := strings.TrimSpace(os.Getenv("GH_HOST"))
	if trimmed := strings.TrimSpace(repoFlag); trimmed != "" {
		if repo, err := gitw.ParseRepoRef(trimmed, ghHost); err == nil {
			return repo, nil
		}
		ghRepo, err := repository.Parse(trimmed)
		if err != nil {
			return gitw.GitHubRepo{}, fmt.Errorf("invalid repository %q: %w", repoFlag, err)
		}
		return gitw.GitHubRepo{
			Host:  ghRepo.Host,
			Owner: ghRepo.Owner,
			Name:  ghRepo.Name,
		}, nil
	}

	if git == nil {
		git = gitw.New("")
	}
	if repo, err := git.DetectGitHubRepo(ctx, "origin", ghHost); err == nil {
		return repo, nil
	}

	ghRepo, err := repository.Current()
	if err != nil {
		return gitw.GitHubRepo{}, fmt.Errorf("resolve GitHub repository (use --repo owner/repo): %w", err)
	}
	return gitw.GitHubRepo{
		Host:  ghRepo.Host,
		Owner: ghRepo.Owner,
		Name:  ghRepo.Name,
	}, nil
}

// NewGitHubStore creates a GitHubStore for repo. If client is nil, a default
// go-gh RESTClient is created for repo.Host.
func NewGitHubStore(repo gitw.GitHubRepo, client *api.RESTClient) (*GitHubStore, error) {
	if repo.IsZero() {
		return nil, fmt.Errorf("GitHub repository owner and name are required")
	}
	if repo.Host == "" {
		repo.Host = "github.com"
	}
	if client == nil {
		var err error
		client, err = api.NewRESTClient(api.ClientOptions{Host: repo.Host})
		if err != nil {
			return nil, fmt.Errorf("create GitHub REST client: %w", err)
		}
	}
	return &GitHubStore{
		repo:   repo,
		client: client,
	}, nil
}

type ghIssue struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	State     string    `json:"state"`
	HTMLURL   string    `json:"html_url"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Labels    []struct {
		Name string `json:"name"`
	} `json:"labels"`
	Assignee *struct {
		Login string `json:"login"`
	} `json:"assignee"`
	Assignees []struct {
		Login string `json:"login"`
	} `json:"assignees"`
	PullRequest *struct {
		URL string `json:"url"`
	} `json:"pull_request,omitempty"`
}

func (s *GitHubStore) toTask(issue ghIssue) Task {
	var labels []string
	hasInProgress := false
	if len(issue.Labels) > 0 {
		labels = make([]string, 0, len(issue.Labels))
		for _, l := range issue.Labels {
			if l.Name != "" {
				labels = append(labels, l.Name)
				if isInProgressLabel(l.Name) {
					hasInProgress = true
				}
			}
		}
	}

	status := StatusOpen
	switch {
	case strings.EqualFold(issue.State, "closed"):
		status = StatusClosed
	case hasInProgress:
		status = StatusInProgress
	}

	var assignee string
	if issue.Assignee != nil {
		assignee = issue.Assignee.Login
	} else if len(issue.Assignees) > 0 {
		assignee = issue.Assignees[0].Login
	}

	return Task{
		ID:        strconv.Itoa(issue.Number),
		Scope:     ScopeGitHub,
		Title:     issue.Title,
		Body:      issue.Body,
		Status:    status,
		Labels:    labels,
		Assignee:  assignee,
		URL:       issue.HTMLURL,
		Repo:      s.repo.FullName(),
		CreatedAt: issue.CreatedAt,
		UpdatedAt: issue.UpdatedAt,
	}
}

func (s *GitHubStore) issuesPath() string {
	return fmt.Sprintf("repos/%s/%s/issues", url.PathEscape(s.repo.Owner), url.PathEscape(s.repo.Name))
}

func (s *GitHubStore) issuePath(number int) string {
	return fmt.Sprintf("%s/%d", s.issuesPath(), number)
}

func parseIssueNumber(id string) (int, error) {
	normalized := NormalizeID(id)
	if normalized == "" {
		return 0, fmt.Errorf("%w: empty issue id", ErrNotFound)
	}
	num, err := strconv.Atoi(normalized)
	if err != nil || num <= 0 {
		return 0, fmt.Errorf("invalid GitHub issue id %q: expected positive integer", id)
	}
	return num, nil
}

// Create creates a new GitHub Issue.
func (s *GitHubStore) Create(ctx context.Context, in CreateInput) (Task, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return Task{}, fmt.Errorf("task title must not be empty")
	}

	payload := struct {
		Title     string   `json:"title"`
		Body      string   `json:"body,omitempty"`
		Labels    []string `json:"labels,omitempty"`
		Assignees []string `json:"assignees,omitempty"`
	}{
		Title:  title,
		Body:   in.Body,
		Labels: cleanLabels(in.Labels),
	}
	if assignee := strings.TrimSpace(in.Assignee); assignee != "" {
		payload.Assignees = []string{assignee}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return Task{}, fmt.Errorf("encode GitHub issue payload: %w", err)
	}

	var created ghIssue
	if err := s.client.DoWithContext(ctx, http.MethodPost, s.issuesPath(), bytes.NewReader(body), &created); err != nil {
		return Task{}, mapGitHubError("create GitHub issue", err)
	}
	return s.toTask(created), nil
}

// List lists GitHub Issues matching filter, excluding pull requests.
func (s *GitHubStore) List(ctx context.Context, filter ListFilter) ([]Task, error) {
	q := url.Values{}
	q.Set("per_page", "100")

	switch {
	case filter.Status == StatusClosed:
		q.Set("state", "closed")
	case filter.All && filter.Status == "":
		q.Set("state", "all")
	default:
		q.Set("state", "open")
	}

	if labels := cleanLabels(filter.Labels); len(labels) > 0 {
		q.Set("labels", strings.Join(labels, ","))
	}
	if assignee := strings.TrimSpace(filter.Assignee); assignee != "" {
		q.Set("assignee", assignee)
	}

	var issues []ghIssue
	path := s.issuesPath() + "?" + q.Encode()
	if err := s.client.DoWithContext(ctx, http.MethodGet, path, nil, &issues); err != nil {
		return nil, mapGitHubError("list GitHub issues", err)
	}

	tasks := make([]Task, 0, len(issues))
	for _, issue := range issues {
		if issue.PullRequest != nil {
			continue
		}
		t := s.toTask(issue)
		if filter.Status != "" && t.Status != filter.Status {
			continue
		}
		tasks = append(tasks, t)
	}
	return tasks, nil
}

// Get retrieves a single GitHub Issue by number.
func (s *GitHubStore) Get(ctx context.Context, id string) (Task, error) {
	num, err := parseIssueNumber(id)
	if err != nil {
		return Task{}, err
	}

	var issue ghIssue
	if err := s.client.DoWithContext(ctx, http.MethodGet, s.issuePath(num), nil, &issue); err != nil {
		return Task{}, mapGitHubError(fmt.Sprintf("get GitHub issue #%d", num), err)
	}
	if issue.PullRequest != nil {
		return Task{}, fmt.Errorf("#%d is a pull request, not an issue", num)
	}
	return s.toTask(issue), nil
}

// Update updates fields on a GitHub Issue.
func (s *GitHubStore) Update(ctx context.Context, id string, in UpdateInput) (Task, error) {
	num, err := parseIssueNumber(id)
	if err != nil {
		return Task{}, err
	}

	payload := make(map[string]any)
	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return Task{}, fmt.Errorf("task title must not be empty")
		}
		payload["title"] = title
	}
	if in.Body != nil {
		payload["body"] = *in.Body
	}
	if in.Status != nil {
		switch *in.Status {
		case StatusClosed:
			payload["state"] = "closed"
		case StatusOpen, StatusInProgress:
			payload["state"] = "open"
		}
		if in.Labels == nil {
			switch *in.Status {
			case StatusInProgress:
				current, err := s.Get(ctx, id)
				if err != nil {
					return Task{}, err
				}
				hasLabel := slices.ContainsFunc(current.Labels, isInProgressLabel)
				if !hasLabel {
					labels := make([]string, 0, len(current.Labels)+1)
					labels = append(labels, current.Labels...)
					labels = append(labels, inProgressLabel)
					payload["labels"] = labels
				}
			case StatusOpen:
				current, err := s.Get(ctx, id)
				if err != nil {
					return Task{}, err
				}
				remaining := make([]string, 0, len(current.Labels))
				removed := false
				for _, l := range current.Labels {
					if isInProgressLabel(l) {
						removed = true
						continue
					}
					remaining = append(remaining, l)
				}
				if removed {
					payload["labels"] = remaining
				}
			}
		}
	}
	if in.Labels != nil {
		labels := cleanLabels(*in.Labels)
		if labels == nil {
			labels = []string{}
		}
		payload["labels"] = labels
	}
	if in.Assignee != nil {
		assignee := strings.TrimSpace(*in.Assignee)
		if assignee == "" {
			payload["assignees"] = []string{}
		} else {
			payload["assignees"] = []string{assignee}
		}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return Task{}, fmt.Errorf("encode GitHub issue update: %w", err)
	}

	var updated ghIssue
	if err := s.client.DoWithContext(ctx, http.MethodPatch, s.issuePath(num), bytes.NewReader(body), &updated); err != nil {
		return Task{}, mapGitHubError(fmt.Sprintf("update GitHub issue #%d", num), err)
	}
	return s.toTask(updated), nil
}

// Delete is unsupported for GitHub Issues.
func (s *GitHubStore) Delete(_ context.Context, id string) error {
	return fmt.Errorf("%w: deleting GitHub issues is not supported; use 'rk task close %s' instead", ErrDeleteNotSupported, NormalizeID(id))
}

func mapGitHubError(op string, err error) error {
	if httpErr, ok := errors.AsType[*api.HTTPError](err); ok && httpErr.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%w: %s: %v", ErrNotFound, op, err)
	}
	return fmt.Errorf("%s: %w", op, err)
}
