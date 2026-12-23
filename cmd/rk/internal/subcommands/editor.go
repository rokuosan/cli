package subcommands

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"unicode"

	"github.com/rokuosan/rokuosan/cmd/rk/internal/logger"
	"github.com/rokuosan/rokuosan/pkg/task"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

const editorCutLine = "# ------------------------ >8 ------------------------"

type editorFunc func(ctx context.Context, initialContent string) (string, error)

func isTerminal(v any) bool {
	if f, ok := v.(interface{ Fd() uintptr }); ok {
		return term.IsTerminal(int(f.Fd()))
	}
	return false
}

func defaultIsInteractive(cmd *cobra.Command) bool {
	return isTerminal(cmd.InOrStdin()) && logger.IsTerminal(cmd.OutOrStdout())
}

func resolveEditorCommand() (string, []string, error) {
	var raw string
	for _, key := range []string{"RK_EDITOR", "VISUAL", "EDITOR"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			raw = v
			break
		}
	}
	if raw == "" {
		raw = "vi"
	}
	parts, err := splitEditorCommand(raw)
	if err != nil {
		return "", nil, fmt.Errorf("invalid editor command %q: %w", raw, err)
	}
	if len(parts) == 0 {
		return "", nil, fmt.Errorf("empty editor command")
	}
	return parts[0], parts[1:], nil
}

func splitEditorCommand(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	var inSingle, inDouble, escaped, hasToken bool

	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
			hasToken = true
		case r == '\\' && !inSingle:
			escaped = true
			hasToken = true
		case r == '\'' && !inDouble:
			inSingle = !inSingle
			hasToken = true
		case r == '"' && !inSingle:
			inDouble = !inDouble
			hasToken = true
		case unicode.IsSpace(r) && !inSingle && !inDouble:
			if hasToken {
				args = append(args, cur.String())
				cur.Reset()
				hasToken = false
			}
		default:
			cur.WriteRune(r)
			hasToken = true
		}
	}

	if escaped {
		return nil, fmt.Errorf("trailing backslash")
	}
	if inSingle || inDouble {
		return nil, fmt.Errorf("unclosed quote")
	}
	if hasToken {
		args = append(args, cur.String())
	}
	return args, nil
}

func openEditor(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, initialContent string) (string, error) {
	bin, args, err := resolveEditorCommand()
	if err != nil {
		return "", err
	}

	f, err := os.CreateTemp("", "rk-task-*.md")
	if err != nil {
		return "", fmt.Errorf("create temp file for editor: %w", err)
	}
	tmpPath := f.Name()
	defer func() {
		_ = os.Remove(tmpPath)
	}()

	if _, err := f.WriteString(initialContent); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("write initial editor content: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("close temp file before editing: %w", err)
	}

	cmdArgs := append(args, tmpPath)
	execCmd := exec.CommandContext(ctx, bin, cmdArgs...)
	execCmd.Stdin = stdin
	execCmd.Stdout = stdout
	execCmd.Stderr = stderr

	if err := execCmd.Run(); err != nil {
		return "", fmt.Errorf("editor %q failed: %w", bin, err)
	}

	raw, err := os.ReadFile(tmpPath)
	if err != nil {
		return "", fmt.Errorf("read edited task file: %w", err)
	}
	return string(raw), nil
}

func formatEditorTemplate(title, body string, scope task.Scope) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(title))
	b.WriteString("\n\n")

	trimmedBody := strings.TrimRight(body, "\r\n")
	if trimmedBody != "" {
		b.WriteString(trimmedBody)
		b.WriteString("\n\n")
	}

	b.WriteString(editorCutLine)
	b.WriteString("\n# Do not modify or remove the line above.\n")
	b.WriteString("# Everything below it will be ignored.\n#\n")
	b.WriteString("# Please enter the task title on the first line, followed by a blank line and the body.\n")
	b.WriteString("# An empty title aborts the operation.\n")
	if scope != "" {
		fmt.Fprintf(&b, "# Scope: %s\n", scope)
	}
	return b.String()
}

func parseEditorContent(raw string) (string, string, error) {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	for i, line := range lines {
		if strings.TrimSpace(line) == editorCutLine {
			lines = lines[:i]
			break
		}
	}

	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}

	if len(lines) == 0 {
		return "", "", fmt.Errorf("aborted: task title is empty")
	}

	title := strings.TrimSpace(lines[0])
	if title == "" || strings.HasPrefix(title, "#") {
		return "", "", fmt.Errorf("aborted: task title is empty")
	}

	rest := lines[1:]
	for len(rest) > 0 && strings.TrimSpace(rest[0]) == "" {
		rest = rest[1:]
	}
	for len(rest) > 0 && strings.TrimSpace(rest[len(rest)-1]) == "" {
		rest = rest[:len(rest)-1]
	}

	return title, strings.Join(rest, "\n"), nil
}
