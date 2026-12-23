package task

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Scope identifies where a task is stored.
type Scope string

const (
	ScopeProject Scope = "project"
	ScopeUser    Scope = "user"
	ScopeGitHub  Scope = "github"
)

// ParseScope parses a scope name or alias. Empty input defaults to ScopeProject.
func ParseScope(s string) (Scope, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "project", "local":
		return ScopeProject, nil
	case "user", "global":
		return ScopeUser, nil
	case "github", "issue", "gh":
		return ScopeGitHub, nil
	default:
		return "", fmt.Errorf("invalid scope %q: expected project, user, or github", s)
	}
}

// Status represents the lifecycle state of a task.
type Status string

const (
	StatusOpen       Status = "open"
	StatusInProgress Status = "in_progress"
	StatusClosed     Status = "closed"
)

// ParseStatus parses a status name or alias.
func ParseStatus(s string) (Status, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "open", "todo":
		return StatusOpen, nil
	case "in_progress", "in-progress", "doing":
		return StatusInProgress, nil
	case "closed", "done":
		return StatusClosed, nil
	default:
		return "", fmt.Errorf("invalid status %q: expected open, in_progress, or closed", s)
	}
}

// Task represents a unit of work across project, user, or GitHub scopes.
type Task struct {
	ID        string    `json:"id"`
	Scope     Scope     `json:"scope"`
	Title     string    `json:"title"`
	Body      string    `json:"body,omitempty"`
	Status    Status    `json:"status"`
	Labels    []string  `json:"labels,omitempty"`
	Assignee  string    `json:"assignee,omitempty"`
	URL       string    `json:"url,omitempty"`
	Repo      string    `json:"repo,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CreateInput holds fields for creating a task.
type CreateInput struct {
	Title    string
	Body     string
	Labels   []string
	Assignee string
}

// ListFilter filters tasks returned by Store.List.
type ListFilter struct {
	Status   Status
	All      bool
	Labels   []string
	Assignee string
}

// UpdateInput holds optional fields for updating a task.
type UpdateInput struct {
	Title    *string
	Body     *string
	Status   *Status
	Labels   *[]string
	Assignee *string
}

var (
	// ErrNotFound is returned when a task ID does not exist in the store.
	ErrNotFound = errors.New("task not found")
	// ErrDeleteNotSupported is returned by stores that do not support deleting tasks.
	ErrDeleteNotSupported = errors.New("deleting tasks is not supported for this scope")
)

// Store provides CRUD operations for tasks in a given scope.
type Store interface {
	Create(ctx context.Context, in CreateInput) (Task, error)
	List(ctx context.Context, filter ListFilter) ([]Task, error)
	Get(ctx context.Context, id string) (Task, error)
	Update(ctx context.Context, id string, in UpdateInput) (Task, error)
	Delete(ctx context.Context, id string) error
}

// NormalizeID trims whitespace and an optional leading '#' prefix.
func NormalizeID(id string) string {
	return strings.TrimPrefix(strings.TrimSpace(id), "#")
}
