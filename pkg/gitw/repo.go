package gitw

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

// GitHubRepo identifies a repository on GitHub (or GitHub Enterprise).
type GitHubRepo struct {
	Host  string
	Owner string
	Name  string
}

// FullName returns "owner/repo".
func (r GitHubRepo) FullName() string {
	if r.Owner == "" || r.Name == "" {
		return ""
	}
	return r.Owner + "/" + r.Name
}

// IsZero reports whether Owner or Name is empty.
func (r GitHubRepo) IsZero() bool {
	return r.Owner == "" || r.Name == ""
}

// RepoRoot returns the top-level directory of the current Git repository.
func (c *Client) RepoRoot(ctx context.Context) (string, error) {
	out, err := c.Run(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return filepath.Clean(strings.TrimSpace(string(out))), nil
}

// RemoteURL returns the configured URL for the named remote.
func (c *Client) RemoteURL(ctx context.Context, remote string) (string, error) {
	if remote == "" {
		remote = "origin"
	}
	out, err := c.Run(ctx, "remote", "get-url", remote)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// DetectGitHubRepo resolves the GitHub repository for the named remote.
func (c *Client) DetectGitHubRepo(ctx context.Context, remote, expectedHost string) (GitHubRepo, error) {
	remoteURL, err := c.RemoteURL(ctx, remote)
	if err != nil {
		return GitHubRepo{}, err
	}
	repo, ok := ParseGitHubRemote(remoteURL, expectedHost)
	if !ok {
		return GitHubRepo{}, fmt.Errorf("remote %q (%q) is not a recognized %s repository", remote, remoteURL, defaultHost(expectedHost))
	}
	return repo, nil
}

// ParseRepoRef parses "owner/repo" or a repository URL into a GitHubRepo.
func ParseRepoRef(spec, expectedHost string) (GitHubRepo, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return GitHubRepo{}, fmt.Errorf("repository must not be empty")
	}

	if repo, ok := ParseGitHubRemote(trimmed, expectedHost); ok {
		return repo, nil
	}

	parts := strings.Split(strings.Trim(trimmed, "/"), "/")
	if len(parts) == 2 && parts[0] != "" && parts[1] != "" && !strings.ContainsAny(parts[0], ":@") {
		return GitHubRepo{
			Host:  defaultHost(expectedHost),
			Owner: parts[0],
			Name:  strings.TrimSuffix(parts[1], ".git"),
		}, nil
	}

	return GitHubRepo{}, fmt.Errorf("invalid repository %q: expected owner/repo or Git URL", spec)
}

// ParseGitHubRemote extracts host, owner, and repo name from common Git remote formats.
func ParseGitHubRemote(remoteURL, expectedHost string) (GitHubRepo, bool) {
	trimmed := strings.TrimSpace(remoteURL)
	if trimmed == "" {
		return GitHubRepo{}, false
	}

	hostFilter := strings.ToLower(strings.TrimSpace(expectedHost))
	if hostFilter == "" {
		hostFilter = "github.com"
	}

	var host string
	var pathPart string

	if strings.Contains(trimmed, "://") {
		u, err := url.Parse(trimmed)
		if err != nil || u.Host == "" {
			return GitHubRepo{}, false
		}
		host = strings.ToLower(u.Hostname())
		pathPart = u.Path
	} else if colonIdx := strings.Index(trimmed, ":"); colonIdx > 0 && !strings.Contains(trimmed[:colonIdx], "/") {
		// SCP-like syntax: [user@]host:owner/repo[.git]
		hostPart := trimmed[:colonIdx]
		if atIdx := strings.LastIndex(hostPart, "@"); atIdx >= 0 {
			hostPart = hostPart[atIdx+1:]
		}
		host = strings.ToLower(hostPart)
		pathPart = trimmed[colonIdx+1:]
	} else {
		return GitHubRepo{}, false
	}

	if host != hostFilter {
		return GitHubRepo{}, false
	}

	parts := strings.Split(strings.Trim(pathPart, "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return GitHubRepo{}, false
	}

	name := strings.TrimSuffix(parts[1], ".git")
	if name == "" {
		return GitHubRepo{}, false
	}

	return GitHubRepo{
		Host:  host,
		Owner: parts[0],
		Name:  name,
	}, true
}

func defaultHost(host string) string {
	if strings.TrimSpace(host) == "" {
		return "github.com"
	}
	return strings.TrimSpace(host)
}
