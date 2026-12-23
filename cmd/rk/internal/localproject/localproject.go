package localproject

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rokuosan/rokuosan/cmd/rk/internal/gitw"
)

const dirName = ".rokuosan"

// Dir returns the absolute path to <repoRoot>/.rokuosan without creating it.
func Dir(ctx context.Context, git *gitw.Client) (string, error) {
	if git == nil {
		git = gitw.New("")
	}
	repositoryRoot, err := resolveRepositoryRoot(ctx, git)
	if err != nil {
		return "", err
	}
	absPath, err := filepath.Abs(filepath.Join(repositoryRoot, dirName))
	if err != nil {
		return "", fmt.Errorf("resolve .rokuosan path: %w", err)
	}
	return absPath, nil
}

// Setup creates <repoRoot>/.rokuosan and ensures it is excluded in git info/exclude
// if not already ignored. Returns the absolute path to <repoRoot>/.rokuosan.
func Setup(ctx context.Context, git *gitw.Client) (string, error) {
	if git == nil {
		git = gitw.New("")
	}

	repositoryRoot, err := resolveRepositoryRoot(ctx, git)
	if err != nil {
		return "", err
	}

	localprojectPath, err := filepath.Abs(filepath.Join(repositoryRoot, dirName))
	if err != nil {
		return "", fmt.Errorf("resolve .rokuosan path: %w", err)
	}
	if err := os.MkdirAll(localprojectPath, 0o755); err != nil {
		return "", fmt.Errorf("create %s directory: %w", dirName, err)
	}

	infoExclude, err := resolveInfoExclude(ctx, git)
	if err != nil {
		return "", err
	}

	ignoreFiles, err := localprojectIgnoreFiles(repositoryRoot, infoExclude)
	if err != nil {
		return "", err
	}

	ignored, err := hasLocalprojectIgnoreInAny(ignoreFiles)
	if err != nil {
		return "", err
	}
	if !ignored {
		if err := addLocalprojectIgnore(infoExclude); err != nil {
			return "", err
		}
	}
	return localprojectPath, nil
}

// UserConfigDir returns $XDG_CONFIG_HOME/rokuosan or ~/.config/rokuosan.
func UserConfigDir() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "rokuosan"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home directory: %w", err)
	}
	return filepath.Join(home, ".config", "rokuosan"), nil
}

func resolveRepositoryRoot(ctx context.Context, git *gitw.Client) (string, error) {
	root, err := git.RepoRoot(ctx)
	if err != nil {
		return "", fmt.Errorf("find git repository: %w", err)
	}
	return root, nil
}

func resolveInfoExclude(ctx context.Context, git *gitw.Client) (string, error) {
	output, err := git.Run(ctx, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	if err != nil {
		return "", fmt.Errorf("find git info/exclude: %w", err)
	}
	return strings.TrimSpace(string(output)), nil
}

func localprojectIgnoreFiles(repositoryRoot, infoExclude string) ([]string, error) {
	globalIgnores, err := globalIgnorePaths()
	if err != nil {
		return nil, err
	}
	files := []string{
		infoExclude,
		filepath.Join(repositoryRoot, ".gitignore"),
	}
	return append(files, globalIgnores...), nil
}

func hasLocalprojectIgnoreInAny(paths []string) (bool, error) {
	for _, path := range paths {
		found, err := hasLocalprojectIgnore(path)
		if err != nil {
			return false, fmt.Errorf("read ignore file %q: %w", path, err)
		}
		if found {
			return true, nil
		}
	}
	return false, nil
}

func addLocalprojectIgnore(infoExclude string) error {
	if err := os.MkdirAll(filepath.Dir(infoExclude), 0o755); err != nil {
		return fmt.Errorf("create git info directory: %w", err)
	}

	var needsNewline bool
	if contents, err := os.ReadFile(infoExclude); err == nil && len(contents) > 0 {
		needsNewline = !strings.HasSuffix(string(contents), "\n")
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read git info/exclude: %w", err)
	}

	file, err := os.OpenFile(infoExclude, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open git info/exclude: %w", err)
	}

	if needsNewline {
		if _, err := file.WriteString("\n"); err != nil {
			_ = file.Close()
			return fmt.Errorf("append newline to git info/exclude: %w", err)
		}
	}
	if _, err := file.WriteString(dirName + "/\n"); err != nil {
		_ = file.Close()
		return fmt.Errorf("add %s to git info/exclude: %w", dirName, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close git info/exclude: %w", err)
	}
	return nil
}

func globalIgnorePaths() ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("find home directory: %w", err)
	}

	var standardIgnore string
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		standardIgnore = filepath.Join(xdg, "git", "ignore")
	} else {
		standardIgnore = filepath.Join(home, ".config", "git", "ignore")
	}

	return []string{
		standardIgnore,
		filepath.Join(home, ".git", "config", "ignore"),
	}, nil
}

func hasLocalprojectIgnore(path string) (bool, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}

	for line := range strings.SplitSeq(string(contents), "\n") {
		pattern := strings.TrimSpace(line)
		if pattern == "" || strings.HasPrefix(pattern, "#") || strings.HasPrefix(pattern, "!") {
			continue
		}
		pattern = strings.TrimPrefix(pattern, "/")
		pattern = strings.TrimSuffix(pattern, "/")
		if pattern == dirName {
			return true, nil
		}
	}
	return false, nil
}
