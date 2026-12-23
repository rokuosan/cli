// Package gitw provides a small wrapper for running Git commands.
package gitw

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Client runs Git commands from Dir. An empty Dir uses the current process
// working directory.
type Client struct {
	Dir string
}

// New creates a Git client rooted at dir.
func New(dir string) *Client {
	return &Client{Dir: dir}
}

// Run executes git with args and returns stdout. Git's stderr is included in
// the returned error when the command fails.
func (c *Client) Run(ctx context.Context, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = c.Dir
	stdout, err := command.Output()
	if err == nil {
		return stdout, nil
	}

	commandError := &CommandError{Args: append([]string(nil), args...), Err: err}
	if exitError, ok := errors.AsType[*exec.ExitError](err); ok {
		commandError.Stderr = strings.TrimSpace(string(exitError.Stderr))
	}
	return nil, commandError
}

// CommandError describes a failed Git command.
type CommandError struct {
	Args   []string
	Stderr string
	Err    error
}

func (e *CommandError) Error() string {
	message := fmt.Sprintf("git %s: %v", strings.Join(e.Args, " "), e.Err)
	if e.Stderr != "" {
		message += ": " + e.Stderr
	}
	return message
}

func (e *CommandError) Unwrap() error {
	return e.Err
}
