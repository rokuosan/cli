package localproject

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rokuosan/rokuosan/cmd/rk/internal/gitw"
)

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command("git", "init", dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v: %s", err, out)
	}
	// Resolve symlinks (e.g. /var -> /private/var on macOS) to match git rev-parse output.
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	return resolved
}

func TestSetupCreatesDirAndExclude(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repoDir := initTestRepo(t)
	git := gitw.New(repoDir)

	// Write an info/exclude without trailing newline to test newline handling.
	excludePath := filepath.Join(repoDir, ".git", "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		t.Fatalf("mkdir info: %v", err)
	}
	if err := os.WriteFile(excludePath, []byte("*.tmp"), 0o644); err != nil {
		t.Fatalf("write exclude: %v", err)
	}

	got, err := Setup(context.Background(), git)
	if err != nil {
		t.Fatalf("Setup failed: %v", err)
	}

	want := filepath.Join(repoDir, ".rokuosan")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	info, err := os.Stat(got)
	if err != nil || !info.IsDir() {
		t.Fatalf("expected .rokuosan directory to exist, err=%v", err)
	}

	excludeBytes, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatalf("read exclude: %v", err)
	}
	if string(excludeBytes) != "*.tmp\n.rokuosan/\n" {
		t.Fatalf("unexpected exclude contents: %q", string(excludeBytes))
	}

	// Running Setup again should be idempotent.
	if _, err := Setup(context.Background(), git); err != nil {
		t.Fatalf("second Setup failed: %v", err)
	}
	excludeBytes2, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatalf("read exclude second time: %v", err)
	}
	if string(excludeBytes2) != "*.tmp\n.rokuosan/\n" {
		t.Fatalf("expected idempotent exclude, got: %q", string(excludeBytes2))
	}
}

func TestSetupRespectsExistingGitignore(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	repoDir := initTestRepo(t)
	git := gitw.New(repoDir)

	gitignorePath := filepath.Join(repoDir, ".gitignore")
	if err := os.WriteFile(gitignorePath, []byte("/.rokuosan/\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}

	excludePath := filepath.Join(repoDir, ".git", "info", "exclude")
	if err := os.WriteFile(excludePath, []byte("# initial\n"), 0o644); err != nil {
		t.Fatalf("write exclude: %v", err)
	}

	if _, err := Setup(context.Background(), git); err != nil {
		t.Fatalf("Setup failed: %v", err)
	}

	excludeBytes, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatalf("read exclude: %v", err)
	}
	if strings.Contains(string(excludeBytes), ".rokuosan") {
		t.Fatalf("expected info/exclude not to be modified when .gitignore already ignores .rokuosan, got %q", string(excludeBytes))
	}
}

func TestSetupRespectsXDGGlobalIgnore(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	xdgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdgDir)

	repoDir := initTestRepo(t)
	git := gitw.New(repoDir)

	globalIgnore := filepath.Join(xdgDir, "git", "ignore")
	if err := os.MkdirAll(filepath.Dir(globalIgnore), 0o755); err != nil {
		t.Fatalf("mkdir global ignore dir: %v", err)
	}
	if err := os.WriteFile(globalIgnore, []byte(".rokuosan/\n"), 0o644); err != nil {
		t.Fatalf("write global ignore: %v", err)
	}

	excludePath := filepath.Join(repoDir, ".git", "info", "exclude")
	if err := os.WriteFile(excludePath, []byte("# initial\n"), 0o644); err != nil {
		t.Fatalf("write exclude: %v", err)
	}

	if _, err := Setup(context.Background(), git); err != nil {
		t.Fatalf("Setup failed: %v", err)
	}

	excludeBytes, err := os.ReadFile(excludePath)
	if err != nil {
		t.Fatalf("read exclude: %v", err)
	}
	if strings.Contains(string(excludeBytes), ".rokuosan") {
		t.Fatalf("expected info/exclude not to be modified when XDG global ignore already ignores .rokuosan, got %q", string(excludeBytes))
	}
}

func TestDir(t *testing.T) {
	repoDir := initTestRepo(t)
	git := gitw.New(repoDir)

	got, err := Dir(context.Background(), git)
	if err != nil {
		t.Fatalf("Dir failed: %v", err)
	}
	want := filepath.Join(repoDir, ".rokuosan")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if _, err := os.Stat(got); !os.IsNotExist(err) {
		t.Fatalf("Dir should not create .rokuosan directory")
	}
}

func TestUserConfigDir(t *testing.T) {
	t.Run("uses XDG_CONFIG_HOME when set", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", "/tmp/custom-xdg")
		got, err := UserConfigDir()
		if err != nil {
			t.Fatalf("UserConfigDir failed: %v", err)
		}
		want := filepath.Join("/tmp/custom-xdg", "rokuosan")
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("falls back to ~/.config/rokuosan", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("HOME", home)
		got, err := UserConfigDir()
		if err != nil {
			t.Fatalf("UserConfigDir failed: %v", err)
		}
		want := filepath.Join(home, ".config", "rokuosan")
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}
