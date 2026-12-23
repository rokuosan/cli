package task

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rokuosan/rokuosan/cmd/rk/internal/gitw"
	"github.com/rokuosan/rokuosan/cmd/rk/internal/localproject"
)

const tasksFileName = "tasks.json"

type fileData struct {
	NextID int    `json:"next_id"`
	Tasks  []Task `json:"tasks"`
}

// FileStore persists tasks as JSON in a local directory (project or user scope).
type FileStore struct {
	scope Scope
	dir   string
	git   *gitw.Client
	now   func() time.Time
}

// NewFileStore creates a FileStore for the given scope and directory.
// For ScopeProject, git is used to ensure .rokuosan is initialized and excluded
// before writing.
func NewFileStore(scope Scope, dir string, git *gitw.Client) *FileStore {
	if git == nil {
		git = gitw.New("")
	}
	return &FileStore{
		scope: scope,
		dir:   dir,
		git:   git,
		now:   func() time.Time { return time.Now().UTC() },
	}
}

// NewProjectStore resolves the project .rokuosan directory without creating it yet.
func NewProjectStore(ctx context.Context, git *gitw.Client) (*FileStore, error) {
	if git == nil {
		git = gitw.New("")
	}
	dir, err := localproject.Dir(ctx, git)
	if err != nil {
		return nil, err
	}
	return NewFileStore(ScopeProject, dir, git), nil
}

// NewUserStore resolves the user config directory for tasks.
func NewUserStore() (*FileStore, error) {
	dir, err := localproject.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return NewFileStore(ScopeUser, dir, nil), nil
}

func (s *FileStore) filePath() string {
	return filepath.Join(s.dir, tasksFileName)
}

func (s *FileStore) load() (fileData, error) {
	raw, err := os.ReadFile(s.filePath())
	if err != nil {
		if os.IsNotExist(err) {
			return fileData{NextID: 1, Tasks: []Task{}}, nil
		}
		return fileData{}, fmt.Errorf("read tasks file: %w", err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return fileData{NextID: 1, Tasks: []Task{}}, nil
	}
	var data fileData
	if err := json.Unmarshal(raw, &data); err != nil {
		return fileData{}, fmt.Errorf("parse tasks file %q: %w", s.filePath(), err)
	}
	if data.NextID < 1 {
		data.NextID = 1
	}
	if data.Tasks == nil {
		data.Tasks = []Task{}
	}
	return data, nil
}

func (s *FileStore) save(ctx context.Context, data fileData) error {
	if s.scope == ScopeProject {
		dir, err := localproject.Setup(ctx, s.git)
		if err != nil {
			return err
		}
		s.dir = dir
	} else {
		if err := os.MkdirAll(s.dir, 0o755); err != nil {
			return fmt.Errorf("create task directory %q: %w", s.dir, err)
		}
	}

	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("encode tasks: %w", err)
	}
	encoded = append(encoded, '\n')

	tmpFile, err := os.CreateTemp(s.dir, "tasks-*.json.tmp")
	if err != nil {
		return fmt.Errorf("create temp tasks file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(encoded); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp tasks file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp tasks file: %w", err)
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		return fmt.Errorf("chmod temp tasks file: %w", err)
	}
	if err := os.Rename(tmpPath, s.filePath()); err != nil {
		return fmt.Errorf("replace tasks file: %w", err)
	}
	cleanup = false
	return nil
}

// Create adds a new task with a sequential numeric string ID.
func (s *FileStore) Create(ctx context.Context, in CreateInput) (Task, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return Task{}, fmt.Errorf("task title must not be empty")
	}

	data, err := s.load()
	if err != nil {
		return Task{}, err
	}

	now := s.now()
	t := Task{
		ID:        strconv.Itoa(data.NextID),
		Scope:     s.scope,
		Title:     title,
		Body:      in.Body,
		Status:    StatusOpen,
		Labels:    cleanLabels(in.Labels),
		Assignee:  strings.TrimSpace(in.Assignee),
		CreatedAt: now,
		UpdatedAt: now,
	}
	data.NextID++
	data.Tasks = append(data.Tasks, t)

	if err := s.save(ctx, data); err != nil {
		return Task{}, err
	}
	return t, nil
}

// List returns tasks matching filter.
func (s *FileStore) List(_ context.Context, filter ListFilter) ([]Task, error) {
	data, err := s.load()
	if err != nil {
		return nil, err
	}

	out := make([]Task, 0, len(data.Tasks))
	for _, t := range data.Tasks {
		if !matchesFilter(t, filter) {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

// Get returns a task by ID.
func (s *FileStore) Get(_ context.Context, id string) (Task, error) {
	targetID := NormalizeID(id)
	if targetID == "" {
		return Task{}, fmt.Errorf("%w: empty id", ErrNotFound)
	}

	data, err := s.load()
	if err != nil {
		return Task{}, err
	}
	for _, t := range data.Tasks {
		if t.ID == targetID {
			return t, nil
		}
	}
	return Task{}, fmt.Errorf("%w: %s", ErrNotFound, targetID)
}

// Update modifies an existing task by ID.
func (s *FileStore) Update(ctx context.Context, id string, in UpdateInput) (Task, error) {
	targetID := NormalizeID(id)
	if targetID == "" {
		return Task{}, fmt.Errorf("%w: empty id", ErrNotFound)
	}

	data, err := s.load()
	if err != nil {
		return Task{}, err
	}

	idx := -1
	for i, t := range data.Tasks {
		if t.ID == targetID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Task{}, fmt.Errorf("%w: %s", ErrNotFound, targetID)
	}

	t := data.Tasks[idx]
	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return Task{}, fmt.Errorf("task title must not be empty")
		}
		t.Title = title
	}
	if in.Body != nil {
		t.Body = *in.Body
	}
	if in.Status != nil {
		t.Status = *in.Status
	}
	if in.Labels != nil {
		t.Labels = cleanLabels(*in.Labels)
	}
	if in.Assignee != nil {
		t.Assignee = strings.TrimSpace(*in.Assignee)
	}
	t.UpdatedAt = s.now()
	data.Tasks[idx] = t

	if err := s.save(ctx, data); err != nil {
		return Task{}, err
	}
	return t, nil
}

// Delete removes a task by ID.
func (s *FileStore) Delete(ctx context.Context, id string) error {
	targetID := NormalizeID(id)
	if targetID == "" {
		return fmt.Errorf("%w: empty id", ErrNotFound)
	}

	data, err := s.load()
	if err != nil {
		return err
	}

	idx := -1
	for i, t := range data.Tasks {
		if t.ID == targetID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("%w: %s", ErrNotFound, targetID)
	}

	data.Tasks = slices.Delete(data.Tasks, idx, idx+1)
	return s.save(ctx, data)
}

func matchesFilter(t Task, filter ListFilter) bool {
	if filter.Status != "" {
		if t.Status != filter.Status {
			return false
		}
	} else if !filter.All {
		if t.Status != StatusOpen && t.Status != StatusInProgress {
			return false
		}
	}

	if filter.Assignee != "" && t.Assignee != filter.Assignee {
		return false
	}

	for _, wantLabel := range filter.Labels {
		wantLabel = strings.TrimSpace(wantLabel)
		if wantLabel == "" {
			continue
		}
		if !slices.Contains(t.Labels, wantLabel) {
			return false
		}
	}
	return true
}

func cleanLabels(labels []string) []string {
	if len(labels) == 0 {
		return nil
	}
	out := make([]string, 0, len(labels))
	for _, l := range labels {
		trimmed := strings.TrimSpace(l)
		if trimmed == "" || slices.Contains(out, trimmed) {
			continue
		}
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
